"use client";

import { useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faXmark } from "@fortawesome/free-solid-svg-icons";
import {
  announceLabelsChanged,
  MAX_BOARD_LABELS,
  nextLabelColor,
  type BoardLabel,
} from "@/components/tasks/labels";
import { readError } from "@/lib/api-error";

type BoardLabelsProps = {
  boardId: number;
  // The board's labels, or null while they load.
  labels: BoardLabel[] | null;
  onClose: () => void;
};

/**
 * BoardLabels lets owners and editors manage a board's labels: add,
 * rename, recolor and delete them. Deleting a label removes it from tasks.
 */
export default function BoardLabels({ boardId, labels, onClose }: BoardLabelsProps) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [newName, setNewName] = useState("");
  const [newColor, setNewColor] = useState<string | null>(null);
  // Names and colors being edited, by label ID; saved on blur (or Enter for
  // a name), so picking a color sends one request.
  const [nameDrafts, setNameDrafts] = useState<Record<number, string>>({});
  const [colorDrafts, setColorDrafts] = useState<Record<number, string>>({});

  const list = labels ?? [];
  const color = newColor ?? nextLabelColor(list);

  async function run(path: string, init: RequestInit, fallback: string): Promise<boolean> {
    setBusy(true);
    setError(null);
    try {
      const response = await fetch(`/api/boards/${boardId}/labels${path}`, {
        ...init,
        headers: init.body ? { "Content-Type": "application/json" } : undefined,
      });
      if (response.status === 401) {
        router.replace("/login");
        return false;
      }
      if (!response.ok) {
        throw new Error(await readError(response, fallback));
      }
      // Reloads label lists and, through the board's resync, its cards.
      announceLabelsChanged(boardId);
      return true;
    } catch (requestError) {
      setError(requestError instanceof Error ? requestError.message : "Request failed");
      return false;
    } finally {
      setBusy(false);
    }
  }

  function dropDraft(
    setDrafts: (update: (current: Record<number, string>) => Record<number, string>) => void,
    id: number,
  ) {
    setDrafts((current) => {
      const next = { ...current };
      delete next[id];
      return next;
    });
  }

  function update(label: BoardLabel, patch: { name?: string; color?: string }) {
    void run(`/${label.id}`, { method: "PATCH", body: JSON.stringify(patch) }, "Unable to update label");
  }

  function commitName(label: BoardLabel) {
    const draft = nameDrafts[label.id];
    dropDraft(setNameDrafts, label.id);
    if (draft === undefined) return;
    const name = draft.trim();
    if (name === "" || name === label.name) return;
    update(label, { name });
  }

  function commitColor(label: BoardLabel) {
    const draft = colorDrafts[label.id];
    dropDraft(setColorDrafts, label.id);
    if (draft === undefined || draft === label.color) return;
    update(label, { color: draft });
  }

  function remove(label: BoardLabel) {
    const note =
      label.task_count > 0
        ? ` It will be removed from ${label.task_count} ${label.task_count === 1 ? "task" : "tasks"}.`
        : "";
    if (!window.confirm(`Delete the label "${label.name}"?${note}`)) return;
    void run(`/${label.id}`, { method: "DELETE" }, "Unable to delete label");
  }

  async function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = newName.trim();
    if (!name) return;
    const created = await run(
      "",
      { method: "POST", body: JSON.stringify({ name, color }) },
      "Unable to create label",
    );
    if (created) {
      setNewName("");
      setNewColor(null);
    }
  }

  return (
    <aside className="board-members board-workflow board-labels" aria-label="Board labels">
      <header className="board-members-header">
        <h2>Labels</h2>
        <button
          type="button"
          className="board-panel-close"
          aria-label="Close"
          title="Close"
          onClick={onClose}
        >
          <FontAwesomeIcon icon={faXmark} />
        </button>
      </header>

      <p className="board-workflow-hint">
        Tasks on this board pick their labels from this list.
      </p>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {labels === null ? (
        <p className="muted-text">Loading labels…</p>
      ) : list.length === 0 ? (
        <p className="muted-text">No labels yet.</p>
      ) : (
        <ul className="board-members-list board-workflow-list">
          {list.map((label) => (
            <li key={label.id}>
              <input
                type="color"
                className="board-workflow-color"
                value={colorDrafts[label.id] ?? label.color}
                onChange={(event) =>
                  setColorDrafts((current) => ({ ...current, [label.id]: event.target.value }))
                }
                onBlur={() => commitColor(label)}
                disabled={busy}
                aria-label={`Color of ${label.name}`}
              />
              <input
                className="board-workflow-name"
                value={nameDrafts[label.id] ?? label.name}
                maxLength={50}
                onChange={(event) =>
                  setNameDrafts((current) => ({ ...current, [label.id]: event.target.value }))
                }
                onBlur={() => commitName(label)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") event.currentTarget.blur();
                  if (event.key === "Escape") dropDraft(setNameDrafts, label.id);
                }}
                disabled={busy}
                aria-label={`Name of ${label.name}`}
              />
              <span className="board-workflow-count">
                {label.task_count} {label.task_count === 1 ? "task" : "tasks"}
              </span>
              <button
                type="button"
                className="board-members-remove"
                onClick={() => remove(label)}
                disabled={busy}
              >
                Delete
              </button>
            </li>
          ))}
        </ul>
      )}

      {list.length < MAX_BOARD_LABELS && (
        <form className="board-members-form board-workflow-form" onSubmit={add}>
          <input
            type="color"
            className="board-workflow-color"
            value={color}
            onChange={(event) => setNewColor(event.target.value)}
            disabled={busy}
            aria-label="New label color"
          />
          <input
            required
            maxLength={50}
            placeholder="New label name"
            value={newName}
            onChange={(event) => setNewName(event.target.value)}
            disabled={busy}
            aria-label="New label name"
          />
          <button type="submit" disabled={busy || newName.trim() === ""}>
            Add label
          </button>
        </form>
      )}
    </aside>
  );
}
