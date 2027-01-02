// The Watched button of a details page: one title's, or a container's every title.
import { ok } from "@rabbit-ears/core";
import { markWatched, type WatchStep } from "@rabbit-ears/core/watched";
import { useSession } from "../session";
import { WatchToggle } from "./youtube-parts";

/** Marks itemId watched, or unwatched at step 100 with no position; a position is cleared either way. */
export function ItemWatchToggle({
  itemId,
  step,
  positionMs,
}: {
  itemId: string;
  step: WatchStep;
  positionMs?: number;
}) {
  const { api, profile } = useSession();
  return (
    <WatchToggle
      step={step}
      positionMs={positionMs}
      onToggle={(watched) =>
        ok(
          api.PUT("/profiles/{profileId}/watch-state/{itemId}", {
            params: { path: { profileId: profile.id, itemId } },
            body: { watched, positionMs: 0 },
          }),
        )
      }
    />
  );
}

/** Marks every title under ids watched or unwatched: a show or season id marks its episodes. */
export function ContainerWatchToggle({ ids, step }: { ids: string[]; step: WatchStep }) {
  const session = useSession();
  return <WatchToggle step={step} onToggle={(watched) => markWatched(session, ids, watched)} />;
}
