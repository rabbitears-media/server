// The views of the Music page: Albums, Artists, Songs, Playlists and Stations.
import { memo, type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import {
  keepPreviousData,
  useInfiniteQuery,
  useQuery,
  useSuspenseQuery,
} from "@tanstack/react-query";
import { ok, paged, type Schemas } from "@rabbit-ears/core";
import { messageOf, toast } from "@rabbit-ears/web-ui";
import { useSession } from "../session";
import {
  Controls,
  keepInAddress,
  useControls,
  type Spec,
  type State,
} from "../components/controls";
import { useStarred } from "../components/favorite-star";
import { useWindowedRows } from "../components/windowed-rows";
import { usePlay } from "./play";
import { musicFor, useCurrentSongId } from "./engine";
import { albumsOf, artistsOf } from "./queries";
import { SongRow } from "./rows";
import { SelectBar } from "../components/select-bar";
import { Pickable, SelectButton, useSelection, type Selection } from "./selection";
import { PlaylistTile } from "../components/playlist-tiles";
import { StationTiles } from "../components/station-tile";
import { AlbumTile, ArtistTile } from "./tiles";

type Album = Schemas["MusicAlbum"];
type Kind = "album" | "artist" | "song";

const theless = (s: string) => s.replace(/^the\s+/i, "");
const SORTS: Record<string, (a: Album, b: Album) => number> = {
  "Recently added": (a, b) => b.addedAt.localeCompare(a.addedAt),
  Title: (a, b) => theless(a.title).localeCompare(theless(b.title)),
  Artist: (a, b) =>
    theless(a.artistName).localeCompare(theless(b.artistName)) || (a.year ?? 0) - (b.year ?? 0),
  Year: (a, b) => (b.year ?? 0) - (a.year ?? 0),
};
const SONG_SORTS: [Schemas["MusicSongSort"], string][] = [
  ["title", "Title"],
  ["artist", "Artist"],
  ["album", "Album"],
  ["added", "Recently added"],
  ["popular", "Popular"],
];
const FAVORITES: [string, string][] = [["favorites", "Favorites"]];

const genre = (options: [string, string][]) =>
  options.length ? { key: "genre", label: "Genre", any: "Any genre", options } : undefined;
/** The genres among those of a list's rows, by name, each once. */
const genresOf = (rows: { genres: Schemas["Genre"][] }[]) =>
  [...new Map(rows.flatMap((r) => r.genres.map((g) => [g.id, g.name] as const))).entries()].sort(
    (a, b) => a[1].localeCompare(b[1]),
  );

/** What a list says when the library has nothing, and when the filters leave nothing. */
function Empty() {
  const { me } = useSession();
  return (
    <p className="sub">
      {me.account.isAdmin
        ? "Nothing here yet. Add a library in the admin console"
        : "Nothing here yet."}
    </p>
  );
}

/** Whether the Favorites filter is on, its stars read yet, and which ids it keeps. */
function useFavoritesFilter(kind: Kind, s: State) {
  const on = s.on.has("favorites");
  const { ids, failed } = useStarred(kind, on);
  const keeps = useCallback((id: string) => !on || !!ids?.has(id), [on, ids]);
  return { loading: on && !ids && !failed, keeps };
}

/** Everything a view shares: its control line, its list under a label, and selection. */
function Frame({
  label,
  line,
  before,
  sel,
  children,
}: {
  label: string;
  line: ReactNode;
  before?: ReactNode;
  sel?: Selection;
  children: ReactNode;
}) {
  return (
    <div className={sel?.on ? "selecting" : undefined}>
      {line}
      {before}
      <section aria-label={label}>{children}</section>
      {sel ? (
        <>
          <SelectBar sel={sel} kind="song" />
          <SelectButton sel={sel} />
        </>
      ) : null}
    </div>
  );
}

type Cell = Pick<Selection, "on" | "pick" | "enter"> & { selected: boolean };

/** One album's tile, drawn again only when its own album or selection change. */
const AlbumCell = memo(function AlbumCell({ album, ...sel }: Cell & { album: Album }) {
  return (
    <Pickable id={album.id} label={album.title} {...sel}>
      <AlbumTile album={album} caption={album.artistName} />
    </Pickable>
  );
});

/** One artist's tile, drawn again only when its own artist or selection change. */
const ArtistCell = memo(function ArtistCell({
  artist,
  ...sel
}: Cell & { artist: Schemas["MusicArtist"] }) {
  return (
    <Pickable id={artist.id} label={artist.name} {...sel}>
      <ArtistTile artist={artist} />
    </Pickable>
  );
});

export function AlbumsView() {
  const { api, profile } = useSession();
  const albums = useSuspenseQuery({
    queryKey: ["music", "albums", "added"],
    queryFn: () => albumsOf(api, { sort: "added" }),
    meta: { live: ["library"] },
  }).data;
  // A failed read shows no row; the albums still show.
  const played = useSuspenseQuery({
    queryKey: ["music", "recent", profile.id],
    queryFn: () =>
      ok(
        api.GET("/profiles/{profileId}/music/recently-played", {
          params: { path: { profileId: profile.id }, query: { limit: 20 } },
        }),
      ).then(
        (p) => p.items,
        () => [],
      ),
    refetchOnMount: "always",
    // What was played last derives from watching.
    meta: { live: ["playlist"], watch: () => "aggregate" },
  }).data;
  const names = [...new Set(albums.flatMap((a) => a.genres.map((g) => g.name)))].sort();
  const spec: Spec = {
    list: "albums",
    toggles: FAVORITES,
    pick: genre(names.map((n) => [n, n] as [string, string])),
    sorts: Object.keys(SORTS).map((k) => [k, k]),
  };
  const { state, applied: s, change } = useControls(spec, profile.id);
  const { loading, keeps } = useFavoritesFilter("album", s);
  const shown = useMemo(
    () =>
      albums
        .filter((a) => keeps(a.id) && (!s.pick || a.genres.some((g) => g.name === s.pick)))
        .sort(SORTS[s.sort]),
    [albums, keeps, s.pick, s.sort],
  );
  const sel = useSelection(useMemo(() => shown.map((a) => a.id), [shown]));
  const grid = useRef<HTMLDivElement>(null);
  const win = useWindowedRows(shown.length, grid);
  return (
    <Frame
      label="Albums"
      line={<Controls spec={spec} state={state} change={change} />}
      before={
        played.length ? (
          <section aria-label="Recently played">
            <h2 className="sec">Recently played</h2>
            <div className="strip sq">
              {played.map((x) =>
                x.album ? (
                  <AlbumTile key={x.album.id} album={x.album} caption={x.album.artistName} />
                ) : x.artist ? (
                  <ArtistTile key={x.artist.id} artist={x.artist} />
                ) : x.playlist ? (
                  <PlaylistTile key={x.playlist.id} p={x.playlist} />
                ) : null,
              )}
            </div>
          </section>
        ) : null
      }
      sel={profile.kind === "kid" ? undefined : sel}
    >
      {loading ? (
        <p className="sub">Loading</p>
      ) : !albums.length ? (
        <Empty />
      ) : shown.length ? (
        <div ref={grid} className="grid sq" style={win.style} {...sel.listProps}>
          {shown.slice(win.from, win.to).map((a) => (
            <AlbumCell
              key={a.id}
              album={a}
              on={sel.on}
              selected={sel.picked.has(a.id)}
              pick={sel.pick}
              enter={sel.enter}
            />
          ))}
        </div>
      ) : (
        <p className="sub">No albums match.</p>
      )}
    </Frame>
  );
}

export function ArtistsView() {
  const { api, profile } = useSession();
  const list = useSuspenseQuery({
    queryKey: ["music", "artists"],
    queryFn: async () =>
      (await artistsOf(api)).sort((a, b) => a.sortName.localeCompare(b.sortName)),
    meta: { live: ["library"] },
  }).data;
  const spec: Spec = { list: "artists", toggles: FAVORITES, pick: genre(genresOf(list)) };
  const { state, applied: s, change } = useControls(spec, profile.id);
  // The server says which artists a genre holds; each genre is asked once.
  const genreIds = useQuery({
    queryKey: ["music", "artists", s.pick],
    queryFn: async () => (await artistsOf(api, s.pick)).map((a) => a.id),
    enabled: !!s.pick,
  }).data;
  // Held as an array, which a refetch shares where nothing changed.
  const inGenre = useMemo(() => genreIds && new Set(genreIds), [genreIds]);
  const { loading, keeps } = useFavoritesFilter("artist", s);
  const shown = useMemo(
    () => list.filter((a) => keeps(a.id) && (!s.pick || !!inGenre?.has(a.id))),
    [list, keeps, s.pick, inGenre],
  );
  const sel = useSelection(useMemo(() => shown.map((a) => a.id), [shown]));
  const grid = useRef<HTMLDivElement>(null);
  const win = useWindowedRows(shown.length, grid);
  return (
    <Frame
      label="Artists"
      line={<Controls spec={spec} state={state} change={change} />}
      sel={profile.kind === "kid" ? undefined : sel}
    >
      {loading || (s.pick && !inGenre) ? (
        <p className="sub">Loading</p>
      ) : !list.length ? (
        <Empty />
      ) : shown.length ? (
        <div ref={grid} className="grid sq" style={win.style} {...sel.listProps}>
          {shown.slice(win.from, win.to).map((a) => (
            <ArtistCell
              key={a.id}
              artist={a}
              on={sel.on}
              selected={sel.picked.has(a.id)}
              pick={sel.pick}
              enter={sel.enter}
            />
          ))}
        </div>
      ) : (
        <p className="sub">No artists match.</p>
      )}
    </Frame>
  );
}

const PAGE = 200;

/**
 * Songs a page at a time; Show more reads the next. With Favorites on the server lists only the
 * songs starred; a page that was showing `shown` songs reads on until they are back.
 */
export function SongsView() {
  const { api, profile } = useSession();
  const play = usePlay();
  const current = useCurrentSongId();
  const wasShown = Number(useSearchParams()[0].get("shown"));
  // Songs are filed under their albums' genres.
  const genres = useSuspenseQuery({
    queryKey: ["genres", "album"],
    queryFn: () =>
      paged((offset) =>
        ok(api.GET("/genres", { params: { query: { kind: "album", limit: 200, offset } } })),
      ),
    meta: { live: ["library"] },
  }).data;
  const spec: Spec = {
    list: "songs",
    toggles: FAVORITES,
    pick: genre(genres.map((g) => [g.id, g.name])),
    sorts: SONG_SORTS,
  };
  const { state, applied: s, change } = useControls(spec, profile.id);
  const favorites = s.on.has("favorites");
  const query = {
    sort: s.sort as Schemas["MusicSongSort"],
    genreId: s.pick,
    favorite: favorites || undefined,
  };
  const songs = useInfiniteQuery({
    queryKey: ["music", "songs", query],
    queryFn: ({ pageParam }) =>
      ok(
        api.GET("/music/songs", {
          params: { query: { ...query, limit: PAGE, offset: pageParam } },
        }),
      ),
    initialPageParam: 0,
    getNextPageParam: (p) => p.nextOffset,
    placeholderData: keepPreviousData,
    // Popular orders by the plays of each song.
    meta: {
      live: ["library"],
      starred: favorites ? "song" : undefined,
      watch: () => (query.sort === "popular" ? "aggregate" : undefined),
    },
  });
  // Whether the library has any song, which a genre's or Favorites' empty answer does not say.
  const total = useQuery({
    queryKey: ["music", "songs", "total"],
    queryFn: async () =>
      (await ok(api.GET("/music/songs", { params: { query: { limit: 1 } } }))).total,
    enabled: !!s.pick || favorites,
    meta: { live: ["library"] },
  }).data;
  const all = songs.data?.pages.flatMap((p) => p.items);
  const { hasNextPage, isFetching, fetchNextPage } = songs;
  // Only the first list read restores the rows a redraw was showing.
  const [first] = useState(() => JSON.stringify(query));
  const restoring = wasShown > 0 && JSON.stringify(query) === first;
  const loaded = all?.length ?? 0;
  useEffect(() => {
    if (restoring && loaded < wasShown && hasNextPage && !isFetching) void fetchNextPage();
  }, [restoring, loaded, wasShown, hasNextPage, isFetching, fetchNextPage]);
  const shown = all ?? [];
  // A song plays at once from the pages read; the pages not yet read join its queue as they arrive.
  const unread = songs.data?.pages.at(-1)?.nextOffset;
  const playFrom = async (i: number) => {
    play(shown, i, "Songs", "/music?view=songs");
    if (unread === undefined) return;
    const m = musicFor(api, profile.id);
    const epoch = m.q.epoch;
    try {
      const rest = await paged(
        (offset) =>
          ok(api.GET("/music/songs", { params: { query: { ...query, limit: PAGE, offset } } })),
        unread,
      );
      m.append(rest, epoch);
    } catch (x) {
      toast(messageOf(x));
    }
  };
  const sel = useSelection(shown.map((x) => x.id));
  const empty = !s.pick && !favorites ? songs.data?.pages[0].total === 0 : total === 0;
  return (
    <Frame
      label="Songs"
      line={<Controls spec={spec} state={state} change={change} />}
      sel={profile.kind === "kid" ? undefined : sel}
    >
      {songs.error ? (
        <p className="err" role="alert">
          {songs.error.message}
        </p>
      ) : !all || ((s.pick || favorites) && total === undefined) ? (
        <p className="sub">Loading</p>
      ) : empty ? (
        <Empty />
      ) : shown.length ? (
        <>
          <ol className="tracks" {...sel.listProps}>
            {shown.map((x, i) => (
              <SongRow
                key={x.id}
                id={x.id}
                title={x.title}
                sub={`${x.artistName} · ${x.albumTitle}`}
                ms={x.durationMs}
                playing={x.id === current}
                onPlay={() => void playFrom(i)}
                selection={sel.itemProps(x.id)}
              />
            ))}
          </ol>
          <button
            type="button"
            className="btn s more"
            hidden={!hasNextPage}
            // Disabled while a page is read, so a second click cannot ask for the same offset.
            disabled={isFetching}
            onClick={() =>
              void fetchNextPage().then((r) => {
                // The count rides in the address without a history entry, so Back leaves as it would have.
                const n = r.data?.pages.flatMap((p) => p.items).length ?? 0;
                keepInAddress((p) => p.set("shown", String(n)));
              })
            }
          >
            Show more
          </button>
        </>
      ) : (
        <p className="sub">No songs match.</p>
      )}
    </Frame>
  );
}

export const StationsView = () => <StationTiles kind="music" />;
