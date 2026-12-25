import { useEffect, useState } from "react";
import { useBlocker } from "react-router-dom";

import { isAdmin } from "@/utils/auth";

/** Set while the open page has unsaved edits: shows its question. */
let ask: ((leave: () => void) => void) | null = null;

/**
 * Runs what ends the page without a change of route (signing out, loading a
 * new version): at once, or after the question when edits are unsaved.
 */
export function confirmLeave(leave: () => void): void {
  if (ask) ask(leave);
  else leave();
}

/**
 * Holds the user on a page with unsaved edits. The page shows its dialog
 * while `asking`. Once nothing is unsaved any more (saved or given up) the
 * user goes where they were heading; `stay` drops that. When the tab is
 * closed or reloaded the browser asks itself.
 */
export function useLeaveGuard(unsaved: boolean) {
  const [pending, setPending] = useState<(() => void) | null>(null);
  // Without a session nothing can be saved, so nobody is held then.
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      unsaved &&
      currentLocation.pathname !== nextLocation.pathname &&
      isAdmin(),
  );
  const asking = pending !== null || blocker.state === "blocked";

  useEffect(() => {
    if (!unsaved) return;
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      if (!isAdmin()) return;
      event.preventDefault();
      event.returnValue = ""; // Chromium before 119
    };

    ask = (leave) => setPending(() => leave);
    window.addEventListener("beforeunload", onBeforeUnload);

    return () => {
      ask = null;
      window.removeEventListener("beforeunload", onBeforeUnload);
    };
  }, [unsaved]);

  useEffect(() => {
    if (unsaved || !asking) return;
    setPending(null);
    if (pending) pending();
    else blocker.proceed?.();
  }, [unsaved, asking]);

  const stay = () => {
    setPending(null);
    blocker.reset?.();
  };

  return { asking, stay };
}
