import { useEffect, useEffectEvent } from "react";

/**
 * useEscapeKey calls onEscape when Escape is pressed anywhere on the page,
 * while enabled. The listener sits on window in the bubble phase and does
 * not prevent the default, so an element that handles Escape itself and
 * stops its propagation (an open dropdown, for example) keeps it from
 * arriving here. The latest onEscape is called; changing it does not
 * register the listener again.
 */
export function useEscapeKey(onEscape: (event: KeyboardEvent) => void, enabled = true) {
  const handleEscape = useEffectEvent(onEscape);

  useEffect(() => {
    if (!enabled) return;
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") handleEscape(event);
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [enabled]);
}
