import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, renderHook, screen } from "@testing-library/react";
import { useEscapeKey } from "./use-escape-key";

function pressOnWindow(key: string) {
  fireEvent.keyDown(window, { key });
}

describe("useEscapeKey", () => {
  it("calls the callback on Escape with the event", () => {
    const onEscape = vi.fn();
    renderHook(() => useEscapeKey(onEscape));

    pressOnWindow("Escape");

    expect(onEscape).toHaveBeenCalledTimes(1);
    expect(onEscape.mock.calls[0][0]).toBeInstanceOf(KeyboardEvent);
    expect(onEscape.mock.calls[0][0].key).toBe("Escape");
  });

  it("does not prevent the default", () => {
    renderHook(() => useEscapeKey(() => {}));

    const notPrevented = fireEvent.keyDown(document.body, { key: "Escape" });

    expect(notPrevented).toBe(true);
  });

  it("ignores other keys", () => {
    const onEscape = vi.fn();
    renderHook(() => useEscapeKey(onEscape));

    pressOnWindow("Enter");
    pressOnWindow("Esc");
    pressOnWindow("a");

    expect(onEscape).not.toHaveBeenCalled();
  });

  it("does nothing while disabled and listens again once enabled", () => {
    const onEscape = vi.fn();
    const { rerender } = renderHook(({ enabled }) => useEscapeKey(onEscape, enabled), {
      initialProps: { enabled: false },
    });

    pressOnWindow("Escape");
    expect(onEscape).not.toHaveBeenCalled();

    rerender({ enabled: true });
    pressOnWindow("Escape");
    expect(onEscape).toHaveBeenCalledTimes(1);

    rerender({ enabled: false });
    pressOnWindow("Escape");
    expect(onEscape).toHaveBeenCalledTimes(1);
  });

  it("calls the latest callback without registering the listener again", () => {
    const addListener = vi.spyOn(window, "addEventListener");
    const first = vi.fn();
    const second = vi.fn();
    const { rerender } = renderHook(({ onEscape }) => useEscapeKey(onEscape), {
      initialProps: { onEscape: first },
    });
    const keydownAdds = () =>
      addListener.mock.calls.filter(([type]) => type === "keydown").length;
    expect(keydownAdds()).toBe(1);

    rerender({ onEscape: second });
    pressOnWindow("Escape");

    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
    expect(keydownAdds()).toBe(1);
  });

  it("removes the listener on unmount", () => {
    const onEscape = vi.fn();
    const { unmount } = renderHook(() => useEscapeKey(onEscape));

    unmount();
    pressOnWindow("Escape");

    expect(onEscape).not.toHaveBeenCalled();
  });

  it("is not reached by an Escape whose propagation stops below window", () => {
    const onEscape = vi.fn();
    function Dialog() {
      useEscapeKey(onEscape);
      return (
        <div>
          <button type="button" onKeyDown={(event) => event.stopPropagation()}>
            Stops
          </button>
          <button type="button">Passes</button>
        </div>
      );
    }
    render(<Dialog />);

    fireEvent.keyDown(screen.getByRole("button", { name: "Stops" }), { key: "Escape" });
    expect(onEscape).not.toHaveBeenCalled();

    fireEvent.keyDown(screen.getByRole("button", { name: "Passes" }), { key: "Escape" });
    expect(onEscape).toHaveBeenCalledTimes(1);
  });
});
