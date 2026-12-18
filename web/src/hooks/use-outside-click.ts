import { useEffect, useEffectEvent, type RefObject } from "react";

/**
 * useOutsideClick calls onOutside when a pointer goes down outside the
 * element in ref, while enabled. A pointer down while the ref is not
 * attached counts as outside. The latest onOutside is called; changing it
 * does not register the listener again.
 */
export function useOutsideClick(
  ref: RefObject<HTMLElement | null>,
  onOutside: (event: PointerEvent) => void,
  enabled = true,
) {
  const handleOutside = useEffectEvent(onOutside);

  useEffect(() => {
    if (!enabled) return;
    function onPointerDown(event: PointerEvent) {
      if (!ref.current?.contains(event.target as Node)) handleOutside(event);
    }
    document.addEventListener("pointerdown", onPointerDown);
    return () => document.removeEventListener("pointerdown", onPointerDown);
  }, [enabled, ref]);
}
