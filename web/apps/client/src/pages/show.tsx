// A show's page: what its button starts (Start, Continue or Rewatch, as the server's Play button
// says), Shuffle, the More menu, then its seasonal rows, cast and crew, and its seasons. It reads
// episodes only to shuffle.
import { Link, useParams } from "react-router";
import { useSuspenseQuery } from "@tanstack/react-query";
import { ok, type Schemas } from "@rabbit-ears/core";
import { artKey } from "@rabbit-ears/core/artwork";
import {
  epCode,
  epTitle,
  inProgress,
  itemOf,
  oneShowProgress,
  seasonStep,
  seasonsOf,
  showSeasons,
  title,
  watchState,
  type Item,
} from "@rabbit-ears/core/data";
import { resumeHref } from "@rabbit-ears/core/editions";
import { join, left, plural, runtime, seasonSub } from "@rabbit-ears/core/format";
import { runVerb, showHref } from "@rabbit-ears/core/runs";
import { Art } from "@rabbit-ears/web-ui";
import { ActionRow, PlayLink, PlaySpan, ShuffleButton } from "../components/action-row";
import { AddToPlaylist, AddToStation } from "../components/add-to-playlist";
import { Headline, Meta, seasonName, Synopsis } from "../components/detail-parts";
import { FavoriteStar } from "../components/favorite-star";
import {
  AllowedRows,
  allowedFor,
  DismissRow,
  ForRows,
  MoreMenu,
  WithTogether,
} from "../components/more-menu";
import { OccasionRows } from "../components/occasion-rows";
import { CastRow, CrewRow } from "../components/people-row";
import type { WatchTogether } from "../components/together-row";
import { BackLink, WatchDot } from "../components/tile";
import { ContainerWatchToggle } from "../components/watch-toggle";
import type { WatchScope } from "../live";
import { useSession } from "../session";

/** The episodes of a season the profile may see. */
const episodeCount = (p: Schemas["ShowProgress"], seasonId: string) =>
  p.seasonProgress?.find((x) => x.seasonId === seasonId)?.episodes ?? 0;

export default function ShowPage() {
  const id = useParams().id!;
  const session = useSession();
  const { api } = session;
  const { data } = useSuspenseQuery({
    queryKey: ["show", id],
    queryFn: async () => {
      const [s, seasons, progress, cr, allowed] = await Promise.all([
        itemOf(session, id, "show"),
        showSeasons(session, id),
        oneShowProgress(session, id),
        ok(api.GET("/items/{itemId}/credits", { params: { path: { itemId: id } } })),
        allowedFor(session, id),
      ]);
      const episodeId = progress.playButton?.episodeId;
      const [next, w] = episodeId
        ? await Promise.all([itemOf(session, episodeId, "episode"), watchState(session, episodeId)])
        : [];
      return { s, seasons, progress, cr, allowed, next, w };
    },
    // Its status derives from episodes it does not list, but its run moves on an event naming it.
    meta: { watch: (d: { s: Item }): WatchScope => ({ now: [d.s.id] }) },
  });
  const { s, seasons, progress, cr, allowed, next, w } = data;
  const shuffle = async () =>
    [...(await seasonsOf(session, id)).episodes.values()]
      .flat()
      .filter((e) => !e.unavailable)
      .map((e) => ({ id: e.id, title: join(title(s), epCode(e), epTitle(e)) }));

  const page = (tg?: WatchTogether) => (
    <>
      <BackLink to="/tv">TV</BackLink>
      <div className="detail">
        <Art id={s.id} src={artKey(s)} kind="show" cls="poster220" />
        <div className="info">
          <Headline name={title(s)} year={s.parsedYear} rating={s.metadata?.contentRating} />
          <Meta>
            {runtime(s.metadata?.runtimeMinutes)}
            {seasons.length ? plural(seasons.length, "season") : undefined}
            {s.genres?.map((g) => g.name).join(", ")}
            {next && inProgress(w) && (
              <span className="amber">
                {`${left(next.metadata?.runtimeMinutes, w!.positionMs)} in ${epCode(next)}`}
              </span>
            )}
          </Meta>
          {tg?.note}
          <ActionRow
            play={
              next && (
                <PlayLink
                  to={showHref(resumeHref(next.id, w), s.id)}
                  label={runVerb(progress.playButton?.state) ?? "Play"}
                  together={tg}
                />
              )
            }
            span={next && <PlaySpan head={epCode(next)} name={epTitle(next)} />}
            shuffle={progress.episodes > 0 && <ShuffleButton picks={shuffle} />}
            watch={<ContainerWatchToggle ids={[s.id]} step={progress.watchStep ?? 0} />}
            fav={<FavoriteStar kind="show" id={s.id} />}
            more={
              <MoreMenu
                kind="show"
                started={progress.playButton?.state === "active_run"}
                rows={{
                  dismiss: <DismissRow showId={s.id} />,
                  together: tg?.row,
                  addPlaylist: <AddToPlaylist kind="tv" what={s.id} as="menu" />,
                  addStation: <AddToStation kind="tv" what={s.id} as="menu" />,
                  for: <ForRows itemId={s.id} current={s.audience} clearable />,
                }}
                between={allowed && <AllowedRows itemId={s.id} allowed={allowed} />}
              />
            }
          />
          <Synopsis text={s.metadata?.overview} />
        </div>
      </div>
      <OccasionRows itemId={s.id} />
      <CastRow cast={cr.cast} />
      <CrewRow crew={cr.crew} />
      <section aria-label="Seasons">
        <h2 className="sec">Seasons</h2>
        <div className="strip">
          {seasons.map((se) => (
            <Link className="poster season" to={`/season/${se.id}`} key={se.id}>
              <Art id={se.id} src={artKey(se)} kind="show" cls="p">
                <WatchDot step={seasonStep(progress, se.id)} />
              </Art>
              <b>{seasonName(se)}</b>
              <span className="sub">
                {seasonSub(se, episodeCount(progress, se.id), s.metadata?.runtimeMinutes)}
              </span>
            </Link>
          ))}
        </div>
      </section>
    </>
  );
  return next ? <WithTogether itemId={next.id}>{page}</WithTogether> : page();
}
