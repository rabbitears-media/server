// A movie collection (a TMDB franchise): what Play starts, its place in it, Shuffle, the More menu,
// and its movies in order. Read-only; everyone sees it.
import { useMemo } from "react";
import { useNavigate, useParams } from "react-router";
import { useSuspenseQuery } from "@tanstack/react-query";
import { ok, paged } from "@rabbit-ears/core";
import { artOf } from "@rabbit-ears/core/artwork";
import { inProgress, title, watchStates } from "@rabbit-ears/core/data";
import { movieSub, plural } from "@rabbit-ears/core/format";
import { continues, getProgress, startHref, type Container } from "@rabbit-ears/core/progress";
import { containerState, runVerb } from "@rabbit-ears/core/runs";
import { Art, Icon } from "@rabbit-ears/web-ui";
import { ActionRow, PlayLink, PlaySpan, ShuffleButton } from "../components/action-row";
import { AddToPlaylist, AddToStation } from "../components/add-to-playlist";
import { Synopsis } from "../components/detail-parts";
import { FavoriteStar } from "../components/favorite-star";
import { MoreMenu, WithTogether } from "../components/more-menu";
import { ProgressRows } from "../components/progress-rows";
import type { WatchTogether } from "../components/together-row";
import { BackLink, WatchDot } from "../components/tile";
import { ContainerWatchToggle } from "../components/watch-toggle";
import { time } from "../music/rows";
import { useSession } from "../session";

export default function CollectionPage() {
  const collectionId = useParams().id!;
  const session = useSession();
  const { api } = session;
  const navigate = useNavigate();
  const container: Container = { kind: "collection", id: collectionId };
  const { data } = useSuspenseQuery({
    queryKey: ["collection", collectionId],
    queryFn: async () => {
      const p = { params: { path: { collectionId } } };
      const [c, [movies, ws], progress] = await Promise.all([
        ok(api.GET("/collections/{collectionId}", p)),
        paged((offset) =>
          ok(
            api.GET("/collections/{collectionId}/movies", {
              params: { ...p.params, query: { limit: 200, offset } },
            }),
          ),
        ).then(
          // Held as an array, which a refetch shares where nothing changed; the Map is built below.
          async (movies) =>
            [
              movies,
              [...(await watchStates(session, { itemIds: movies.map((m) => m.id) })).values()],
            ] as const,
        ),
        getProgress(session, container).catch(() => undefined),
      ]);
      return { c, movies, ws, progress };
    },
    // A progress event names the collection itself.
    meta: {
      watch: (d: { c: { id: string }; movies: { id: string }[] }) => [
        d.c.id,
        ...d.movies.map((m) => m.id),
      ],
    },
  });
  const { c, movies, progress } = data;
  const ws = useMemo(() => new Map(data.ws.map((w) => [w.itemId, w])), [data.ws]);
  // The row its button starts: where progress is, else the first movie with a file, or with a
  // part of it watched the first of those not watched.
  const resumes = continues(progress);
  const here = resumes ? movies.findIndex((m) => m.id === progress.itemId) : -1;
  const state = containerState(progress, { total: c.movieCount, unwatched: c.unwatchedCount });
  const firstUnwatched =
    state === "partly_watched"
      ? movies.findIndex((m) => !m.unavailable && !ws.get(m.id)?.watched)
      : -1;
  const target =
    here >= 0
      ? here
      : firstUnwatched >= 0
        ? firstUnwatched
        : movies.findIndex((m) => !m.unavailable);
  const to = movies[target];
  const first = movies.find((m) => !m.unavailable);

  const page = (tg?: WatchTogether) => (
    <>
      <BackLink to="/movies?view=collections">Collections</BackLink>
      <div className="detail">
        <Art id={c.id} src={artOf(c.posterUrl)} kind="collection" cls="poster220" />
        <div className="info">
          <h1 className="big">{c.name}</h1>
          <div className="meta">
            <span>{plural(c.movieCount, "movie")}</span>
          </div>
          {tg?.note}
          <ActionRow
            play={
              to && (
                <PlayLink
                  to={startHref(
                    container,
                    to.id,
                    0,
                    inProgress(ws.get(to.id)) ? ws.get(to.id)!.editionId : undefined,
                  )}
                  label={runVerb(state) ?? "Play"}
                  together={tg}
                />
              )
            }
            span={
              to && (
                <PlaySpan
                  head={`${target + 1} of ${resumes ? progress.count : movies.length}`}
                  name={title(to)}
                />
              )
            }
            shuffle={
              <ShuffleButton
                picks={movies
                  .filter((m) => !m.unavailable)
                  .map((m) => ({ id: m.id, title: title(m) }))}
              />
            }
            watch={<ContainerWatchToggle ids={[c.id]} step={c.watchStep ?? 0} />}
            fav={<FavoriteStar kind="collection" id={c.id} />}
            more={
              <MoreMenu
                kind="collection"
                started={resumes}
                rows={{
                  startOver: resumes && (
                    <ProgressRows
                      container={container}
                      progress={progress}
                      first={first && { itemId: first.id }}
                    />
                  ),
                  together: tg?.row,
                  addPlaylist: (
                    <AddToPlaylist kind="movies" what={{ collectionId: c.id }} as="menu" />
                  ),
                  addStation: (
                    <AddToStation kind="movies" what={{ collectionId: c.id }} as="menu" />
                  ),
                }}
              />
            }
          />
          <Synopsis text={c.overview} />
        </div>
      </div>
      <section aria-label="Movies">
        {movies.length ? (
          <ol className="tracks">
            {movies.map((m, i) => (
              <li
                key={m.id}
                className={`qrow${i === here ? " cur" : ""}`}
                aria-current={i === here ? "true" : undefined}
              >
                <button
                  type="button"
                  className="tr"
                  onClick={() => void navigate(`/movie/${m.id}`)}
                >
                  <span className="n">
                    {i === here ? <Icon name="play-filled" size={12} /> : String(i + 1)}
                  </span>
                  <Art id={m.id} src={artOf(m.posterUrl)} kind="movie" cls="sq36">
                    <WatchDot step={ws.get(m.id)?.watchStep ?? 0} />
                  </Art>
                  <b>
                    {title(m)}
                    <span className="sub">{movieSub(m)}</span>
                  </b>
                  <span className="t">{time((m.metadata?.runtimeMinutes ?? 0) * 60000)}</span>
                </button>
              </li>
            ))}
          </ol>
        ) : (
          <p className="sub">No movies here yet.</p>
        )}
      </section>
    </>
  );
  return to ? <WithTogether itemId={to.id}>{page}</WithTogether> : page();
}
