// A TMDB title's page in Requests: what it is, its state, and Request: one button for a movie, with
// a checklist of its collection's movies when it has one, and a checklist of the seasons not yet in
// the library or requested for a show.
import { useState } from "react";
import { Link, useParams } from "react-router";
import { useMutation, useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { ApiError, ok, type Schemas } from "@rabbit-ears/core";
import { placeholderKind } from "@rabbit-ears/core/artwork";
import { airDate, join, plural, runtime } from "@rabbit-ears/core/format";
import { Art, ErrorLine, Icon, messageOf } from "@rabbit-ears/web-ui";
import { Headline, Meta, Synopsis } from "../components/detail-parts";
import { BackLink } from "../components/tile";
import { useSession } from "../session";
import { FOLLOW, Stat, STATUS_LABEL, tintOf } from "./cards";

type Details = Schemas["DiscoverDetails"] & { reason?: string };
type Part = Schemas["DiscoverTitle"];
type Request = Schemas["MediaRequest"];

/** A collection movie the library has or a request holds; one whose request it left is open again. */
const heldPart = (p: Part) => !!p.itemId || (!!p.request && p.request.status !== "available");

/** Ticks every open row (All) or none (None); each is disabled while it would change nothing. */
function SelectAllNone({
  open,
  picked,
  set,
}: {
  open: number;
  picked: number;
  set: (all: boolean) => void;
}) {
  return (
    <span className="selectall">
      <span className="sub">Select</span>
      <button
        type="button"
        className="textbtn"
        disabled={picked === open}
        onClick={() => set(true)}
      >
        All
      </button>
      <span className="sub" aria-hidden>
        ·
      </span>
      <button type="button" className="textbtn" disabled={!picked} onClick={() => set(false)}>
        None
      </button>
    </span>
  );
}

const requestError = (e: unknown) =>
  e instanceof ApiError && e.code === "available"
    ? "This title is already in the library."
    : e instanceof ApiError && e.code === "request_declined"
      ? "This title’s request was declined."
      : messageOf(e);

export default function RequestTitlePage({ kind }: { kind: "movie" | "show" }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const tmdbId = Number(useParams().tmdbId);
  const key = ["discover", kind, tmdbId];
  const { data: d } = useSuspenseQuery({
    queryKey: key,
    queryFn: async (): Promise<Details> => {
      const params = { params: { path: { tmdbId } } };
      const t = await ok(
        kind === "movie"
          ? api.GET("/discover/movies/{tmdbId}", params)
          : api.GET("/discover/shows/{tmdbId}", params),
      );
      // The request's own page holds the reason; a reader who may not see it goes without.
      const why = t.request && ["declined", "failed"].includes(t.request.status);
      const reason = why
        ? await ok(
            api.GET("/requests/{requestId}", { params: { path: { requestId: t.request!.id } } }),
          ).then(
            (r) => r.reason,
            () => undefined,
          )
        : undefined;
      return { ...t, reason };
    },
    ...FOLLOW,
  });
  const [picked, setPicked] = useState<ReadonlySet<number>>(new Set());
  const [pickedParts, setPickedParts] = useState<ReadonlySet<number>>(new Set());
  /** Puts a new request on the page: on the title, its seasons, and its row in the collection. */
  const record = (r: Request) =>
    qc.setQueryData<Details>(key, (old) => {
      if (!old) return old;
      const held = { id: r.id, status: r.status, mine: true };
      const self = r.tmdbId === old.tmdbId;
      return {
        ...old,
        ...(self && {
          request: held,
          seasons: old.seasons.map((s) => ({
            ...s,
            requested: r.seasons.some((x) => x.number === s.number),
          })),
        }),
        ...(old.collection && {
          collection: {
            ...old.collection,
            parts: old.collection.parts.map((p) =>
              p.tmdbId === r.tmdbId ? { ...p, request: held } : p,
            ),
          },
        }),
      };
    });
  // A conflict means the title's state changed under the page.
  const conflict = (e: unknown) => {
    if (e instanceof ApiError && e.status === 409) void qc.invalidateQueries({ queryKey: key });
  };
  const send = useMutation({
    mutationFn: (seasons?: number[]) =>
      ok(api.POST("/requests", { body: { kind, tmdbId, ...(seasons && { seasons }) } })),
    onSuccess: record,
    onError: conflict,
  });
  // One request per movie, in turn; each that succeeds shows at once, and the first refusal is
  // said after the rest are tried.
  const sendParts = useMutation({
    mutationFn: async (ids: number[]) => {
      let failed: unknown;
      for (const id of ids) {
        try {
          record(await ok(api.POST("/requests", { body: { kind: "movie", tmdbId: id } })));
        } catch (e) {
          failed ??= e;
        }
      }
      if (failed) throw failed;
    },
    onSuccess: () => setPickedParts(new Set()),
    onError: conflict,
  });

  const status = d.request?.status;
  const closed = status === "declined";
  const openSeasons = d.seasons.filter((s) => !s.available && !s.requested);
  const fresh = openSeasons.filter((s) => picked.has(s.number));
  const toggleIn = (set: typeof setPicked) => (n: number) =>
    set((p) => {
      const next = new Set(p);
      if (!next.delete(n)) next.add(n);
      return next;
    });
  const toggle = toggleIn(setPicked);
  const toggleRow = toggleIn(setPickedParts);
  const parts = d.collection?.parts ?? [];
  const openParts = parts.filter((p) => !heldPart(p));
  const freshParts = openParts.filter((p) => pickedParts.has(p.tmdbId));
  const library = d.itemId ? (
    <Link className="btn s" to={`/${kind}/${d.itemId}`}>
      <span className="ok">
        <Icon name="check" size={16} />
      </span>
      Available
      <Icon name="chevron-right" size={16} />
    </Link>
  ) : null;
  // A movie shows any request that still holds it; a show, whose seasons say the rest, only a dead end.
  const badge =
    status && (kind === "movie" ? status !== "available" : closed || status === "failed") ? (
      <span className={`rstate c-${status}`}>{STATUS_LABEL[status]}</span>
    ) : null;
  const ask = (
    <button
      className="btn p"
      type="button"
      disabled={send.isPending || (kind === "show" && !fresh.length)}
      onClick={() => send.mutate(kind === "show" ? fresh.map((s) => s.number) : undefined)}
    >
      <Icon name="plus" size={16} />
      Request
    </button>
  );
  const lead = library ?? badge ?? (kind === "movie" ? ask : null);

  return (
    <>
      <BackLink to="/requests">Requests</BackLink>
      <div className="detail">
        <Art id={tintOf(tmdbId)} src={d.posterUrl} kind={placeholderKind(kind)} cls="poster220" />
        <div className="info">
          <Headline name={d.title} year={d.releaseDate?.slice(0, 4)} />
          <Meta>
            {runtime(d.runtimeMinutes)}
            {kind === "show" && d.seasons.length > 0 && plural(d.seasons.length, "season")}
            {d.genres.join(", ")}
            {kind === "movie" && !!d.releaseDate && `Released ${airDate(d.releaseDate)}`}
          </Meta>
          {lead ? (
            <div className="actions crow">
              <div className="lead">{lead}</div>
            </div>
          ) : null}
          {kind === "movie" ? (
            <ErrorLine message={send.error ? requestError(send.error) : undefined} />
          ) : null}
          {d.reason ? (
            <p className="reason">
              <b>Reason</b>
              {d.reason}
            </p>
          ) : null}
          <Synopsis text={d.overview} />
        </div>
      </div>
      {d.collection ? (
        <section aria-label={d.collection.name}>
          <div className="sechead">
            <h2 className="sec">{d.collection.name}</h2>
            <SelectAllNone
              open={openParts.length}
              picked={freshParts.length}
              set={(all) => setPickedParts(new Set(all ? openParts.map((p) => p.tmdbId) : []))}
            />
          </div>
          <ul className="seasons">
            {parts.map((p) => {
              const held = heldPart(p);
              const state = p.itemId ? "available" : held ? p.request!.status : undefined;
              return (
                <li key={p.tmdbId}>
                  <label className={`season${held ? " locked" : ""}`}>
                    <input
                      type="checkbox"
                      checked={held || pickedParts.has(p.tmdbId)}
                      disabled={held}
                      onChange={() => toggleRow(p.tmdbId)}
                    />
                    <span className="grow">
                      <span className="line1">
                        <b>{p.title}</b>
                        {p.tmdbId === tmdbId ? <span className="thismovie">This movie</span> : null}
                      </span>
                      {p.releaseDate ? (
                        <span className="sub">{p.releaseDate.slice(0, 4)}</span>
                      ) : null}
                    </span>
                    {state ? <Stat status={state} /> : null}
                  </label>
                </li>
              );
            })}
          </ul>
          <div className="actions">
            <button
              className="btn p"
              type="button"
              disabled={sendParts.isPending || !freshParts.length}
              onClick={() => sendParts.mutate(freshParts.map((p) => p.tmdbId))}
            >
              <Icon name="plus" size={16} />
              Request
            </button>
            <span className="sub" style={{ alignSelf: "center" }}>
              {freshParts.length
                ? `${plural(freshParts.length, "movie")} selected`
                : "Nothing selected"}
            </span>
          </div>
          <ErrorLine message={sendParts.error ? requestError(sendParts.error) : undefined} />
        </section>
      ) : null}
      {kind === "show" ? (
        <section aria-label="Seasons">
          <div className="sechead">
            <h2 className="sec">Seasons</h2>
            {closed ? null : (
              <SelectAllNone
                open={openSeasons.length}
                picked={fresh.length}
                set={(all) => setPicked(new Set(all ? openSeasons.map((s) => s.number) : []))}
              />
            )}
          </div>
          <ul className="seasons">
            {d.seasons.map((s) => {
              const held = s.available || s.requested;
              return (
                <li key={s.number}>
                  <label className={`season${held || closed ? " locked" : ""}`}>
                    <input
                      type="checkbox"
                      checked={held || picked.has(s.number)}
                      disabled={held || closed}
                      onChange={() => toggle(s.number)}
                    />
                    <span className="grow">
                      <b>{s.name || `Season ${s.number}`}</b>
                      <span className="sub">
                        {join(plural(s.episodes, "episode"), s.airDate?.slice(0, 4))}
                      </span>
                    </span>
                    {s.available ? (
                      <Stat status="available" />
                    ) : s.requested ? (
                      <Stat status={status ?? "pending"} />
                    ) : null}
                  </label>
                </li>
              );
            })}
          </ul>
          {closed ? null : (
            <div className="actions">
              {ask}
              <span className="sub" style={{ alignSelf: "center" }}>
                {fresh.length
                  ? `${plural(fresh.length, "season")} selected`
                  : "Nothing new to request"}
              </span>
            </div>
          )}
          <ErrorLine message={send.error ? requestError(send.error) : undefined} />
        </section>
      ) : null}
    </>
  );
}
