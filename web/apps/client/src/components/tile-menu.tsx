// The More menu of Home's Continue watching and Next up tiles: Dismiss takes the title out of
// both rows, ending every run that is at it, and keeps its watched marks.
import type { ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { DISMISS } from "@rabbit-ears/core/copy";
import { dismissItem } from "@rabbit-ears/core/watched";
import { Icon, Menu, MenuItem } from "@rabbit-ears/web-ui";
import { WATCHING_QUERIES } from "../live";
import { useSession } from "../session";

export function DismissMenu({
  itemId,
  name,
  className = "btn s ico",
}: {
  itemId: string;
  name: string;
  className?: string;
}) {
  const session = useSession();
  const qc = useQueryClient();
  const label = `More for ${name}`;
  return (
    <Menu
      label={label}
      trigger={(t) => (
        <button className={className} type="button" aria-label={label} title="More" {...t}>
          <Icon name="ellipsis" size={16} />
        </button>
      )}
    >
      <MenuItem
        onSelect={async () => {
          await dismissItem(session, itemId, true);
          await qc.invalidateQueries(WATCHING_QUERIES);
        }}
      >
        {DISMISS}
      </MenuItem>
    </Menu>
  );
}

/** A tile with its More menu over its top right corner. */
export function MenuTile({
  itemId,
  name,
  children,
}: {
  itemId: string;
  name: string;
  children: ReactNode;
}) {
  return (
    <div className="tilewrap">
      {children}
      <div className="tilemore">
        <DismissMenu itemId={itemId} name={name} />
      </div>
    </div>
  );
}
