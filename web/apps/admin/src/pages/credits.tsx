// What the server credits: its data and services, the works its extensions use, and the open-source
// packages the admin bundles and Go modules the server compiles in, each opening to its license.
import { Fragment, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { ok, type Schemas } from "@rabbit-ears/core";
import { Credits, ErrorLine, Icon, loadOpenSource, messageOf } from "@rabbit-ears/web-ui";
import { useAdmin } from "../session";

const Title = ({ children }: { children: ReactNode }) => <h1>{children}</h1>;

function ExtensionCredits({ of }: { of: Schemas["ExtensionCredits"][] }) {
  return (
    <>
      <h3>Extensions</h3>
      <ul>
        {of.map((e) => (
          <Fragment key={e.id}>
            <li className="group">
              <h4>{e.name}</h4>
            </li>
            {e.credits.map((c) => (
              <li key={`${c.name} ${c.url}`}>
                <a href={c.url} target="_blank" rel="noreferrer">
                  <span className="name">
                    <b>{c.name}</b>
                    {c.notice ? <span className="meta">{c.notice}</span> : null}
                  </span>
                  <span className="meta">{c.license}</span>
                  <Icon lucide="external-link" size={16} />
                </a>
              </li>
            ))}
          </Fragment>
        ))}
      </ul>
    </>
  );
}

export default function CreditsPage() {
  const { api } = useAdmin();
  const credits = useQuery({ queryKey: ["credits"], queryFn: () => ok(api.GET("/credits")) });
  const packages = useQuery({ queryKey: ["open-source"], queryFn: loadOpenSource });
  const error = credits.error ?? packages.error;
  const crediting = credits.data?.extensions.filter((e) => e.credits.length) ?? [];
  return (
    <>
      <Credits
        heading={Title}
        sources={credits.data?.sources ?? []}
        packages={packages.data ?? []}
        extensions={crediting.length ? <ExtensionCredits of={crediting} /> : null}
      />
      <ErrorLine message={error ? messageOf(error) : undefined} />
    </>
  );
}
