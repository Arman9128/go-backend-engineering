import { useRef } from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { useOutsideClick } from "./use-outside-click";

type Props = {
  onOutside: (event: PointerEvent) => void;
  enabled?: boolean;
};

function Popup({ onOutside, enabled }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  useOutsideClick(ref, onOutside, enabled);
  return (
    <div>
      <div ref={ref} data-testid="popup">
        <button type="button">Inside</button>
      </div>
      <p>Outside</p>
    </div>
  );
}

describe("useOutsideClick", () => {
  it("calls the callback on a pointer down outside", () => {
    const onOutside = vi.fn();
    render(<Popup onOutside={onOutside} />);

    fireEvent.pointerDown(screen.getByText("Outside"));
    fireEvent.pointerDown(document.body);

    expect(onOutside).toHaveBeenCalledTimes(2);
    expect(onOutside.mock.calls[0][0].type).toBe("pointerdown");
  });

  it("ignores a pointer down on the element or inside it", () => {
    const onOutside = vi.fn();
    render(<Popup onOutside={onOutside} />);

    fireEvent.pointerDown(screen.getByTestId("popup"));
    fireEvent.pointerDown(screen.getByRole("button", { name: "Inside" }));

    expect(onOutside).not.toHaveBeenCalled();
  });

  it("does nothing while disabled and listens again once enabled", () => {
    const onOutside = vi.fn();
    const { rerender } = render(<Popup onOutside={onOutside} enabled={false} />);

    fireEvent.pointerDown(screen.getByText("Outside"));
    expect(onOutside).not.toHaveBeenCalled();

    rerender(<Popup onOutside={onOutside} enabled />);
    fireEvent.pointerDown(screen.getByText("Outside"));
    expect(onOutside).toHaveBeenCalledTimes(1);
  });

  it("calls the latest callback", () => {
    const first = vi.fn();
    const second = vi.fn();
    const { rerender } = render(<Popup onOutside={first} />);

    rerender(<Popup onOutside={second} />);
    fireEvent.pointerDown(screen.getByText("Outside"));

    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
  });

  it("removes the listener on unmount", () => {
    const onOutside = vi.fn();
    const { unmount } = render(<Popup onOutside={onOutside} />);

    unmount();
    fireEvent.pointerDown(document.body);

    expect(onOutside).not.toHaveBeenCalled();
  });
});
