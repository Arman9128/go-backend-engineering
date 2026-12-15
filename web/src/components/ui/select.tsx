"use client";

import {
  useEffect,
  useId,
  useRef,
  useState,
  type KeyboardEvent,
  type MouseEvent,
} from "react";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faChevronDown } from "@fortawesome/free-solid-svg-icons";

export type SelectOption<T extends string | number> = {
  value: T;
  label: string;
  disabled?: boolean;
};

type SelectProps<T extends string | number> = {
  // A value that matches no option shows the placeholder.
  value: T | undefined;
  // Called only when the user picks an option other than the current one.
  onChange: (value: T) => void;
  options: SelectOption<T>[];
  disabled?: boolean;
  placeholder?: string;
  // Applied to the trigger button.
  className?: string;
  // Applied to the trigger button.
  id?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
};

// Typed characters within this time form one type-ahead search.
const TYPEAHEAD_TIMEOUT_MS = 500;

/**
 * Select is a single-choice dropdown that replaces the native <select>. It
 * follows the WAI-ARIA select-only combobox pattern: DOM focus stays on the
 * trigger button and the active option is announced through
 * aria-activedescendant. The list opens below the trigger, inside the page
 * flow (no portal).
 */
export function Select<T extends string | number>({
  value,
  onChange,
  options,
  disabled = false,
  placeholder,
  className,
  id,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
}: SelectProps<T>) {
  const baseId = useId();
  const listId = `${baseId}-listbox`;
  const optionId = (index: number) => `${baseId}-option-${index}`;

  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const [wasDisabled, setWasDisabled] = useState(disabled);
  const rootRef = useRef<HTMLDivElement>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const typeahead = useRef({ text: "", time: 0 });

  // Disabling the control closes the list, so it does not reopen when the
  // control is enabled again.
  if (disabled !== wasDisabled) {
    setWasDisabled(disabled);
    if (disabled) setOpen(false);
  }

  const isOpen = open && !disabled;
  const selectedIndex = options.findIndex((option) => option.value === value);
  const selected = selectedIndex >= 0 ? options[selectedIndex] : undefined;
  // The options may change while the list is open; keep the active one in
  // range and never on a disabled option.
  const clamped = Math.min(active, options.length - 1);
  const activeIndex =
    isOpen && clamped >= 0 && !options[clamped].disabled ? clamped : -1;

  // A click outside closes the list without a change.
  useEffect(() => {
    if (!isOpen) return;
    function onPointerDown(event: PointerEvent) {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("pointerdown", onPointerDown);
    return () => document.removeEventListener("pointerdown", onPointerDown);
  }, [isOpen]);

  // Keep the active option visible.
  useEffect(() => {
    if (!isOpen || activeIndex < 0) return;
    listRef.current?.children[activeIndex]?.scrollIntoView({ block: "nearest" });
  }, [isOpen, activeIndex]);

  function firstEnabled() {
    return options.findIndex((option) => !option.disabled);
  }

  function lastEnabled() {
    for (let index = options.length - 1; index >= 0; index--) {
      if (!options[index].disabled) return index;
    }
    return -1;
  }

  // nextEnabled returns the next enabled option in the direction, or the
  // current one at either end (no wrapping).
  function nextEnabled(from: number, step: 1 | -1) {
    if (from < 0) return step === 1 ? firstEnabled() : lastEnabled();
    for (let index = from + step; index >= 0 && index < options.length; index += step) {
      if (!options[index].disabled) return index;
    }
    return from;
  }

  function initialActive() {
    return selectedIndex >= 0 && !options[selectedIndex].disabled
      ? selectedIndex
      : firstEnabled();
  }

  function openAt(index: number) {
    setActive(index);
    setOpen(true);
  }

  function close() {
    setOpen(false);
  }

  function choose(index: number) {
    const option = options[index];
    setOpen(false);
    if (option && !option.disabled && option.value !== value) onChange(option.value);
  }

  function typeaheadActive() {
    return (
      typeahead.current.text !== "" &&
      Date.now() - typeahead.current.time < TYPEAHEAD_TIMEOUT_MS
    );
  }

  // findByTypeahead adds the character to the search and returns the
  // matching option, or -1. Repeating one character cycles through the
  // options that start with it.
  function findByTypeahead(char: string, from: number) {
    const now = Date.now();
    const text =
      now - typeahead.current.time < TYPEAHEAD_TIMEOUT_MS
        ? typeahead.current.text + char
        : char;
    typeahead.current = { text, time: now };

    const search = text.toLowerCase();
    const repeated = [...search].every((item) => item === search[0]);
    const prefix = repeated ? search[0] : search;
    const start = repeated ? from + 1 : Math.max(from, 0);
    for (let offset = 0; offset < options.length; offset++) {
      const index = (((start + offset) % options.length) + options.length) % options.length;
      const option = options[index];
      if (!option.disabled && option.label.toLowerCase().startsWith(prefix)) return index;
    }
    return -1;
  }

  function isPrintable(event: KeyboardEvent) {
    return (
      event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey
    );
  }

  function onKeyDown(event: KeyboardEvent<HTMLButtonElement>) {
    if (disabled) return;
    const { key, altKey } = event;

    if (!isOpen) {
      switch (key) {
        case "ArrowDown":
        case "ArrowUp":
        case "Enter":
        case " ":
          event.preventDefault();
          openAt(initialActive());
          return;
        case "Home":
          event.preventDefault();
          openAt(firstEnabled());
          return;
        case "End":
          event.preventDefault();
          openAt(lastEnabled());
          return;
      }
      if (isPrintable(event)) {
        event.preventDefault();
        const match = findByTypeahead(key, selectedIndex);
        openAt(match >= 0 ? match : initialActive());
      }
      return;
    }

    switch (key) {
      case "ArrowDown":
        event.preventDefault();
        setActive(nextEnabled(activeIndex, 1));
        return;
      case "ArrowUp":
        event.preventDefault();
        if (altKey) {
          choose(activeIndex);
        } else {
          setActive(nextEnabled(activeIndex, -1));
        }
        return;
      case "Home":
        event.preventDefault();
        setActive(firstEnabled());
        return;
      case "End":
        event.preventDefault();
        setActive(lastEnabled());
        return;
      case "Enter":
        event.preventDefault();
        choose(activeIndex);
        return;
      case " ":
        event.preventDefault();
        if (typeaheadActive()) {
          const match = findByTypeahead(key, activeIndex);
          if (match >= 0) setActive(match);
        } else {
          choose(activeIndex);
        }
        return;
      case "Escape":
        // Only the list closes; a dialog around it stays open.
        event.preventDefault();
        event.stopPropagation();
        close();
        return;
      case "Tab":
        // Focus moves on as usual.
        close();
        return;
    }
    if (isPrintable(event)) {
      event.preventDefault();
      const match = findByTypeahead(key, activeIndex);
      if (match >= 0) setActive(match);
    }
  }

  // Some browsers click a button when Space is released, even after the
  // keydown was handled.
  function onKeyUp(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.key === " ") event.preventDefault();
  }

  function onTriggerClick() {
    if (disabled) return;
    if (isOpen) {
      close();
    } else {
      openAt(initialActive());
    }
  }

  // A click inside the list must not reach a wrapping <label>, which would
  // click the trigger again.
  function onListClick(event: MouseEvent) {
    event.preventDefault();
  }

  const triggerClass = className ? `ui-select-trigger ${className}` : "ui-select-trigger";

  return (
    <div className="ui-select" ref={rootRef}>
      <button
        type="button"
        id={id}
        className={triggerClass}
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={isOpen}
        aria-controls={listId}
        aria-activedescendant={activeIndex >= 0 ? optionId(activeIndex) : undefined}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        disabled={disabled}
        onClick={onTriggerClick}
        onKeyDown={onKeyDown}
        onKeyUp={onKeyUp}
      >
        {selected ? (
          <span className="ui-select-value">{selected.label}</span>
        ) : (
          <span className="ui-select-placeholder">{placeholder ?? " "}</span>
        )}
        <span className="ui-select-chevron" aria-hidden="true">
          <FontAwesomeIcon icon={faChevronDown} />
        </span>
      </button>

      <ul
        ref={listRef}
        id={listId}
        className="ui-select-listbox"
        role="listbox"
        tabIndex={-1}
        hidden={!isOpen}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        onMouseDown={(event) => event.preventDefault()}
        onClick={onListClick}
      >
        {options.map((option, index) => (
          <li
            key={`${index}-${option.value}`}
            id={optionId(index)}
            role="option"
            aria-selected={index === selectedIndex}
            aria-disabled={option.disabled ? true : undefined}
            className={
              index === activeIndex ? "ui-select-option is-active" : "ui-select-option"
            }
            onMouseDown={(event) => event.preventDefault()}
            onMouseMove={() => {
              if (!option.disabled && index !== activeIndex) setActive(index);
            }}
            onClick={(event) => {
              event.preventDefault();
              if (!option.disabled) choose(index);
            }}
          >
            {option.label}
          </li>
        ))}
      </ul>
    </div>
  );
}
