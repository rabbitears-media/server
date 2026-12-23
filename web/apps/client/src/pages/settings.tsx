// The active profile's Settings: who they are and their Color beside the sections, and the
// chosen section's pane. Below the phone breakpoint the stylesheet shows the list alone until a
// section is picked, then that section alone. A kid has only the sections of their own settings.
import { Fragment, Suspense, useMemo, useState, type ReactNode } from "react";
import { Link, Navigate, useParams } from "react-router";
import { ok, type Schemas } from "@rabbit-ears/core";
import { Avatar, ErrorLine, Icon, messageOf } from "@rabbit-ears/web-ui";
import { useSession } from "../session";
import { Account, Password, Pin } from "../settings/account";
import { PrefsContext, type Prefs } from "../settings/context";
import Friends, { useFriendRequests } from "../settings/friends";
import HouseholdPane from "../settings/household";
import { Browsing, Playback, ThisBrowser, WhatsNew } from "../settings/panes";
import {
  GROUPS,
  KID_SECTIONS,
  prefsRoute,
  SECTIONS,
  type HouseholdPage,
  type Section,
} from "../settings/route";
import Troubleshooting from "../settings/troubleshooting";
import { Swatches } from "../settings/ui";

export default function SettingsPage() {
  const { profile } = useSession();
  const args = (useParams()["*"] ?? "").split("/").filter(Boolean);
  // Any address but one of a kid's sections is the list for a kid.
  if (
    profile.kind === "kid" &&
    args.length &&
    (!KID_SECTIONS.includes(args[0] as Section) || args.length > 1)
  )
    return <Navigate replace to="/settings" />;
  return <Settings args={args} />;
}

function Settings({ args }: { args: string[] }) {
  const { api, profile, reload } = useSession();
  const kid = profile.kind === "kid";
  const { section, picked, id, ...r } = prefsRoute(args);
  // A visiting adult has no PIN here and manages nothing; such an address shows its section.
  const sub = profile.present && r.sub !== "password" ? undefined : r.sub;
  const [error, setError] = useState<string>();
  const requests = useFriendRequests(!kid);
  const incoming = requests.data?.incoming.length ?? 0;

  const prefs: Prefs = useMemo(
    () => ({
      picked,
      fail: (x) => setError(messageOf(x)),
      async save(body: Schemas["ProfilePreferences"]) {
        try {
          await ok(
            api.PUT("/profiles/{profileId}/preferences", {
              params: { path: { profileId: profile.id } },
              body,
            }),
          );
          // The header, and every listing that hides kids' content, answer from /me again.
          await reload();
        } catch (x) {
          setError(messageOf(x));
        }
      },
    }),
    [api, profile.id, picked, reload],
  );

  let body: ReactNode;
  if (section === "browsing") body = <Browsing />;
  else if (section === "playback") body = <Playback />;
  else if (section === "this-browser") body = <ThisBrowser />;
  else if (section === "friends") body = <Friends />;
  else if (section === "household")
    body = <HouseholdPane sub={sub as HouseholdPage | undefined} id={id} />;
  else if (section === "whats-new") body = <WhatsNew />;
  else if (section === "troubleshooting") body = <Troubleshooting />;
  else if (sub === "password") body = <Password />;
  else if (sub === "pin") body = <Pin />;
  else body = <Account />;

  // A group keeps its color when a kid's list leaves some of it out.
  const groups = GROUPS.map((g, n) => ({
    n,
    keys: g.filter((k) => !kid || KID_SECTIONS.includes(k)),
  })).filter((g) => g.keys.length);
  return (
    <PrefsContext.Provider value={prefs}>
      <div className={`prefs${picked ? " picked" : ""}`}>
        {picked && !sub ? (
          <Link className="up back" to="/settings">
            <Icon name="back" size={16} />
            Settings
          </Link>
        ) : null}
        <nav aria-label="Settings sections">
          <h1>Settings</h1>
          <div className="ident">
            <Avatar p={profile} size={40} />
            <b>{profile.name}</b>
          </div>
          {/* A Gravatar picture stands in for the color, which stays stored. */}
          {profile.avatarUrl || kid ? null : (
            <Swatches value={profile.color} onPick={(color) => void prefs.save({ color })} />
          )}
          {groups.map(({ n, keys }, i) => (
            <Fragment key={n}>
              {i ? <hr /> : null}
              <div className={`grp g${n + 1}`}>
                {keys.map((key) => (
                  <Link
                    key={key}
                    className="cat"
                    to={`/settings/${key}`}
                    aria-current={key === section ? "page" : undefined}
                    aria-label={
                      key === "friends" && incoming
                        ? `Friends, ${incoming} request${incoming === 1 ? "" : "s"}`
                        : undefined
                    }
                  >
                    <Icon lucide={SECTIONS[key].icon} size={18} />
                    <span className="lbl">{SECTIONS[key].label}</span>
                    {key === "friends" ? (
                      <span className="n" aria-hidden="true" hidden={!incoming}>
                        {incoming || ""}
                      </span>
                    ) : null}
                  </Link>
                ))}
              </div>
            </Fragment>
          ))}
        </nav>
        <section className="pane">
          <PaneBody>{body}</PaneBody>
          <ErrorLine message={error} />
        </section>
      </div>
    </PrefsContext.Provider>
  );
}

/** A pane reads its own data while the sections beside it stay. */
const PaneBody = ({ children }: { children: ReactNode }) => (
  <Suspense fallback={<p className="sub">Loading</p>}>{children}</Suspense>
);
