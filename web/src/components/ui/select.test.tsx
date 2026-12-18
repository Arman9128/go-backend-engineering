import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Select, type SelectOption } from "./select";

// Banana and Elderberry are disabled, so moving down from Apple skips one
// and Date is the last enabled option.
const options: SelectOption<string>[] = [
  { value: "apple", label: "Apple" },
  { value: "banana", label: "Banana", disabled: true },
  { value: "cherry", label: "Cherry" },
  { value: "date", label: "Date" },
  { value: "elder", label: "Elderberry", disabled: true },
];

type Props = {
  value?: string;
  onChange?: (value: string) => void;
  disabled?: boolean;
  placeholder?: string;
};

function fruitSelect({ value = "apple", onChange = () => {}, disabled, placeholder }: Props) {
  return (
    <Select
      value={value}
      onChange={onChange}
      options={options}
      disabled={disabled}
      placeholder={placeholder}
      aria-label="Fruit"
    />
  );
}

function renderSelect(props: Props = {}) {
  const onChange = props.onChange ?? vi.fn();
  const result = render(fruitSelect({ ...props, onChange }));
  const trigger = screen.getByRole("combobox", { name: "Fruit" });
  return { ...result, trigger, onChange };
}

function expectOpen(trigger: HTMLElement) {
  expect(trigger).toHaveAttribute("aria-expanded", "true");
  expect(screen.getByRole("listbox", { name: "Fruit" })).toBeVisible();
}

function expectClosed(trigger: HTMLElement) {
  expect(trigger).toHaveAttribute("aria-expanded", "false");
  expect(trigger).not.toHaveAttribute("aria-activedescendant");
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  // A hidden element has no accessible name, so the closed list is found by
  // role alone.
  expect(screen.getByRole("listbox", { hidden: true })).not.toBeVisible();
}

function expectActive(trigger: HTMLElement, label: string) {
  const option = screen.getByRole("option", { name: label });
  expect(option.id).not.toBe("");
  expect(trigger).toHaveAttribute("aria-activedescendant", option.id);
}

function press(trigger: HTMLElement, key: string, init: { altKey?: boolean } = {}) {
  return fireEvent.keyDown(trigger, { key, ...init });
}

describe("Select", () => {
  it("shows the selected label, or the placeholder for an unknown value", () => {
    const { trigger, rerender } = renderSelect({ value: "cherry", placeholder: "Pick a fruit" });
    expect(trigger).toHaveTextContent("Cherry");
    expectClosed(trigger);

    rerender(fruitSelect({ value: "kiwi", placeholder: "Pick a fruit" }));
    expect(trigger).toHaveTextContent("Pick a fruit");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    for (const option of screen.getAllByRole("option", { hidden: true })) {
      expect(option).toHaveAttribute("aria-selected", "false");
    }
  });

  it("opens on click with the selected option active and closes on a second click", async () => {
    const user = userEvent.setup();
    const { trigger, onChange } = renderSelect({ value: "cherry" });

    await user.click(trigger);
    expectOpen(trigger);
    expectActive(trigger, "Cherry");
    expect(screen.getByRole("option", { name: "Cherry" })).toHaveAttribute(
      "aria-selected",
      "true",
    );

    await user.click(trigger);
    expectClosed(trigger);
    expect(onChange).not.toHaveBeenCalled();
  });

  it.each(["ArrowDown", "ArrowUp", "Enter", " "])(
    "opens on %j with the selected option active",
    (key) => {
      const { trigger, onChange } = renderSelect({ value: "date" });

      const notPrevented = press(trigger, key);

      expect(notPrevented).toBe(false);
      expectOpen(trigger);
      expectActive(trigger, "Date");
      expect(onChange).not.toHaveBeenCalled();
    },
  );

  it("moves with the arrows past disabled options without wrapping, and to the ends with Home and End", () => {
    const { trigger } = renderSelect({ value: "apple" });
    press(trigger, "ArrowDown");
    expectActive(trigger, "Apple");

    press(trigger, "ArrowDown");
    expectActive(trigger, "Cherry");
    press(trigger, "ArrowDown");
    expectActive(trigger, "Date");
    press(trigger, "ArrowDown");
    expectActive(trigger, "Date");

    press(trigger, "ArrowUp");
    expectActive(trigger, "Cherry");
    press(trigger, "ArrowUp");
    expectActive(trigger, "Apple");
    press(trigger, "ArrowUp");
    expectActive(trigger, "Apple");

    press(trigger, "End");
    expectActive(trigger, "Date");
    press(trigger, "Home");
    expectActive(trigger, "Apple");
    expectOpen(trigger);
  });

  it("selects the active option with Enter and closes", () => {
    const { trigger, onChange } = renderSelect({ value: "apple" });
    press(trigger, "ArrowDown");
    press(trigger, "ArrowDown");
    expectActive(trigger, "Cherry");

    press(trigger, "Enter");

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("cherry");
    expectClosed(trigger);
  });

  it("closes without a change when the current option is chosen", async () => {
    const user = userEvent.setup();
    const { trigger, onChange } = renderSelect({ value: "cherry" });

    press(trigger, "ArrowDown");
    press(trigger, "Enter");
    expectClosed(trigger);

    await user.click(trigger);
    await user.click(screen.getByRole("option", { name: "Cherry" }));
    expectClosed(trigger);

    expect(onChange).not.toHaveBeenCalled();
  });

  describe("Escape", () => {
    const onWindowKeyDown = vi.fn();

    afterEach(() => {
      window.removeEventListener("keydown", onWindowKeyDown);
      onWindowKeyDown.mockReset();
    });

    function renderInParent() {
      const onParentKeyDown = vi.fn();
      const onChange = vi.fn();
      window.addEventListener("keydown", onWindowKeyDown);
      render(
        <div onKeyDown={onParentKeyDown}>
          {fruitSelect({ value: "apple", onChange })}
        </div>,
      );
      const trigger = screen.getByRole("combobox", { name: "Fruit" });
      return { trigger, onChange, onParentKeyDown };
    }

    it("closes an open list without a change and stops the key there", async () => {
      const user = userEvent.setup();
      const { trigger, onChange, onParentKeyDown } = renderInParent();
      await user.click(trigger);
      expectOpen(trigger);

      const notPrevented = press(trigger, "Escape");

      expect(notPrevented).toBe(false);
      expectClosed(trigger);
      expect(onChange).not.toHaveBeenCalled();
      expect(onParentKeyDown).not.toHaveBeenCalled();
      expect(onWindowKeyDown).not.toHaveBeenCalled();
    });

    it("passes through when the list is closed", () => {
      const { trigger, onParentKeyDown } = renderInParent();

      press(trigger, "Escape");

      expect(onParentKeyDown).toHaveBeenCalledTimes(1);
      expect(onWindowKeyDown).toHaveBeenCalledTimes(1);
      expectClosed(trigger);
    });
  });

  it("closes on Tab without a change and without preventing the default", async () => {
    const user = userEvent.setup();
    const { trigger, onChange } = renderSelect({ value: "apple" });
    await user.click(trigger);
    press(trigger, "ArrowDown");

    const notPrevented = press(trigger, "Tab");

    expect(notPrevented).toBe(true);
    expectClosed(trigger);
    expect(onChange).not.toHaveBeenCalled();
  });

  it("selects an enabled option on click and ignores a disabled one", async () => {
    const user = userEvent.setup();
    const { trigger, onChange } = renderSelect({ value: "apple" });

    await user.click(trigger);
    await user.click(screen.getByRole("option", { name: "Banana" }));
    expect(onChange).not.toHaveBeenCalled();
    expectOpen(trigger);
    expect(screen.getByRole("option", { name: "Banana" })).toHaveAttribute(
      "aria-disabled",
      "true",
    );

    await user.click(screen.getByRole("option", { name: "Cherry" }));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("cherry");
    expectClosed(trigger);
  });

  it("closes on a pointer down outside without a change", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <div>
        {fruitSelect({ value: "apple", onChange })}
        <p>Outside</p>
      </div>,
    );
    const trigger = screen.getByRole("combobox", { name: "Fruit" });

    await user.click(trigger);
    fireEvent.pointerDown(screen.getByRole("option", { name: "Cherry" }));
    expectOpen(trigger);

    fireEvent.pointerDown(screen.getByText("Outside"));

    expectClosed(trigger);
    expect(onChange).not.toHaveBeenCalled();
  });

  describe("disabled", () => {
    it("does not open", async () => {
      const user = userEvent.setup();
      const { trigger } = renderSelect({ disabled: true });

      expect(trigger).toBeDisabled();
      await user.click(trigger);
      press(trigger, "ArrowDown");
      press(trigger, "Enter");

      expectClosed(trigger);
    });

    it("closes when disabled while open and stays closed when enabled again", async () => {
      const user = userEvent.setup();
      const onChange = vi.fn();
      const { trigger, rerender } = renderSelect({ onChange });
      await user.click(trigger);
      expectOpen(trigger);

      rerender(fruitSelect({ onChange, disabled: true }));
      expect(trigger).toBeDisabled();
      expectClosed(trigger);

      rerender(fruitSelect({ onChange, disabled: false }));
      expect(trigger).toBeEnabled();
      expectClosed(trigger);
      expect(onChange).not.toHaveBeenCalled();
    });
  });

  it("opens on the first match of a typed character and selects with Alt+ArrowUp", () => {
    const { trigger, onChange } = renderSelect({ value: "apple" });

    press(trigger, "c");
    expectOpen(trigger);
    expectActive(trigger, "Cherry");
    expect(onChange).not.toHaveBeenCalled();

    press(trigger, "ArrowUp", { altKey: true });

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith("cherry");
    expectClosed(trigger);
  });
});
