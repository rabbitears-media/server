// Form building blocks: a labeled field, an input with the field look, and the line a form
// shows its error on.
import {
  cloneElement,
  useCallback,
  useId,
  useRef,
  useState,
  type InputHTMLAttributes,
  type ReactElement,
} from "react";

/** A label, its control (given an id here), and an optional hint beneath. */
export function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: ReactElement<{ id?: string }>;
}) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {cloneElement(children, { id })}
      {hint ? <span className="sub hint">{hint}</span> : null}
    </div>
  );
}

/** An input; a checkbox keeps its own size, every other type takes the field's look. */
export function Input({ className, ...props }: InputHTMLAttributes<HTMLInputElement>) {
  const look = props.type === "checkbox" ? undefined : "in";
  return <input className={[look, className].filter(Boolean).join(" ") || undefined} {...props} />;
}

/** A form's error, announced as it appears; hidden while there is none. */
export function ErrorLine({ message }: { message?: string }) {
  return (
    <p className="err" role="alert" hidden={!message}>
      {message}
    </p>
  );
}

/** The message of whatever a failed action threw. */
export const messageOf = (x: unknown) => (x instanceof Error ? x.message : String(x));

/**
 * Runs one action at a time: a call made while one is out is dropped, so a double click or a
 * second Enter sends nothing; busy is for the submit button's disabled.
 */
export function useBusy() {
  const [busy, setBusy] = useState(false);
  // A ref, as a second submit in the same tick has not seen busy change.
  const out = useRef(false);
  const run = useCallback(async (act: () => Promise<unknown>) => {
    if (out.current) return;
    out.current = true;
    setBusy(true);
    try {
      await act();
    } finally {
      out.current = false;
      setBusy(false);
    }
  }, []);
  return { busy, run };
}
