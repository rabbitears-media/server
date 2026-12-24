import { useSuspenseQuery } from "@tanstack/react-query";
import type { Schemas } from "@rabbit-ears/core";
import { stepsOf } from "@rabbit-ears/core/watched";
import { useSession } from "../session";

/**
 * The watch step of each of items, for their tiles' marks. Reads only the states their kinds
 * need, and again, at most once a minute in view, when watching or a container's progress changes.
 */
export function useSteps(items: Pick<Schemas["Item"], "kind">[]) {
  const session = useSession();
  const shows = items.some((i) => i.kind === "show");
  const others = items.some((i) => i.kind !== "show");
  return useSuspenseQuery({
    queryKey: ["steps", shows, others],
    queryFn: () => stepsOf(session, items),
    // It reads every state, and a show's step derives from episodes it does not list.
    meta: { watch: () => "aggregate" },
  }).data;
}
