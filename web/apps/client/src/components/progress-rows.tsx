// A collection's progress section of More: Start over plays the first row from its start in a new
// run, Skip to next moves past the current row, Dismiss ends the run and forgets the position.
import { useNavigate } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import {
  clearProgress,
  moveProgress,
  startHref,
  type Container,
  type Progress,
} from "@rabbit-ears/core/progress";
import { DISMISS } from "@rabbit-ears/core/copy";
import { MenuItem } from "@rabbit-ears/web-ui";
import { useSession } from "../session";

export function ProgressRows({
  container,
  progress,
  first,
}: {
  container: Container;
  progress: Progress;
  first?: { itemId: string };
}) {
  const session = useSession();
  const navigate = useNavigate();
  const qc = useQueryClient();
  // What shows the container's progress: its page, and Home's continue-watching rows.
  const refresh = () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: [container.kind, container.id] }),
      qc.invalidateQueries({ queryKey: ["home"] }),
    ]);
  return (
    <>
      {first ? (
        <MenuItem
          onSelect={async () => {
            await moveProgress(session, container, {
              index: 0,
              itemId: first.itemId,
              restart: true,
            });
            void navigate(`${startHref(container, first.itemId, 0)}&pos=0`);
          }}
        >
          Start over
        </MenuItem>
      ) : null}
      {progress.itemId ? (
        <MenuItem
          onSelect={async () => {
            await moveProgress(session, container, {
              index: progress.index,
              itemId: progress.itemId!,
              skip: true,
            });
            await refresh();
          }}
        >
          Skip to next
        </MenuItem>
      ) : null}
      <MenuItem
        onSelect={async () => {
          await clearProgress(session, container, true);
          await refresh();
        }}
      >
        {DISMISS}
      </MenuItem>
    </>
  );
}
