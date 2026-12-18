"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faArrowLeft, faArrowRight, faXmark } from "@fortawesome/free-solid-svg-icons";
import type { BoardStatus } from "@/components/boards/use-board-live-updates";
import { Select } from "@/components/ui/select";
import { readError } from "@/lib/api-error";
import { formatDateTime } from "@/lib/format";

// The API allows at most this many statuses on one board.
const MAX_STATUSES = 20;

// Workflow history entries loaded per page.
const HISTORY_PAGE_SIZE = 20;

// BoardActivityEntry is one recorded change to the board's workflow.
type BoardActivityEntry = {
  id: number;
  actor_id: string | null;
  // Empty when the user was deleted.
  actor_name: string;
  action: string;
  details: Record<string, unknown>;
  created_at: string;
};

type BoardActivityPage = {
  items: BoardActivityEntry[];
  total: number;
};

// fetchWorkflowHistory loads one page of the board's workflow history, or
// returns null when the session has ended.
async function fetchWorkflowHistory(
  boardId: number,
  offset: number,
  signal?: AbortSignal,
): Promise<BoardActivityPage | null> {
  const response = await fetch(
    `/api/boards/${boardId}/activity?limit=${HISTORY_PAGE_SIZE}&offset=${offset}`,
    { cache: "no-store", signal },
  );
  if (response.status === 401) return null;
  if (!response.ok) {
    throw new Error(await readError(response, "Unable to load workflow history"));
  }
  return (await response.json()) as BoardActivityPage;
}

function asText(value: unknown): string | null {
  return typeof value === "string" ? value : null;
}

function asNumber(value: unknown): number | null {
  return typeof value === "number" ? value : null;
}

function asRecord(value: unknown): Record<string, unknown> {
  return typeof value === "object" && value !== null
    ? (value as Record<string, unknown>)
    : {};
}

/**
 * describeChange turns a history entry into a sentence. Statuses that
 * still exist are named by their current name.
 */
function describeChange(
  entry: BoardActivityEntry,
  statuses: BoardStatus[],
): string {
  const details = entry.details ?? {};
  const name = asText(details.name) ?? "a column";
  const statusName = (id: number | null) =>
    statuses.find((status) => status.id === id)?.name ??
    (id === null ? "another column" : `column #${id}`);

  switch (entry.action) {
    case "status_created":
      return `added the column "${name}"`;

    case "status_updated": {
      const before = asRecord(details.old);
      const after = asRecord(details.new);
      const changes: string[] = [];
      const oldName = asText(before.name);
      const newName = asText(after.name);
      if (oldName !== null && newName !== null) {
        changes.push(`renamed "${oldName}" to "${newName}"`);
      }
      if ("color" in after) {
        changes.push(`changed the color of "${name}" to ${asText(after.color) ?? "?"}`);
      }
      if (after.is_initial === true) {
        changes.push(`made "${name}" the initial column`);
      }
      if (after.is_final === true) {
        changes.push(`made "${name}" the final column`);
      }
      return changes.length > 0
        ? changes.join(", ")
        : `saved the column "${name}" without changes`;
    }

    case "statuses_reordered": {
      const order = Array.isArray(details.new_order)
        ? details.new_order.map((id) => statusName(asNumber(id)))
        : [];
      return order.length > 0
        ? `reordered the columns: ${order.join(" → ")}`
        : "reordered the columns";
    }

    case "status_deleted": {
      const moved = asNumber(details.moved_tasks);
      if (moved !== null && moved > 0) {
        const target = statusName(asNumber(details.target_status_id));
        return `deleted the column "${name}", moving ${moved} ${moved === 1 ? "task" : "tasks"} to "${target}"`;
      }
      return `deleted the column "${name}"`;
    }

    default:
      return "changed the workflow";
  }
}

type WorkflowHistoryProps = {
  boardId: number;
  statuses: BoardStatus[];
  // Changes after every successful change made in this editor.
  reloadToken: number;
};

/**
 * WorkflowHistory lists who changed the board's columns and when, newest
 * first. It reloads the first page:
 * - after every change made in this editor (reloadToken);
 * - whenever the board reloads its statuses. The board does that on every
 *   board.workflow_changed event, from this browser or another one, and
 *   each reload yields a new statuses array even when nothing in it
 *   changed, so an update that changed nothing reloads the history too.
 *   Other board reloads (new tasks, labels, reconnects) reload it as well,
 *   which costs one small request while the editor is open.
 */
function WorkflowHistory({ boardId, statuses, reloadToken }: WorkflowHistoryProps) {
  const router = useRouter();
  const [entries, setEntries] = useState<BoardActivityEntry[]>([]);
  const [total, setTotal] = useState(0);
  const [loaded, setLoaded] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // The signal of the current first page. A reload, a board change or
  // unmounting aborts it, and with it any "Load more" started on that page,
  // so an older page can never be appended to a newer first page.
  const pageSignal = useRef<AbortSignal | null>(null);
  // The inputs whose first page has arrived. While they differ from the
  // current ones, a reload is in flight and the shown entries are from the
  // previous reload, so "Load more" would ask for the wrong offset.
  const [firstPageOf, setFirstPageOf] = useState<{
    boardId: number;
    statuses: BoardStatus[];
    reloadToken: number;
  } | null>(null);
  const firstPageReady =
    firstPageOf !== null &&
    firstPageOf.boardId === boardId &&
    firstPageOf.statuses === statuses &&
    firstPageOf.reloadToken === reloadToken;
  // The inputs whose first page failed to load. Without it the button would
  // keep saying "Loading…" after such a failure although nothing is loading;
  // it stays disabled until a later reload succeeds.
  const [failedPageOf, setFailedPageOf] = useState<{
    boardId: number;
    statuses: BoardStatus[];
    reloadToken: number;
  } | null>(null);
  const firstPageFailed =
    failedPageOf !== null &&
    failedPageOf.boardId === boardId &&
    failedPageOf.statuses === statuses &&
    failedPageOf.reloadToken === reloadToken;

  useEffect(() => {
    const controller = new AbortController();
    pageSignal.current = controller.signal;

    async function loadFirstPage() {
      try {
        const page = await fetchWorkflowHistory(boardId, 0, controller.signal);
        if (controller.signal.aborted) return;
        if (page === null) {
          router.replace("/login");
          return;
        }
        setEntries(page.items);
        setTotal(page.total);
        setError(null);
        setFirstPageOf({ boardId, statuses, reloadToken });
      } catch (loadError) {
        if (controller.signal.aborted) return;
        setError(
          loadError instanceof Error
            ? loadError.message
            : "Unable to load workflow history",
        );
        setFailedPageOf({ boardId, statuses, reloadToken });
      } finally {
        if (!controller.signal.aborted) setLoaded(true);
      }
    }

    void loadFirstPage();
    return () => controller.abort();
  }, [boardId, statuses, reloadToken, router]);

  async function loadMore() {
    // Only on top of the current first page; a loadMore started before a
    // reload is dropped through the aborted signal below.
    if (!firstPageReady || loadingMore) return;
    const signal = pageSignal.current;
    if (!signal || signal.aborted) return;
    setLoadingMore(true);
    try {
      const page = await fetchWorkflowHistory(boardId, entries.length, signal);
      // The first page was reloaded meanwhile: drop this one.
      if (signal.aborted) return;
      if (page === null) {
        router.replace("/login");
        return;
      }
      // New changes may have shifted the pages: skip entries already shown.
      setEntries((current) => {
        const seen = new Set(current.map((entry) => entry.id));
        return [...current, ...page.items.filter((entry) => !seen.has(entry.id))];
      });
      setTotal(page.total);
      setError(null);
    } catch (loadError) {
      if (signal.aborted) return;
      setError(
        loadError instanceof Error
          ? loadError.message
          : "Unable to load workflow history",
      );
    } finally {
      setLoadingMore(false);
    }
  }

  return (
    <section className="board-workflow-history" aria-label="Workflow history">
      <h3>Workflow history</h3>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {loaded && entries.length === 0 && !error && (
        <p className="board-workflow-hint">No workflow changes yet.</p>
      )}

      {entries.length > 0 && (
        <ul className="board-members-list">
          {entries.map((entry) => (
            <li key={entry.id}>
              <span>
                <strong>{entry.actor_name || "A deleted user"}</strong>{" "}
                {describeChange(entry, statuses)}
              </span>
              <time dateTime={entry.created_at}>
                {formatDateTime(entry.created_at)}
              </time>
            </li>
          ))}
        </ul>
      )}

      {entries.length < total && (
        <button
          type="button"
          className="board-members-close"
          onClick={() => void loadMore()}
          disabled={loadingMore || !firstPageReady}
        >
          {loadingMore || (!firstPageReady && !firstPageFailed)
            ? "Loading…"
            : "Load more"}
        </button>
      )}
    </section>
  );
}

type BoardWorkflowProps = {
  boardId: number;
  statuses: BoardStatus[];
  // Called after every successful change so the board reloads its columns.
  onChanged: () => void;
  onClose: () => void;
};

type StatusPatch = Partial<
  Pick<BoardStatus, "name" | "color" | "is_initial" | "is_final">
>;

/**
 * BoardWorkflow lets the board's owner (or an admin) edit its columns:
 * add, rename, recolor, reorder, choose the column new tasks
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
  const [historyReload, setHistoryReload] = useState(0);
  const [newName, setNewName] = useState("");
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
      if (await action()) {
        // The change is recorded: reload the history even if the board's
        // own reload does not happen (for example while reconnecting).
        setHistoryReload((current) => current + 1);
        onChanged();
      }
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
        New tasks start in the <strong>initial</strong> column unless they are
        created in another one. Tasks in the <strong>final</strong> column are
        done: they are never overdue and count as done in project analytics.
      </p>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      <ul className="board-members-list board-workflow-list">
        {ordered.map((status, index) => {
          const deleting = deletion?.id === status.id;
          const canDelete =
            !status.is_initial && !status.is_final && ordered.length > 1;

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

              {status.is_final ? (
                <span className="board-workflow-initial">Final</span>
              ) : (
                <button
                  type="button"
                  className="board-members-close"
                  onClick={() => updateStatus(status, { is_final: true })}
                  disabled={busy}
                >
                  Make final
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
                  <div className="board-workflow-delete-field">
                    <span id={`workflow-delete-target-${status.id}`}>
                      Move {status.task_count}{" "}
                      {status.task_count === 1 ? "task" : "tasks"} to
                    </span>
                    <Select
                      className="board-workflow-target"
                      value={deletion.target}
                      onChange={(target) => setDeletion({ id: status.id, target })}
                      options={ordered
                        .filter((item) => item.id !== status.id)
                        .map((item) => ({ value: item.id, label: item.name }))}
                      disabled={busy}
                      aria-labelledby={`workflow-delete-target-${status.id}`}
                    />
                  </div>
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
          <button type="submit" disabled={busy || newName.trim() === ""}>
            Add column
          </button>
        </form>
      )}

      <WorkflowHistory
        boardId={boardId}
        statuses={statuses}
        reloadToken={historyReload}
      />
    </aside>
  );
}
