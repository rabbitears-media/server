// Every page loads inside one of these: "Loading" while its first data is read, and its error
// in place of it when that fails. A failure because the device was signed out signs out, and
// one because another tab locked the device opens Who's watching. Back and Forward put the
// window where it was on that page once its data is drawn; any other arrival starts at the top.
import { Component, Suspense, useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import { useLocation, useNavigationType } from "react-router";
import { ApiError } from "@rabbit-ears/core";
import { messageOf, report } from "@rabbit-ears/web-ui";
import { useToWho } from "../hooks/use-to-who";
import { useSession } from "../session";

class Boundary extends Component<
  { children: ReactNode; fallback: (error: unknown) => ReactNode },
  { failed: boolean; error?: unknown }
> {
  state = { failed: false, error: undefined as unknown };
  static getDerivedStateFromError(error: unknown) {
    return { failed: true, error };
  }
  render() {
    return this.state.failed ? this.props.fallback(this.state.error) : this.props.children;
  }
}

function PageError({ error }: { error: unknown }) {
  const { signOut } = useSession();
  const toWho = useToWho();
  const key = useLocation().pathname.split("/")[1] || "home";
  const signedOut = error instanceof ApiError && error.status === 401;
  const locked = error instanceof ApiError && error.code === "device_locked" && key !== "who";
  useEffect(() => {
    if (signedOut) signOut();
    else if (locked) toWho();
    else report(key, error);
  }, [error]); // eslint-disable-line react-hooks/exhaustive-deps
  if (signedOut || locked) return null;
  return (
    <p className="err" role="alert">
      {messageOf(error)}
    </p>
  );
}

/** How far down the window was on each history entry when it was left, by the entry's key. */
const scrolled = new Map<string, number>();
/** How long a restore follows a page that grows after it draws, as a windowed grid does. */
const FOLLOW_MS = 1000;

/**
 * Drawn after a page, so it mounts once the page's data has: on Back or Forward it scrolls to
 * where the entry was left, else to the top. An entry the client never left (a reload) keeps the
 * browser's own restoring. Leaving records the position, before the next page replaces this one.
 */
function ScrollMemory() {
  const { key } = useLocation();
  const pop = useNavigationType() === "POP";
  // A page that suspends again is hidden and shown, which runs this again for the same entry.
  const arrived = useRef<string>(undefined);
  useLayoutEffect(() => {
    let frame = 0;
    const stop = () => cancelAnimationFrame(frame);
    const y = pop ? scrolled.get(key) : 0;
    if (arrived.current !== key && y !== undefined) {
      const until = performance.now() + FOLLOW_MS;
      const go = () => {
        window.scrollTo(0, y);
        if (Math.abs(window.scrollY - y) > 1 && performance.now() < until)
          frame = requestAnimationFrame(go);
      };
      go();
    }
    arrived.current = key;
    // The user taking the scroll ends a restore that is still following the page.
    const inputs = ["wheel", "touchstart", "keydown"] as const;
    inputs.forEach((e) => window.addEventListener(e, stop, { passive: true }));
    return () => {
      stop();
      inputs.forEach((e) => window.removeEventListener(e, stop));
      scrolled.set(key, window.scrollY);
    };
  }, [key, pop]);
  return null;
}

export function PageBoundary({ children }: { children: ReactNode }) {
  const { pathname, search } = useLocation();
  return (
    <Boundary key={pathname + search} fallback={(e) => <PageError error={e} />}>
      <Suspense fallback={<p className="sub">Loading</p>}>
        {/* Ahead of the page, so leaving records the position before React removes the page. */}
        <ScrollMemory />
        {children}
      </Suspense>
    </Boundary>
  );
}
