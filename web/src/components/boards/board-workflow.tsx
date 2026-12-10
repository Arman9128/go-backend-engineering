"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faArrowLeft, faArrowRight } from "@fortawesome/free-solid-svg-icons";
import type {
  BoardStatus,
  StatusCategory,
} from "@/components/boards/use-board-live-updates";

// The API allows at most this many statuses on one board.
const MAX_STATUSES = 20;

export const categoryLabels: Record<StatusCategory, string> = {
  todo: "To do",
  in_progress: "In progress",
  done: "Done",
};

const categories = Object.keys(categoryLabels) as StatusCategory[];

type BoardWorkflowProps = {
  boardId: number;
  statuses: BoardStatus[];
  // Called after every successful change so the board reloads its columns.
  onChanged: () => void;
  onClose: () => void;
};

type StatusPatch = Partial<
  Pick<BoardStatus, "name" | "color" | "category" | "is_initial">
>;

async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}

/**
 * BoardWorkflow lets the board's owner (or an admin) edit its columns:
 * add, rename, recolor, recategorize, reorder, choose the column new tasks
 * start in, and delete a column after choosing where its tasks go.
 */
export default function BoardWorkflow({
  boardId,
  statuses,
  onChanged,
  onClose,
}: BoardWorkflowProps) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [newName, setNewName] = useState("");
  const [newCategory, setNewCategory] = useState<StatusCategory>("in_progress");
  const [newColor, setNewColor] = useState("#5b67e8");
  // Names and colors being edited, by status ID; saved on blur (or Enter
  // for a name), so picking a color sends one request, not one per step.
  const [nameDrafts, setNameDrafts] = useState<Record<number, string>>({});
  const [colorDrafts, setColorDrafts] = useState<Record<number, string>>({});
  // The status being deleted and the column chosen for its tasks.
  const [deletion, setDeletion] = useState<{ id: number; target: number } | null>(
    null,
  );

  const ordered = [...statuses].sort(
    (a, b) => a.position - b.position || a.id - b.id,
  );

  async function request(
    path: string,
    init: RequestInit,
    fallback: string,
  ): Promise<boolean> {
    const response = await fetch(`/api/boards/${boardId}/statuses${path}`, {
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
    return true;
  }

  async function run(action: () => Promise<boolean>) {
    setBusy(true);
    setError(null);
    try {
      if (await action()) onChanged();
    } catch (actionError) {
      setError(actionError instanceof Error ? actionError.message : "Request failed");
      // The board may have changed elsewhere: show the current columns.
      onChanged();
    } finally {
      setBusy(false);
    }
  }

  function addStatus(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void run(async () => {
      const ok = await request(
        "",
        {
          method: "POST",
          body: JSON.stringify({
            name: newName.trim(),
            category: newCategory,
            color: newColor,
          }),
        },
        "Unable to add column",
      );
      if (ok) setNewName("");
      return ok;
    });
  }

  function updateStatus(status: BoardStatus, patch: StatusPatch) {
    void run(() =>
      request(
        `/${status.id}`,
        { method: "PATCH", body: JSON.stringify(patch) },
        "Unable to update column",
      ),
    );
  }

  function dropDraft(
    setDrafts: React.Dispatch<React.SetStateAction<Record<number, string>>>,
    id: number,
  ) {
    setDrafts((current) => {
      const next = { ...current };
      delete next[id];
      return next;
    });
  }

  function commitName(status: BoardStatus) {
    const draft = nameDrafts[status.id];
    dropDraft(setNameDrafts, status.id);
    if (draft === undefined) return;

    const name = draft.trim();
    if (name === "" || name === status.name) return;
    updateStatus(status, { name });
  }

  function commitColor(status: BoardStatus) {
    const color = colorDrafts[status.id];
    dropDraft(setColorDrafts, status.id);
    if (color === undefined || color === status.color) return;
    updateStatus(status, { color });
  }

  function move(index: number, offset: -1 | 1) {
    const ids = ordered.map((status) => status.id);
    const target = index + offset;
    if (target < 0 || target >= ids.length) return;
    [ids[index], ids[target]] = [ids[target], ids[index]];

    void run(() =>
      request(
        "/order",
        { method: "PUT", body: JSON.stringify({ status_ids: ids }) },
        "Unable to reorder columns",
      ),
    );
  }

  function startDeletion(status: BoardStatus) {
    if (status.task_count === 0) {
      if (!window.confirm(`Delete the empty column "${status.name}"?`)) return;
      void run(() =>
        request(`/${status.id}`, { method: "DELETE" }, "Unable to delete column"),
      );
      return;
    }

    const target =
      ordered.find((item) => item.id !== status.id && item.is_initial) ??
      ordered.find((item) => item.id !== status.id);
    if (target) setDeletion({ id: status.id, target: target.id });
  }

  function confirmDeletion(status: BoardStatus) {
    if (!deletion) return;
    const { target } = deletion;
    setDeletion(null);
    void run(() =>
      request(
        `/${status.id}?target_status_id=${target}`,
        { method: "DELETE" },
        "Unable to delete column",
      ),
    );
  }

  return (
    <aside className="board-members board-workflow" aria-label="Board workflow">
      <header className="board-members-header">
        <h2>Workflow</h2>
        <button type="button" className="board-members-close" onClick={onClose}>
          Close
        </button>
      </header>

      <p className="board-workflow-hint">
        New tasks start in the <strong>initial</strong> column. The category
        tells the dashboard whether a task is still to do, in progress or done.
      </p>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      <ul className="board-members-list board-workflow-list">
        {ordered.map((status, index) => {
          const deleting = deletion?.id === status.id;
          const canDelete = !status.is_initial && ordered.length > 1;

          return (
            <li key={status.id}>
              <input
                type="color"
                className="board-workflow-color"
                value={colorDrafts[status.id] ?? status.color}
                onChange={(event) =>
                  setColorDrafts((current) => ({
                    ...current,
                    [status.id]: event.target.value,
                  }))
                }
                onBlur={() => commitColor(status)}
                disabled={busy}
                aria-label={`Color of ${status.name}`}
              />

              <input
                className="board-workflow-name"
                value={nameDrafts[status.id] ?? status.name}
                maxLength={50}
                onChange={(event) =>
                  setNameDrafts((current) => ({
                    ...current,
                    [status.id]: event.target.value,
                  }))
                }
                onBlur={() => commitName(status)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") event.currentTarget.blur();
                  if (event.key === "Escape") dropDraft(setNameDrafts, status.id);
                }}
                disabled={busy}
                aria-label={`Name of ${status.name}`}
              />

              <select
                value={status.category}
                onChange={(event) =>
                  updateStatus(status, {
                    category: event.target.value as StatusCategory,
                  })
                }
                disabled={busy}
                aria-label={`Category of ${status.name}`}
              >
                {categories.map((category) => (
                  <option key={category} value={category}>
                    {categoryLabels[category]}
                  </option>
                ))}
              </select>

              <span className="board-workflow-count">
                {status.task_count} {status.task_count === 1 ? "task" : "tasks"}
              </span>

              {status.is_initial ? (
                <span className="board-workflow-initial">Initial</span>
              ) : (
                <button
                  type="button"
                  className="board-members-close"
                  onClick={() => updateStatus(status, { is_initial: true })}
                  disabled={busy}
                >
                  Make initial
                </button>
              )}

              <div className="board-workflow-order">
                <button
                  type="button"
                  onClick={() => move(index, -1)}
                  disabled={busy || index === 0}
                  aria-label={`Move ${status.name} left`}
                >
                  <FontAwesomeIcon icon={faArrowLeft} />
                </button>
                <button
                  type="button"
                  onClick={() => move(index, 1)}
                  disabled={busy || index === ordered.length - 1}
                  aria-label={`Move ${status.name} right`}
                >
                  <FontAwesomeIcon icon={faArrowRight} />
                </button>
              </div>

              {deleting ? (
                <div className="board-workflow-delete">
                  <label>
                    Move {status.task_count}{" "}
                    {status.task_count === 1 ? "task" : "tasks"} to
                    <select
                      value={deletion.target}
                      onChange={(event) =>
                        setDeletion({
                          id: status.id,
                          target: Number(event.target.value),
                        })
                      }
                      disabled={busy}
                    >
                      {ordered
                        .filter((item) => item.id !== status.id)
                        .map((item) => (
                          <option key={item.id} value={item.id}>
                            {item.name}
                          </option>
                        ))}
                    </select>
                  </label>
                  <button
                    type="button"
                    className="board-members-remove"
                    onClick={() => confirmDeletion(status)}
                    disabled={busy}
                  >
                    Delete
                  </button>
                  <button
                    type="button"
                    className="board-members-close"
                    onClick={() => setDeletion(null)}
                    disabled={busy}
                  >
                    Cancel
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  className="board-members-remove"
                  onClick={() => startDeletion(status)}
                  disabled={busy || !canDelete}
                  title={
                    canDelete
                      ? undefined
                      : "Make another column initial before deleting this one"
                  }
                >
                  Delete
                </button>
              )}
            </li>
          );
        })}
      </ul>

      {ordered.length < MAX_STATUSES && (
        <form className="board-members-form board-workflow-form" onSubmit={addStatus}>
          <input
            type="color"
            className="board-workflow-color"
            value={newColor}
            onChange={(event) => setNewColor(event.target.value)}
            disabled={busy}
            aria-label="New column color"
          />
          <input
            required
            maxLength={50}
            placeholder="New column name"
            value={newName}
            onChange={(event) => setNewName(event.target.value)}
            disabled={busy}
            aria-label="New column name"
          />
          <select
            value={newCategory}
            onChange={(event) => setNewCategory(event.target.value as StatusCategory)}
            disabled={busy}
            aria-label="New column category"
          >
            {categories.map((category) => (
              <option key={category} value={category}>
                {categoryLabels[category]}
              </option>
            ))}
          </select>
          <button type="submit" disabled={busy || newName.trim() === ""}>
            Add column
          </button>
        </form>
      )}
    </aside>
  );
}
