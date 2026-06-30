import * as React from "react";

const MOBILE_BREAKPOINT = 768;

// Subscribe to viewport-width changes via matchMedia. Returned cleanup removes
// the listener.
function subscribe(callback: () => void) {
  const mql = window.matchMedia(`(max-width: ${MOBILE_BREAKPOINT - 1}px)`);
  mql.addEventListener("change", callback);
  return () => mql.removeEventListener("change", callback);
}

// useIsMobile reports whether the viewport is below the mobile breakpoint.
// Implemented with useSyncExternalStore — the idiomatic React way to read an
// external, mutable source. It avoids setState-inside-effect, and the server
// snapshot (false) prevents hydration mismatches.
export function useIsMobile() {
  return React.useSyncExternalStore(
    subscribe,
    () => window.innerWidth < MOBILE_BREAKPOINT,
    () => false,
  );
}
