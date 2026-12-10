"use client";

import { useSyncExternalStore } from "react";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faCalendarDay } from "@fortawesome/free-solid-svg-icons";

// localDay formats a date as the "YYYY-MM-DD" day in the browser's time zone.
function localDay(date: Date): string {
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

function subscribeToDay(onChange: () => void): () => void {
  // Re-check every minute so "today" rolls over at midnight.
  const timer = window.setInterval(onChange, 60_000);
  return () => window.clearInterval(timer);
}

/**
 * useToday returns today's date in the browser's time zone, or null while
 * rendering on the server, whose time zone may differ.
 */
export function useToday(): string | null {
  return useSyncExternalStore(
    subscribeToDay,
    () => localDay(new Date()),
    () => null,
  );
}

export type DueState = "overdue" | "today" | "upcoming";

export function dueState(dueDate: string, today: string | null): DueState {
  if (today === null || dueDate > today) return "upcoming";
  return dueDate === today ? "today" : "overdue";
}

export function formatDueDate(dueDate: string, withYear = false): string {
  const [year, month, day] = dueDate.split("-").map(Number);
  return new Date(year, month - 1, day).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    ...(withYear ? { year: "numeric" } : {}),
  });
}

/**
 * DueDateBadge shows a task's due date, in red when it has passed and in
 * amber on the day itself, unless the task is done.
 */
export function DueDateBadge({
  dueDate,
  done,
  withYear = false,
}: {
  dueDate: string;
  // A done task is never overdue.
  done: boolean;
  withYear?: boolean;
}) {
  const today = useToday();
  const state = done ? "upcoming" : dueState(dueDate, today);
  const label = formatDueDate(dueDate, withYear);
  const description =
    state === "overdue" ? `Overdue: due ${label}` : state === "today" ? "Due today" : `Due ${label}`;

  return (
    <span className={`due-badge due-${state}`} title={description} aria-label={description}>
      <FontAwesomeIcon icon={faCalendarDay} />
      {label}
    </span>
  );
}
