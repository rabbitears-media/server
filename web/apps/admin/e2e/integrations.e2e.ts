import { expect, test, type Page } from "@playwright/test";
import { api } from "../../../playwright/support";
import { admin, open, unique } from "./profiles-support";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

test("an admin makes, rotates and revokes an API key", async ({ page, request }) => {
  await admin(request);
  const name = unique("Home Assistant");
  await open(page, "integrations", "Integrations");
  const keys = card(page, "API keys");
  await keys.getByRole("button", { name: "New API Key" }).click();
  const make = page.getByRole("dialog", { name: "New API Key" });
  await make.getByLabel("Name").fill(name);
  await make.getByRole("radio", { name: /Read and write/ }).check();
  await make.getByLabel("Expires").selectOption({ label: "In 30 days" });
  await make.getByRole("button", { name: "Create Key" }).click();
  const secret = page.getByRole("dialog", { name: "Copy your key now" });
  const first = (await secret.locator(".secret").textContent())!;
  expect(first.length).toBeGreaterThan(20);
  await secret.getByRole("button", { name: "Done" }).click();
  const row = keys.getByRole("row", { name: new RegExp(name) });
  await expect(row).toContainText("Read and write");
  await expect(row).toContainText(/[A-Z][a-z]{2} \d{1,2}, \d{4}/);
  // The key acts as the admin who made it.
  expect(
    (await request.get(`${api}/libraries`, { headers: { Authorization: `Bearer ${first}` } })).ok(),
  ).toBeTruthy();

  await row.getByRole("button", { name: "Edit" }).click();
  const sheet = page.getByRole("dialog", { name: `Edit ${name}` });
  await sheet.getByRole("button", { name: "Rotate" }).click();
  await page
    .getByRole("dialog", { name: "Are you sure?" })
    .getByRole("button", { name: "Yes" })
    .click();
  const rotated = page.getByRole("dialog", { name: "Copy your key now" });
  const second = (await rotated.locator(".secret").textContent())!;
  expect(second).not.toBe(first);
  await rotated.getByRole("button", { name: "Done" }).click();
  expect(
    (
      await request.get(`${api}/libraries`, { headers: { Authorization: `Bearer ${first}` } })
    ).status(),
  ).toBe(401);
  expect(
    (
      await request.get(`${api}/libraries`, { headers: { Authorization: `Bearer ${second}` } })
    ).ok(),
  ).toBeTruthy();

  await row.getByRole("button", { name: "Edit" }).click();
  await sheet.getByRole("button", { name: "Revoke" }).click();
  await page
    .getByRole("dialog", { name: "Are you sure?" })
    .getByRole("button", { name: "Yes" })
    .click();
  await expect(row).toHaveCount(0);
  expect(
    (
      await request.get(`${api}/libraries`, { headers: { Authorization: `Bearer ${second}` } })
    ).status(),
  ).toBe(401);
});
