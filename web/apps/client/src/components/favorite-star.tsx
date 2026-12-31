// The Favorite star of a title, list or song: outlined off, filled on. Which items are starred is
// one read of the profile's favorites of a kind, kept in the query cache, so every star and every
// Favorites filter on the page agree.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { favoriteIds, setFavorite, type FavoriteKind } from "@rabbit-ears/core/favorites";
import { Icon, messageOf, toast } from "@rabbit-ears/web-ui";
import { useSession } from "../session";

// Held as an array, which a refetch shares where nothing changed; readers get a Set.
type Ids = string[];

const sets = new WeakMap<Ids, ReadonlySet<string>>();
/** The Set of an array of ids, built once per array: every star reads the same one. */
const setOf = (ids: Ids) => {
  let set = sets.get(ids);
  if (!set) sets.set(ids, (set = new Set(ids)));
  return set;
};

/** The query of the ids the profile starred of kind, for a filter that reads them too. */
export const starredQuery = (session: ReturnType<typeof useSession>, kind: FavoriteKind) => ({
  queryKey: ["favorites", session.profile.id, kind],
  queryFn: async (): Promise<Ids> => [...(await favoriteIds(session, kind))],
});

/** The ids the profile starred of kind, once read; failed when the read was refused. */
export function useStarred(kind: FavoriteKind, enabled = true) {
  const q = useQuery({ ...starredQuery(useSession(), kind), enabled });
  return { ids: q.data && setOf(q.data), failed: q.isError };
}

/**
 * The Favorite toggle for item id. It stays disabled until the profile's favorites say which it
 * is, and for good when they cannot be read; open keeps a row's star usable, unstarred, in that
 * case.
 */
export function FavoriteStar({
  kind,
  id,
  open = false,
}: {
  kind: FavoriteKind;
  id: string;
  open?: boolean;
}) {
  const session = useSession();
  const qc = useQueryClient();
  // Selecting this star's own answer keeps the star from drawing again when another one flips.
  const { data: starred, isError: failed } = useQuery({
    ...starredQuery(session, kind),
    select: (ids) => setOf(ids).has(id),
  });
  const on = !!starred;
  const flip = useMutation({
    mutationFn: () => setFavorite(session, id, !on),
    onSuccess: () => {
      qc.setQueryData<Ids>(starredQuery(session, kind).queryKey, (was = []) =>
        on ? was.filter((x) => x !== id) : [...was.filter((x) => x !== id), id],
      );
      // A list the server filters to favorites holds one more or one less.
      void qc.invalidateQueries({ predicate: (q) => q.meta?.starred === kind });
    },
    onError: (x) => toast(messageOf(x)),
  });
  return (
    <button
      type="button"
      className="btn s star"
      aria-label="Favorite"
      title="Favorite"
      aria-pressed={on}
      disabled={starred === undefined && !(open && failed)}
      onClick={() => flip.mutate()}
    >
      <Icon name={on ? "star-filled" : "star"} size={16} />
    </button>
  );
}
