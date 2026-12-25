import { expect, test, type APIRequestContext, type Page } from "@playwright/test";
import { cpSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  api,
  fixtures,
  leavePlayer,
  quiet,
  scanSoon,
  seed,
  signIn,
} from "../../../playwright/support";

// Signal Hill's episodes share an intro after cold opens of their own, which the server's Skip
// segments task finds in their audio. Its library is removed afterwards, and skipSegments and the
// profile's modes put back, so no other spec sees them.
test.describe.configure({ mode: "serial" });
test.beforeEach(({ page }) => page.addInitScript(quiet));
test.afterEach(leavePlayer);

type Headers = { Authorization: string };
type Segment = { kind: string; startMs: number; endMs: number };

const open = (page: Page, path: string) =>
  page.evaluate((p) => {
    history.pushState(null, "", p);
    dispatchEvent(new PopStateEvent("popstate"));
  }, path);
const time = (page: Page) => page.evaluate(() => document.querySelector("video")?.currentTime ?? 0);
const skipIntro = (page: Page) => page.getByRole("button", { name: "Skip Intro" });

let headers: Headers;
let libraryId: string | undefined;
let profileId: string;
/** Each episode's id and its intro, by episode number. */
const episodes = new Map<number, { id: string; intro: Segment }>();

const settings = async (request: APIRequestContext, skipSegments: boolean) => {
  const s = await (await request.get(`${api}/settings`, { headers })).json();
  const put = await request.put(`${api}/settings`, {
    headers,
    data: { serverName: s.serverName, skipSegments },
  });
  expect(put.ok()).toBeTruthy();
};
const modes = (request: APIRequestContext, introSkip: string) =>
  request.put(`${api}/profiles/${profileId}/preferences`, { headers, data: { introSkip } });

test.beforeAll(async ({ request }) => {
  test.setTimeout(300_000);
  headers = await seed(request);
  profileId = (await (await request.get(`${api}/me`, { headers })).json()).account.id;
  // Copies, as seedTV's are: the Movies library owns the fixture paths.
  const root = join(tmpdir(), `rabbit-ears-e2e-segments${process.env.E2E_PORT_OFFSET ?? ""}`);
  rmSync(root, { recursive: true, force: true });
  cpSync(join(fixtures, "segments/TV/Signal Hill"), join(root, "Signal Hill"), { recursive: true });
  await settings(request, true);
  const lib = await (
    await request.post(`${api}/libraries`, { headers, data: { name: "Skip TV", kind: "tv" } })
  ).json();
  libraryId = lib.id;
  await request.post(`${api}/libraries/${lib.id}/folders`, { headers, data: { path: root } });
  let eps: { id: string; episodeNumber: number }[] = [];
  await expect(async () => {
    await scanSoon(request, headers, lib.id);
    eps = (
      await (await request.get(`${api}/items?kind=episode&libraryId=${lib.id}`, { headers })).json()
    ).items;
    expect(eps.length).toBe(5);
  }).toPass({ timeout: 80_000, intervals: [2000] });
  const tasks = (await (await request.get(`${api}/tasks`, { headers })).json()).items;
  const task = tasks.find((t: { kind: string }) => t.kind === "segments");
  expect(task?.name).toBe("Skip segments");
  await request.post(`${api}/tasks/${task.id}/runs`, { headers });
  await expect(async () => {
    for (const e of eps.filter((e) => e.episodeNumber <= 2)) {
      const files = (
        await (await request.get(`${api}/media-files?itemId=${e.id}`, { headers })).json()
      ).items;
      const intro = files[0]?.segments?.find((s: Segment) => s.kind === "intro");
      expect(intro, `intro of episode ${e.episodeNumber}`).toBeTruthy();
      episodes.set(e.episodeNumber, { id: e.id, intro });
    }
  }).toPass({ timeout: 180_000, intervals: [3000] });
});

test.afterAll(async ({ request }) => {
  await modes(request, "button");
  await settings(request, false);
  if (libraryId) await request.delete(`${api}/libraries/${libraryId}`, { headers });
});

test("Skip Intro shows once play reaches the intro, and lands at its end", async ({
  page,
  request,
}) => {
  await modes(request, "button");
  // E02 opens cold for 7.3 s.
  const { id, intro } = episodes.get(2)!;
  expect(intro.startMs).toBeGreaterThan(5_000);
  await signIn(page);
  await open(page, `/play/${id}?pos=0`);
  await expect.poll(() => time(page), { timeout: 30_000 }).toBeGreaterThan(1);
  await expect(skipIntro(page)).toBeHidden();
  await expect(skipIntro(page)).toBeVisible({ timeout: 30_000 });
  expect(await time(page)).toBeGreaterThanOrEqual(intro.startMs / 1000);
  // It stays while the controls fade.
  await expect(page.locator(".player.idle")).toBeVisible();
  await expect(skipIntro(page)).toBeVisible();
  await skipIntro(page).click();
  await expect.poll(() => time(page), { timeout: 30_000 }).toBeGreaterThan(intro.endMs / 1000);
  expect(await time(page)).toBeLessThan(intro.endMs / 1000 + 5);
  await expect(skipIntro(page)).toBeHidden();
});

test("Skipping automatically skips an intro play starts in", async ({ page, request }) => {
  await modes(request, "auto");
  // E01 has no cold open: its intro starts with the episode.
  const { id, intro } = episodes.get(1)!;
  expect(intro.startMs).toBeLessThan(1_000);
  await signIn(page);
  await open(page, `/play/${id}?pos=0`);
  await expect.poll(() => time(page), { timeout: 30_000 }).toBeGreaterThan(intro.endMs / 1000);
  expect(await time(page)).toBeLessThan(intro.endMs / 1000 + 5);
  await expect(skipIntro(page)).toBeHidden();
});
