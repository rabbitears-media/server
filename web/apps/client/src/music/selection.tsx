// Selection mode over a library grid or list: Select or a tile's checkbox enters it, a click
// toggles an item, Shift-click a range, Cmd/Ctrl-A every loaded item, and Escape or the bar's
// Done leaves. The bar applies each action to what is picked.
import { useCallback, useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import { Icon } from "@rabbit-ears/web-ui";
import { InBar } from "../shell/in-bar";
import { clickPick } from "../components/select-bar";

/** What an item holds while selecting: it toggles instead of acting, and says whether it is picked. */
const pickProps = (id: string, selected: boolean, pick: (id: string, shift: boolean) => void) => ({
  role: "option",
  "aria-selected": selected,
  // Cmd/Ctrl- and Shift-click would open a tab or window, Shift-press extend the text.
  onClickCapture: (e: MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    pick(id, e.shiftKey);
  },
  onMouseDownCapture: (e: MouseEvent) => e.shiftKey && e.preventDefault(),
});

/** Selection over the items of order, the ids as the page lists them. */
export function useSelection(order: string[]) {
  const [on, setOn] = useState(false);
  const [state, setState] = useState<{ picked: ReadonlySet<string>; anchor?: string }>({
    picked: new Set(),
  });
  const latest = useRef(order);
  useEffect(() => void (latest.current = order));
  const leave = () => {
    setOn(false);
    setState({ picked: new Set() });
  };
  useEffect(() => {
    if (!on) return;
    const key = (e: KeyboardEvent) => {
      const el = e.target as Element;
      // A dialog or menu the bar opened handles its own keys.
      if (el.closest?.("[role=dialog], [role=menu]")) return;
      if (e.key === "Escape") return leave();
      if (
        !el.closest?.("input, textarea, select") &&
        e.key.toLowerCase() === "a" &&
        (e.metaKey || e.ctrlKey)
      ) {
        e.preventDefault();
        setState((s) => ({ ...s, picked: new Set([...s.picked, ...latest.current]) }));
      }
    };
    document.addEventListener("keydown", key);
    return () => document.removeEventListener("keydown", key);
  }, [on]);

  // Held steady so a tile that memoizes on them is drawn again only when its own state changes.
  const pick = useCallback(
    (id: string, shift: boolean) =>
      setState((s) => clickPick(latest.current, s.picked, s.anchor, id, shift)),
    [],
  );
  const enter = useCallback((id?: string) => {
    setOn(true);
    if (id !== undefined) setState({ picked: new Set([id]), anchor: id });
  }, []);
  return {
    on,
    picked: state.picked,
    /** The picked ids in the order listed. */
    ids: order.filter((id) => state.picked.has(id)),
    pick,
    enter,
    leave,
    /** What a list holds while selecting. */
    listProps: on ? { role: "listbox", "aria-multiselectable": true } : {},
    /** What an item holds while selecting. */
    itemProps: (id: string) => (on ? pickProps(id, state.picked.has(id), pick) : {}),
  };
}

export type Selection = ReturnType<typeof useSelection>;

/** The Select button, in the top bar beside search. */
export function SelectButton({ sel }: { sel: Selection }) {
  return (
    <InBar>
      <button
        type="button"
        className="pb inbar"
        aria-label="Select"
        title="Select"
        hidden={sel.on}
        onClick={() => sel.enter()}
      >
        <Icon name="circle-check" size={22} />
      </button>
    </InBar>
  );
}

/** A tile with its checkbox beside its link, which a link may not hold. */
export function Pickable({
  on,
  selected,
  pick,
  enter,
  id,
  label,
  children,
}: Pick<Selection, "on" | "pick" | "enter"> & {
  selected: boolean;
  id: string;
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="seltile" {...(on ? pickProps(id, selected, pick) : {})}>
      {children}
      <button
        type="button"
        className="selbox"
        aria-label={`Select ${label}`}
        onClick={() => enter(id)}
      >
        <span aria-hidden="true" />
      </button>
    </div>
  );
}
