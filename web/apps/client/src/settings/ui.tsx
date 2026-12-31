// The pieces the Settings panes share: a labeled row, a switch, the color swatches, a pane's
// heading, and a confirm-style dialog around a form.
import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { PALETTE } from "@rabbit-ears/core/data";
import { Dialog, ErrorLine, messageOf, useBusy } from "@rabbit-ears/web-ui";
import { FormEnd } from "../components/dialogs";
import { usePrefs } from "./context";

export function Row({
  title,
  text,
  hidden,
  children,
}: {
  title: string;
  text?: ReactNode;
  hidden?: boolean;
  children?: ReactNode;
}) {
  return (
    <div className="row" hidden={hidden}>
      <span>
        <b>{title}</b>
        {text ? (
          <>
            <br />
            <span className="sub">{text}</span>
          </>
        ) : null}
      </span>
      {children}
    </div>
  );
}

/**
 * A switch that keeps the position it was put in, until a failed save (onChange gave false)
 * puts it back to checked; what it saves is the caller's.
 */
export function Switch({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (on: boolean) => void | Promise<boolean>;
}) {
  const [on, setOn] = useState(checked);
  return (
    <input
      type="checkbox"
      role="switch"
      aria-label={label}
      checked={on}
      onChange={(e) => {
        setOn(e.target.checked);
        void Promise.resolve(onChange(e.target.checked)).then(
          (saved) => saved === false && setOn(checked),
        );
      }}
    />
  );
}

/** The server's eight profile colors, one picked at a time. */
export function Swatches({
  value,
  onPick,
  label = "Color",
}: {
  value?: string;
  onPick: (hex: string) => void;
  label?: string;
}) {
  const name = useId();
  return (
    <div className="swatches" role="radiogroup" aria-label={label}>
      {PALETTE.map(([hex, label]) => (
        <input
          key={hex}
          type="radio"
          name={name}
          value={hex}
          aria-label={label}
          title={label}
          checked={hex === value?.toUpperCase()}
          style={{ background: hex }}
          onChange={() => onPick(hex)}
        />
      ))}
    </div>
  );
}

/**
 * A pane's heading. Choosing a section replaced the link that had focus, so the heading takes
 * it, unless something else in the pane has it already.
 */
export function Heading({ children }: { children: ReactNode }) {
  const { picked } = usePrefs();
  const el = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (!picked) return;
    const t = setTimeout(() => {
      const at = document.activeElement;
      if (!at || at === document.body || at.closest("nav[aria-label='Settings sections']"))
        el.current?.focus();
    });
    return () => clearTimeout(t);
  }, [picked]);
  return (
    <h2 ref={el} tabIndex={-1}>
      {children}
    </h2>
  );
}

/** A dialog around a form: submit runs act and closes; a failure stays in the dialog. */
export function AskDialog({
  title,
  text,
  go,
  onClose,
  act,
  disabled,
  children,
}: {
  title: string;
  text?: ReactNode;
  go: string;
  onClose: () => void;
  act: () => Promise<unknown>;
  disabled?: boolean;
  children?: ReactNode;
}) {
  const [err, setErr] = useState<string>();
  const { busy, run } = useBusy();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    return run(async () => {
      try {
        await act();
        onClose();
      } catch (x) {
        setErr(messageOf(x));
      }
    });
  };
  return (
    <Dialog title={title} onClose={onClose}>
      <form onSubmit={(e) => void submit(e)}>
        {text ? <p className="sub">{text}</p> : null}
        {children}
        <ErrorLine message={err} />
        <FormEnd onClose={onClose} label={go} disabled={disabled || busy} />
      </form>
    </Dialog>
  );
}

/** A day as the viewer's locale writes it, as "Sent Jan 5, 2026". */
export const dayOf = (iso: string) =>
  new Date(iso).toLocaleDateString(undefined, { dateStyle: "medium" });
