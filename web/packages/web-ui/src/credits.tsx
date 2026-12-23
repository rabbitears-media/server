// The Credits both apps show: the services the server uses, anything the caller adds after them
// (the admin's extensions), and the open-source packages the app bundles, each opening to its
// license. open-source.json is written beside the bundle by the build.
import { useState, type ComponentType, type ReactNode } from "react";
import type { Schemas } from "@rabbit-ears/core";
import { Icon } from "./icon";

export interface OpenSourcePackage {
  name: string;
  version: string;
  /** An SPDX license identifier. */
  license: string;
  text: string;
}

export async function loadOpenSource(): Promise<OpenSourcePackage[]> {
  const res = await fetch(`${import.meta.env.BASE_URL}open-source.json`);
  if (!res.ok) throw new Error(`The open-source list did not load (${res.status}).`);
  return res.json();
}

const H2 = ({ children }: { children: ReactNode }) => <h2>{children}</h2>;

/** A section with no rows is left out, so one still loading shows nothing. */
export function Credits({
  sources,
  packages,
  extensions,
  heading: Heading = H2,
}: {
  sources: Schemas["CreditSource"][];
  packages: OpenSourcePackage[];
  /** Drawn between the services and the open-source packages. */
  extensions?: ReactNode;
  /** The title of the page, which a page that moves focus to its title supplies. */
  heading?: ComponentType<{ children: ReactNode }>;
}) {
  const [open, setOpen] = useState<OpenSourcePackage>();
  if (open)
    return (
      <div className="credits">
        <button className="back" type="button" onClick={() => setOpen(undefined)}>
          <Icon name="chevron-left" size={16} />
          Credits
        </button>
        <Heading>{open.name}</Heading>
        <p className="meta">
          Version {open.version} · {open.license}
        </p>
        <pre>{open.text}</pre>
      </div>
    );
  return (
    <div className="credits">
      <Heading>Credits</Heading>
      {sources.length ? (
        <>
          <h3>Data and services</h3>
          <ul>
            {sources.map((s) => (
              <li key={s.name}>
                <a href={s.url} target="_blank" rel="noreferrer">
                  <span className="name">
                    <b>{s.name}</b>
                    <span className="meta">{s.notice}</span>
                  </span>
                  <Icon name="external-link" size={16} />
                </a>
              </li>
            ))}
          </ul>
        </>
      ) : null}
      {extensions}
      {packages.length ? (
        <>
          <h3>Open-source software</h3>
          <ul>
            {packages.map((p) => (
              <li key={`${p.name}@${p.version}`}>
                <button type="button" onClick={() => setOpen(p)}>
                  <span className="name">{p.name}</span>
                  <span className="meta">{p.license}</span>
                  <Icon name="chevron-right" size={16} />
                </button>
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </div>
  );
}
