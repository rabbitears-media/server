// Settings' Account: the avatar and its color, then Password, PIN, Admin, Leave this household
// and Delete account, and the pages for the password and the PIN. A kid has the first part only.
import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { ApiError, MIN_PASSWORD, ok } from "@rabbit-ears/core";
import { Avatar, ErrorLine, Field, Icon, Input, messageOf, useBusy } from "@rabbit-ears/web-ui";
import { BackLink } from "../components/tile";
import { useSession } from "../session";
import { DeleteAccountButton } from "./delete-account";
import { usePrefs } from "./context";
import { AskDialog, Heading, Row, Swatches, Switch } from "./ui";

/** A row that opens another page, its chevron decor. */
const Lnk = ({
  title,
  to,
  text,
  reload,
}: {
  title: string;
  to: string;
  text?: string;
  reload?: boolean;
}) => {
  const inner = (
    <>
      <span>
        <b>{title}</b>
        {text ? <span className="sub">{text}</span> : null}
      </span>
      <Icon name="chevron-right" size={16} />
    </>
  );
  return reload ? (
    <a className="lnk" href={to}>
      {inner}
    </a>
  ) : (
    <Link className="lnk" to={to}>
      {inner}
    </Link>
  );
};

/**
 * An adult only visiting this household leaves it; their own household and things stay. The
 * server signs out a device of the leaving adult's own; any other goes back to Who's watching.
 */
function Leave({ close }: { close: () => void }) {
  const { api, profile, reload } = useSession();
  const navigate = useNavigate();
  return (
    <AskDialog
      title="Leave this household?"
      text="You stay in your own household. Nothing of yours is deleted."
      go="Leave"
      onClose={close}
      act={async () => {
        await ok(
          api.DELETE("/profiles/{profileId}", { params: { path: { profileId: profile.id } } }),
        );
        void navigate("/who");
        await reload();
      }}
    />
  );
}

/**
 * The avatar beside the name; a switch for the adult's Gravatar picture while the server offers
 * one; and the monogram's color, whenever no Gravatar picture stands in for it.
 */
function Avatars() {
  const { me, profile } = useSession();
  const { save } = usePrefs();
  const offered = me.gravatar && profile.kind === "adult";
  const picture = offered && profile.useGravatar !== false;
  const [color, setColor] = useState(profile.color);
  return (
    <>
      <div className="ident">
        <Avatar p={profile} size={64} />
        <b>{profile.name}</b>
      </div>
      {offered ? (
        <Row title="Use Gravatar">
          <Switch
            label="Use Gravatar"
            checked={picture}
            onChange={(useGravatar) => save({ useGravatar })}
          />
        </Row>
      ) : null}
      {picture ? null : (
        <div className="colors">
          <b>Monogram color</b>
          <Swatches
            label="Monogram color"
            value={color}
            onPick={(hex) => {
              setColor(hex);
              void save({ color: hex }).then((saved) => saved || setColor(profile.color));
            }}
          />
        </div>
      )}
    </>
  );
}

/** A visiting adult leaves in place of setting a PIN; Admin is the admin's only. */
export function Account() {
  const { me, profile } = useSession();
  const [leaving, setLeaving] = useState(false);
  if (profile.kind === "kid")
    return (
      <>
        <Heading>Account</Heading>
        <Avatars />
      </>
    );
  return (
    <>
      <Heading>Account</Heading>
      <Avatars />
      <hr />
      <Lnk title="Password" to="/settings/account/password" />
      {profile.present ? (
        <Row
          title="Leave this household"
          text="You stay in your own household. Nothing of yours is deleted."
        >
          <button className="btn s" type="button" onClick={() => setLeaving(true)}>
            Leave this household…
          </button>
        </Row>
      ) : (
        <Lnk
          title="PIN"
          to="/settings/account/pin"
          text="Four digits, asked for when anyone switches to you."
        />
      )}
      {me.account.isAdmin ? <Lnk title="Admin" to="/admin/" reload /> : null}
      <Row title="Delete account" text="Removes your account and what is yours from this server.">
        <DeleteAccountButton />
      </Row>
      {leaving ? <Leave close={() => setLeaving(false)} /> : null}
    </>
  );
}

export function Password() {
  const { api, profile } = useSession();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [err, setErr] = useState<string>();
  const [done, setDone] = useState("");
  const { busy, run } = useBusy();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setDone("");
    // Same rules as choosing one on a join link.
    if (next.length < MIN_PASSWORD) return setErr(`Use at least ${MIN_PASSWORD} characters.`);
    if (next !== again) return setErr("The new passwords do not match.");
    return run(async () => {
      try {
        await ok(
          api.PUT("/me/password", { body: { currentPassword: current, newPassword: next } }),
        );
        setErr(undefined);
        setCurrent("");
        setNext("");
        setAgain("");
        setDone("Password changed.");
      } catch (x) {
        setErr(
          x instanceof ApiError && x.status === 403
            ? "The current password is wrong."
            : messageOf(x),
        );
      }
    });
  };
  return (
    <>
      <BackLink to="/settings/account">Account</BackLink>
      <Heading>Change password</Heading>
      <p className="sub">For {profile.name}. Your other devices are signed out.</p>
      <form onSubmit={(e) => void submit(e)}>
        <Field label="Current password">
          <Input
            type="password"
            required
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
          />
        </Field>
        <Field label="New password">
          <Input
            type="password"
            required
            autoComplete="new-password"
            value={next}
            onChange={(e) => setNext(e.target.value)}
          />
        </Field>
        <Field label="Confirm new password">
          <Input
            type="password"
            required
            autoComplete="new-password"
            value={again}
            onChange={(e) => setAgain(e.target.value)}
          />
        </Field>
        <ErrorLine message={err} />
        <p className="sub" role="status">
          {done}
        </p>
        <div className="end">
          <button className="btn p" type="submit" disabled={busy}>
            Save
          </button>
        </div>
      </form>
    </>
  );
}

export function Pin() {
  const { api, profile } = useSession();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [code, setCode] = useState("");
  const [err, setErr] = useState<string>();
  const { busy, run: once } = useBusy();
  const path = { params: { path: { profileId: profile.id } } };
  // The page Account that follows is drawn from /me again, which says whether a PIN is set.
  const run = (act: () => Promise<unknown>) =>
    once(async () => {
      try {
        await act();
        void navigate("/settings/account", { replace: true });
        await qc.refetchQueries({ queryKey: ["me"] });
      } catch (x) {
        setErr(messageOf(x));
      }
    });
  return (
    <>
      <BackLink to="/settings/account">Account</BackLink>
      <Heading>{profile.hasPin ? "Change your PIN" : "Set a PIN"}</Heading>
      <p className="sub">Four digits, asked for when anyone switches to you.</p>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void run(() =>
            ok(api.PUT("/profiles/{profileId}/pin", { ...path, body: { pin: code } })),
          );
        }}
      >
        <Field label="PIN">
          <Input
            type="password"
            required
            inputMode="numeric"
            maxLength={4}
            pattern="[0-9]{4}"
            autoComplete="off"
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        </Field>
        <ErrorLine message={err} />
        <div className="end">
          {profile.hasPin ? (
            <button
              className="btn s"
              type="button"
              disabled={busy}
              onClick={() => void run(() => ok(api.DELETE("/profiles/{profileId}/pin", path)))}
            >
              Remove PIN
            </button>
          ) : null}
          <button className="btn p" type="submit" disabled={busy}>
            Save
          </button>
        </div>
      </form>
    </>
  );
}
