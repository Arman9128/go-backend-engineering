"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faCheck, faPlus, faXmark } from "@fortawesome/free-solid-svg-icons";

// TaskLabel is a label as tasks and events carry it.
export type TaskLabel = {
  id: number;
  name: string;
  color: string;
};

// BoardLabel is a label of a board's label list.
export type BoardLabel = TaskLabel & {
  board_id: number;
  task_count: number;
};

// The API allows at most this many labels on a task and on a board.
export const MAX_TASK_LABELS = 10;
export const MAX_BOARD_LABELS = 50;

// LABEL_COLORS are offered for new labels, in turn.
export const LABEL_COLORS = [
  "#5b67e8",
  "#2f9e6b",
  "#d97706",
  "#d14343",
  "#8b5cf6",
  "#0891b2",
  "#db2777",
  "#64748b",
];

export function nextLabelColor(labels: TaskLabel[]): string {
  return LABEL_COLORS[labels.length % LABEL_COLORS.length];
}

export function isLabelList(value: unknown): value is TaskLabel[] {
  return (
    Array.isArray(value) &&
    value.every((item) => {
      if (typeof item !== "object" || item === null) return false;
      const label = item as Record<string, unknown>;
      return (
        Number.isSafeInteger(label.id) &&
        (label.id as number) > 0 &&
        typeof label.name === "string" &&
        typeof label.color === "string" &&
        /^#[0-9a-f]{6}$/i.test(label.color)
      );
    })
  );
}

// BOARD_LABELS_CHANGED is the window event dispatched when a board's labels
// change, here or, through a live update, in another browser.
export const BOARD_LABELS_CHANGED = "board-labels:changed";

export function announceLabelsChanged(boardId: number) {
  window.dispatchEvent(
    new CustomEvent<{ boardId: number }>(BOARD_LABELS_CHANGED, { detail: { boardId } }),
  );
}

export function LabelChip({ label }: { label: TaskLabel }) {
  return (
    <span
      className="label-chip"
      style={{ "--label-color": label.color } as React.CSSProperties}
      title={label.name}
    >
      {label.name}
    </span>
  );
}

async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}

/**
 * useBoardLabels loads a board's labels and reloads them whenever they
 * change. It returns null while loading.
 */
export function useBoardLabels(boardId: number, enabled = true) {
  const router = useRouter();
  const [labels, setLabels] = useState<BoardLabel[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const requestRef = useRef(0);

  const reload = useCallback(async () => {
    const request = ++requestRef.current;
    try {
      const response = await fetch(`/api/boards/${boardId}/labels`, { cache: "no-store" });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        throw new Error(await readError(response, "Unable to load labels"));
      }
      const data = (await response.json()) as { items: BoardLabel[] };
      if (request !== requestRef.current) return;
      setLabels(data.items);
      setError(null);
    } catch (loadError) {
      if (request !== requestRef.current) return;
      setError(loadError instanceof Error ? loadError.message : "Unable to load labels");
    }
  }, [boardId, router]);

  useEffect(() => {
    if (!enabled) return;
    // Loading is the effect's purpose; state changes only after the fetch.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void reload();

    function onChanged(event: Event) {
      const { detail } = event as CustomEvent<{ boardId: number }>;
      if (detail?.boardId === boardId) void reload();
    }
    window.addEventListener(BOARD_LABELS_CHANGED, onChanged);
    return () => window.removeEventListener(BOARD_LABELS_CHANGED, onChanged);
  }, [boardId, enabled, reload]);

  return { labels, error, reload };
}

type LabelPickerProps = {
  boardId: number;
  // The board's labels, or null while they load.
  labels: TaskLabel[] | null;
  // Labels to show while the board's labels load, such as the task's own.
  fallback?: TaskLabel[];
  value: number[];
  onChange: (ids: number[]) => void;
  // Lets the user create a missing label from the search text.
  canCreate: boolean;
  disabled?: boolean;
};

/**
 * LabelPicker chooses a task's labels from its board's labels, and can
 * create a label that does not exist yet.
 */
export function LabelPicker({
  boardId,
  labels,
  fallback = [],
  value,
  onChange,
  canCreate,
  disabled = false,
}: LabelPickerProps) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // Labels created here, shown until the board's list reloads with them.
  const [created, setCreated] = useState<TaskLabel[]>([]);
  const rootRef = useRef<HTMLDivElement>(null);

  const known = [...(labels ?? [])];
  for (const label of [...created, ...(labels === null ? fallback : [])]) {
    if (!known.some((item) => item.id === label.id)) known.push(label);
  }
  const selected = value
    .map((id) => known.find((label) => label.id === id))
    .filter((label): label is TaskLabel => label !== undefined);
  const query = search.trim().toLowerCase();
  const matches = known.filter((label) => label.name.toLowerCase().includes(query));
  const exact = known.some((label) => label.name.toLowerCase() === query);
  const full = value.length >= MAX_TASK_LABELS;

  // A click outside closes the list.
  useEffect(() => {
    if (!open) return;
    function onPointerDown(event: PointerEvent) {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    }
    document.addEventListener("pointerdown", onPointerDown);
    return () => document.removeEventListener("pointerdown", onPointerDown);
  }, [open]);

  function toggle(id: number) {
    if (value.includes(id)) {
      onChange(value.filter((item) => item !== id));
    } else if (!full) {
      onChange([...value, id]);
    }
  }

  async function create() {
    const name = search.trim();
    if (!name || creating) return;
    setCreating(true);
    setError(null);
    try {
      const response = await fetch(`/api/boards/${boardId}/labels`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, color: nextLabelColor(known) }),
      });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        throw new Error(await readError(response, "Unable to create label"));
      }
      const label = (await response.json()) as BoardLabel;
      setCreated((current) => [...current, label]);
      if (!full) onChange([...value, label.id]);
      setSearch("");
      announceLabelsChanged(boardId);
    } catch (createError) {
      setError(createError instanceof Error ? createError.message : "Request failed");
    } finally {
      setCreating(false);
    }
  }

  return (
    <div className="label-picker" ref={rootRef}>
      <div className="label-picker-selected">
        {selected.map((label) => (
          <span
            key={label.id}
            className="label-chip"
            style={{ "--label-color": label.color } as React.CSSProperties}
          >
            {label.name}
            {!disabled && (
              <button
                type="button"
                onClick={() => toggle(label.id)}
                aria-label={`Remove label ${label.name}`}
              >
                <FontAwesomeIcon icon={faXmark} />
              </button>
            )}
          </span>
        ))}
        {!disabled && (
          <button
            type="button"
            className="label-picker-toggle"
            onClick={() => setOpen((current) => !current)}
            aria-expanded={open}
          >
            <FontAwesomeIcon icon={faPlus} /> {selected.length === 0 ? "Add labels" : "Edit"}
          </button>
        )}
        {disabled && selected.length === 0 && <span className="muted-text">None</span>}
      </div>

      {open && (
        <div className="label-picker-menu" role="dialog" aria-label="Choose labels">
          <input
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                if (canCreate && query && !exact) void create();
              }
              if (event.key === "Escape") {
                event.stopPropagation();
                setOpen(false);
              }
            }}
            placeholder={canCreate ? "Search or create a label" : "Search labels"}
            maxLength={50}
            autoFocus
            aria-label="Search labels"
          />
          {labels === null ? (
            <p className="muted-text">Loading labels…</p>
          ) : (
            <ul>
              {matches.map((label) => {
                const checked = value.includes(label.id);
                return (
                  <li key={label.id}>
                    <button
                      type="button"
                      onClick={() => toggle(label.id)}
                      disabled={!checked && full}
                      aria-pressed={checked}
                    >
                      <span className="label-picker-check">
                        {checked && <FontAwesomeIcon icon={faCheck} />}
                      </span>
                      <LabelChip label={label} />
                    </button>
                  </li>
                );
              })}
              {matches.length === 0 && !canCreate && (
                <li className="muted-text">No labels match.</li>
              )}
            </ul>
          )}
          {canCreate && query && !exact && (
            <button
              type="button"
              className="label-picker-create"
              onClick={() => void create()}
              disabled={creating}
            >
              <FontAwesomeIcon icon={faPlus} />
              {creating ? "Creating…" : `Create “${search.trim()}”`}
            </button>
          )}
          {full && (
            <small className="task-modal-hint">
              A task may carry at most {MAX_TASK_LABELS} labels.
            </small>
          )}
          {error && <small className="task-modal-hint label-picker-error">{error}</small>}
        </div>
      )}
    </div>
  );
}
