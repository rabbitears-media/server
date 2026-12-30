import { useSuspenseQuery } from "@tanstack/react-query";
import type { Schemas } from "@rabbit-ears/core";
import { stepsOf } from "@rabbit-ears/core/watched";
import { shownScope } from "../live";
import { useSession } from "../session";

/**
 * The watch step of each of items, for their tiles' marks. Reads only their states, and again
 * when watching changes one of them, or, with a show among them, at most once a minute in view.
 */
export function useSteps(items: Pick<Schemas["Item"], "id" | "kind">[]) {
  const session = useSession();
  return useSuspenseQuery({
    queryKey: ["steps", items.map((i) => i.id)],
    queryFn: () => stepsOf(session, items),
    meta: { watch: () => shownScope(items) },
  }).data;
}
