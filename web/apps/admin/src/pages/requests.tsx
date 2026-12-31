// The request queue: every request for a title outside the library, with the actions that move
// one along, read again on each request event while in view. Requests for movies of one collection gather
// under its header, whose actions move every request shown in it.
import { useDeferredValue, useEffect, useState, type FormEvent } from "react";
import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { ok, type Schemas } from "@rabbit-ears/core";
import { follow } from "@rabbit-ears/core/live";
import { plural } from "@rabbit-ears/core/format";
import {
  Art,
  Dialog,
  documentVisibility,
  ErrorLine,
  Field,
  Icon,
  messageOf,
  toast,
  useBusy,
} from "@rabbit-ears/web-ui";
import {
  Card,
  Confirming,
  FormEnd,
  Grid,
  Header,
  Sub,
  Tag,
  When,
  type Col,
  type GridGroup,
} from "../components/common";
import { useAdmin } from "../session";
import "@rabbit-ears/web-ui/admin-requests.css";

type Request = Schemas["MediaRequest"];
type Status = Schemas["MediaRequestStatus"];

const REASON_MAX = 500;
const PAGE = ["requests-page"];

const LABELS: Record<Status, string> = {
  pending: "Pending",
  approved: "Approved",
  processing: "Processing",
  failed: "Failed",
  declined: "Declined",
  available: "Available",
};
const TAGS: Record<Status, string | undefined> = {
  pending: "warn",
  approved: undefined,
  processing: "report",
  failed: "err",
  declined: "mute",
  available: "ok",
};
const ORDER = Object.keys(LABELS) as Status[];
// The statuses the caption counts: what is still open.
const OPEN: Status[] = ["pending", "approved", "processing", "failed"];
const DECLINABLE: Status[] = ["pending", "approved", "processing", "failed"];

const who = (r: Request) => (r.requesters ?? []).map((q) => q.name).join(", ");
const year = (r: Request) => r.releaseDate?.slice(0, 4);

/** What is declined: one request, or those of a collection with its name. */
type Declining = { rs: Request[]; collection?: string };

/** The requests of rs, one after another; the first refusal is thrown after the rest are tried. */
async function each(rs: Request[], run: (r: Request) => Promise<void>) {
  let failed: unknown;
  for (const r of rs) {
    try {
      await run(r);
    } catch (x) {
      failed ??= x;
    }
  }
  if (failed) throw failed;
}

function DeclineDialog({
  d: { rs, collection },
  decline,
  close,
}: {
  d: Declining;
  decline: (reason: string) => Promise<void>;
  close: () => void;
}) {
  const r = rs[0];
  const askers = [...new Set(rs.flatMap((x) => (x.requesters ?? []).map((q) => q.name)))].join(
    ", ",
  );
  const [reason, setReason] = useState("");
  const [err, setErr] = useState<string>();
  const { busy, run } = useBusy();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    return run(async () => {
      try {
        await decline(reason.trim());
        close();
      } catch (x) {
        setErr(messageOf(x));
      }
    });
  };
  return (
    <Dialog title="Decline request" onClose={close}>
      <p className="sub">
        {collection
          ? `${plural(rs.length, "request")} in ${collection}, asked for by ${askers || "no one"}.`
          : `${r.title}${year(r) ? ` (${year(r)})` : ""}, asked for by ${who(r) || "no one"}.`}
      </p>
      <form onSubmit={(e) => void submit(e)}>
        <Field
          label="Reason"
          hint={`Shown to the people who asked. ${REASON_MAX} characters at most.`}
        >
          <textarea
            className="in"
            rows={3}
            maxLength={REASON_MAX}
            placeholder="Why it was declined"
            value={reason}
            onChange={(e) => setReason(e.currentTarget.value)}
          />
        </Field>
        <ErrorLine message={err} />
        <FormEnd close={close} label="Decline" busy={busy} />
      </form>
    </Dialog>
  );
}

export default function RequestsPage() {
  const { api } = useAdmin();
  const qc = useQueryClient();
  const [status, setStatus] = useState<Status | "">("");
  // The old rows stay while a new filter's answer comes.
  const shown = useDeferredValue(status);
  const [declining, setDeclining] = useState<Declining>();
  // The server tells an admin of every request created or changed.
  useEffect(
    () =>
      follow(api, {
        kinds: ["request"],
        visibility: documentVisibility,
        onEvents: () => void qc.invalidateQueries({ queryKey: PAGE }),
      }),
    [api, qc],
  );
  const { data } = useSuspenseQuery({
    queryKey: [...PAGE, shown],
    staleTime: 0,
    // The server answers 403 while requests are off, so the list is read only while they are on.
    queryFn: async () => {
      const settings = await ok(api.GET("/settings"));
      if (!settings.requestsEnabled) return { settings, all: [], items: [] };
      const list = (s?: Status) =>
        ok(api.GET("/requests", { params: { query: s ? { status: s } : {} } })).then(
          (l) => l.items,
        );
      const all = await list();
      return { settings, all, items: shown ? await list(shown) : all };
    },
  });
  const { settings, all, items } = data;
  const again = () => qc.invalidateQueries({ queryKey: PAGE });
  const patch = (r: Request, body: Schemas["MediaRequestUpdate"]) =>
    ok(api.PATCH("/requests/{requestId}", { params: { path: { requestId: r.id } }, body })).then(
      () => undefined,
    );
  const approve = (rs: Request[]) => async () => {
    try {
      await each(rs, (r) => patch(r, { status: "approved" }));
    } catch (x) {
      toast(messageOf(x));
    }
    await again();
  };
  const group: GridGroup<Request> = {
    key: (r) => (r.collection ? String(r.collection.id) : undefined),
    head: (rs, open, toggle) => {
      const name = rs[0].collection!.name;
      const pending = rs.filter((r) => r.status === "pending");
      const declinable = rs.filter((r) => DECLINABLE.includes(r.status));
      const tally = ORDER.map((s) => [rs.filter((r) => r.status === s).length, s] as const)
        .filter(([n]) => n)
        .map(([n, s]) => `${n} ${LABELS[s].toLowerCase()}`)
        .join(" · ");
      return (
        <div className="collhead">
          <button
            type="button"
            className="chev"
            aria-expanded={open}
            aria-label={`${open ? "Collapse" : "Expand"} ${name}`}
            onClick={toggle}
          >
            <Icon name={open ? "chevron-down" : "chevron-right"} size={16} />
          </button>
          <span className="grow">
            <b>{name}</b>
            <span className="sub">{plural(rs.length, "request")}</span>
          </span>
          <span className="sub">{tally}</span>
          <div className="acts">
            {pending.length ? (
              <button type="button" className="ib p" onClick={() => void approve(pending)()}>
                Approve all
              </button>
            ) : null}
            {declinable.length ? (
              <button
                type="button"
                className="ib"
                onClick={() => setDeclining({ rs: declinable, collection: name })}
              >
                Decline all
              </button>
            ) : null}
          </div>
        </div>
      );
    },
  };
  const cols: Col<Request>[] = [
    {
      name: "Title",
      cell: (r) => (
        <span className="who">
          <Art id={r.id} src={r.posterUrl} cls="th" />
          <span>
            <b>{r.title}</b>
            {year(r) ? <span className="sub">{year(r)}</span> : null}
          </span>
        </span>
      ),
      sort: (r) => r.title,
    },
    { name: "Kind", cell: (r) => (r.kind === "show" ? "Show" : "Movie") },
    {
      name: "Seasons",
      cell: (r) => (r.seasons.length ? r.seasons.map((s) => s.number).join(", ") : <Sub>-</Sub>),
      sort: (r) => r.seasons.length,
    },
    { name: "Requesters", cell: (r) => who(r) || <Sub>-</Sub>, sort: who },
    {
      name: "Status",
      cell: (r) => (
        <div>
          <Tag kind={TAGS[r.status]}>{LABELS[r.status]}</Tag>
          {r.importedAt && r.status !== "available" ? (
            <div className="sub">Imported, not found in the library</div>
          ) : null}
        </div>
      ),
      sort: (r) => ORDER.indexOf(r.status),
    },
    { name: "Reason", cell: (r) => r.reason || <Sub>-</Sub>, sort: (r) => r.reason ?? "" },
    { name: "Age", cell: (r) => <When iso={r.createdAt} />, sort: (r) => Date.parse(r.createdAt) },
    {
      name: "",
      cell: (r) => (
        <div className="acts">
          {r.status === "pending" || r.status === "failed" ? (
            <button type="button" className="ib p" onClick={() => void approve([r])()}>
              {r.status === "failed" ? "Retry" : "Approve"}
            </button>
          ) : null}
          {DECLINABLE.includes(r.status) ? (
            <button type="button" className="ib" onClick={() => setDeclining({ rs: [r] })}>
              Decline
            </button>
          ) : null}
          <Confirming
            label="Delete"
            question={`Delete the request for ${r.title}? The people who asked lose it too.`}
            run={async () => {
              await ok(
                api.DELETE("/requests/{requestId}", { params: { path: { requestId: r.id } } }),
              );
              await again();
            }}
          />
        </div>
      ),
    },
  ];
  if (!settings.requestsEnabled)
    return (
      <div className="stack">
        <Header title="Requests" caption="Off" />
        <p className="warn">
          Requests are off. Turn them on in <Link to="/settings">Settings</Link>.
        </p>
      </div>
    );
  const caption = OPEN.map((s) => [all.filter((r) => r.status === s).length, s] as const)
    .filter(([n]) => n)
    .map(([n, s]) => `${n} ${s}`)
    .join(" - ");
  return (
    <div className="stack">
      <Header title="Requests" caption={caption || "None open"} />
      {settings.requestsAutoApprove ? (
        <p className="sub">
          New requests are approved automatically. Change this in{" "}
          <Link to="/settings">Settings</Link>.
        </p>
      ) : null}
      <Card title="All requests">
        <div className="filters">
          <select
            className="in"
            aria-label="Status"
            value={status}
            onChange={(e) => setStatus(e.currentTarget.value as Status | "")}
          >
            <option value="">All statuses</option>
            {ORDER.map((s) => (
              <option key={s} value={s}>
                {LABELS[s]}
              </option>
            ))}
          </select>
        </div>
        <Grid
          cols={cols}
          items={items}
          empty={shown ? "None with this status." : "No requests yet."}
          rowKey={(r) => r.id}
          group={group}
        />
      </Card>
      {declining ? (
        <DeclineDialog
          d={declining}
          close={() => setDeclining(undefined)}
          decline={(reason) =>
            each(declining.rs, (r) =>
              patch(r, { status: "declined", ...(reason && { reason }) }),
            ).finally(again)
          }
        />
      ) : null}
    </div>
  );
}
