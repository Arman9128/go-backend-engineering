"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faChevronLeft, faChevronRight } from "@fortawesome/free-solid-svg-icons";
import type {
  TaskAssignee,
  TaskStatusRef,
} from "@/components/boards/use-board-live-updates";
import { AssigneeAvatar, assigneeLabel } from "@/components/tasks/assignee";
import { readError } from "@/lib/api-error";

// ArchiveBoard is a board the user can open, with their role on it.
export type ArchiveBoard = {
  id: number;
  name: string;
  is_default: boolean;
  role: string;
};

// ArchivedTask is the part of an archived task the list shows.
type ArchivedTask = {
  id: number;
  name: string;
  // The column the task was archived from; a restore puts it back there.
  status: TaskStatusRef;
  archived_at: string | null;
  // Null once the user who archived the task deleted their account.
  archived_by: TaskAssignee | null;
};

type ArchivedTaskListResponse = {
  items: ArchivedTask[];
  total: number;
};

const PAGE_SIZE = 20;
const SEARCH_DELAY_MS = 300;
// The API accepts search terms of at most this many characters.
const MAX_SEARCH_LENGTH = 200;

const archivedAtFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "2-digit",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});

function formatArchivedAt(value: string | null): string {
  if (value === null) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : archivedAtFormat.format(date);
}

// pageNumbers returns the pages to offer: the first, the last, and those
// around the current one, with null for each gap (as on the Boards page).
function pageNumbers(current: number, last: number): (number | null)[] {
  const pages: (number | null)[] = [];
  for (let page = 1; page <= last; page++) {
    if (page === 1 || page === last || Math.abs(page - current) <= 1) {
      pages.push(page);
    } else if (pages[pages.length - 1] !== null) {
      pages.push(null);
    }
  }
  return pages;
}

// archiveURL is the page's address for a board, page and search term, so a
// reload or a shared link shows the same list.
function archiveURL(boardId: number, page: number, search: string): string {
  const params = new URLSearchParams({ board: String(boardId) });
  if (page > 1) params.set("page", String(page));
  if (search !== "") params.set("q", search);
  return `/archive?${params}`;
}

type TaskArchiveProps = {
  boards: ArchiveBoard[];
  // Null when the user has no boards.
  initialBoardId: number | null;
  initialPage: number;
  initialSearch: string;
};

/**
 * TaskArchive lists the archived tasks of one board at a time, newest
 * first, with a search by name and pages of PAGE_SIZE. Owners, editors and
 * administrators restore a task to its column; viewers only read. The list
 * is not updated live: it reloads when the board, page or search changes
 * and after a restore.
 */
export default function TaskArchive({
  boards,
  initialBoardId,
  initialPage,
  initialSearch,
}: TaskArchiveProps) {
  const router = useRouter();
  const [boardId, setBoardId] = useState(initialBoardId);
  const [page, setPage] = useState(initialPage);
  // The text in the search box, and the trimmed term the list is filtered by
  // once typing pauses.
  const [query, setQuery] = useState(initialSearch);
  const [search, setSearch] = useState(initialSearch);
  // Null until the board's first page loads.
  const [items, setItems] = useState<ArchivedTask[] | null>(null);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(initialBoardId !== null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [restoringId, setRestoringId] = useState<number | null>(null);
  // Only the newest request may change the list.
  const requestRef = useRef(0);

  const board = boards.find((item) => item.id === boardId);
  const canRestore = board !== undefined && board.role !== "viewer";
  const lastPage = Math.max(1, Math.ceil(total / PAGE_SIZE));

  // load reads the current page. A successful load clears a restore error,
  // unless keepActionError is set: the reload right after a failed restore
  // keeps that error on screen.
  const load = useCallback(
    async (keepActionError = false) => {
      if (boardId === null) return;
      const request = ++requestRef.current;
      setLoading(true);
      try {
        const params = new URLSearchParams({
          limit: String(PAGE_SIZE),
          offset: String((page - 1) * PAGE_SIZE),
        });
        if (search !== "") params.set("q", search);

        const response = await fetch(`/api/boards/${boardId}/archived-tasks?${params}`, {
          cache: "no-store",
        });
        if (response.status === 401) {
          router.replace("/login");
          return;
        }
        if (!response.ok) {
          throw new Error(await readError(response, "Unable to load the archive"));
        }

        const data = (await response.json()) as ArchivedTaskListResponse;
        if (request !== requestRef.current) return;
        if (data.items.length === 0 && page > 1) {
          // Past the end (tasks were restored, or an old link): show the
          // last page that has tasks; the page change loads it.
          setPage(Math.max(1, Math.ceil(data.total / PAGE_SIZE)));
          return;
        }
        setItems(data.items);
        setTotal(data.total);
        setLoadError(null);
        if (!keepActionError) setActionError(null);
        window.history.replaceState(null, "", archiveURL(boardId, page, search));
      } catch (error) {
        if (request !== requestRef.current) return;
        setLoadError(error instanceof Error ? error.message : "Unable to load the archive");
      } finally {
        if (request === requestRef.current) setLoading(false);
      }
    },
    [boardId, page, search, router],
  );

  useEffect(() => {
    // Loading is the effect's purpose; state changes only after the fetch.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void load();
  }, [load]);

  // Apply the search term once typing pauses, from the first page.
  useEffect(() => {
    const term = query.trim();
    if (term === search) return;
    const timer = window.setTimeout(() => {
      setSearch(term);
      setPage(1);
      setActionError(null);
    }, SEARCH_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [query, search]);

  function selectBoard(id: number) {
    if (id === boardId) return;
    setBoardId(id);
    setPage(1);
    setQuery("");
    setSearch("");
    setItems(null);
    setTotal(0);
    setLoadError(null);
    setActionError(null);
  }

  function goToPage(target: number) {
    const next = Math.min(Math.max(target, 1), lastPage);
    if (next === page) return;
    setActionError(null);
    setPage(next);
  }

  async function restore(task: ArchivedTask) {
    if (!canRestore || restoringId !== null) return;

    setRestoringId(task.id);
    setActionError(null);
    try {
      const response = await fetch(`/api/tasks/${task.id}/restore`, { method: "POST" });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        const message = await readError(response, "Unable to restore task");
        // Restored or deleted meanwhile: the list is out of date.
        if (response.status === 404 || response.status === 409) void load(true);
        throw new Error(message);
      }
      void load();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : "Request failed");
    } finally {
      setRestoringId(null);
    }
  }

  const firstShown = total === 0 ? 0 : (page - 1) * PAGE_SIZE + 1;
  const lastShown = (page - 1) * PAGE_SIZE + (items?.length ?? 0);

  return (
    <div className="boards-page">
      <section className="boards-heading">
        <div>
          <div className="eyebrow">YOUR WORKSPACE</div>
          <h1>Archive</h1>
          <p className="page-subtitle">
            Archived tasks are hidden from their board. Restoring a task puts it at the end
            of its column.
          </p>
        </div>

        <div className="boards-heading-meta">
          <span className="boards-total">{total}</span>
          <span>archived {total === 1 ? "task" : "tasks"}</span>
        </div>
      </section>

      {boards.length === 0 || boardId === null ? (
        <div className="boards-empty">
          <h2>No boards yet</h2>
          <p>Archived tasks appear here once you have a board.</p>
        </div>
      ) : (
        <>
          <section className="boards-toolbar archive-toolbar">
            <div className="archive-filters">
              <select
                className="board-select"
                value={boardId}
                onChange={(event) => selectBoard(Number(event.target.value))}
                aria-label="Board"
              >
                {boards.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.name}
                  </option>
                ))}
              </select>
              <input
                type="search"
                className="archive-search"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                maxLength={MAX_SEARCH_LENGTH}
                placeholder="Search archived tasks by name"
                aria-label="Search archived tasks by name"
              />
            </div>
            {!canRestore && (
              <p className="archive-hint">
                Owners, editors and administrators can restore archived tasks.
              </p>
            )}
          </section>

          {(loadError || actionError) && (
            <p className="boards-error" role="alert">
              {actionError ?? loadError}
            </p>
          )}

          <section className="panel tasks-panel archive-panel" aria-busy={loading}>
            <div className={`table-wrap${loading ? " is-loading" : ""}`}>
              <table>
                <thead>
                  <tr>
                    <th>TASK</th>
                    <th>COLUMN</th>
                    <th>ARCHIVED BY</th>
                    <th>ARCHIVED AT</th>
                    {canRestore && <th>ACTIONS</th>}
                  </tr>
                </thead>
                <tbody>
                  {items === null || items.length === 0 ? (
                    <tr>
                      <td colSpan={canRestore ? 5 : 4} className="empty-state">
                        {items === null
                          ? loading
                            ? "Loading archived tasks…"
                            : "The archive could not be loaded."
                          : search === ""
                            ? "No archived tasks on this board."
                            : `No archived tasks match "${search}".`}
                      </td>
                    </tr>
                  ) : (
                    items.map((task) => (
                      <tr key={task.id}>
                        <td>
                          <div className="task-name">
                            <div className="task-name-title archive-task-name">{task.name}</div>
                            <span>TASK-{task.id}</span>
                          </div>
                        </td>
                        <td>
                          <span
                            className="status"
                            style={{ "--status-color": task.status.color } as React.CSSProperties}
                          >
                            <i />
                            {task.status.name}
                          </span>
                        </td>
                        <td>
                          {task.archived_by ? (
                            <span className="assignee-cell">
                              <AssigneeAvatar
                                assignee={task.archived_by}
                                size={22}
                                role="Archived by"
                              />
                              {assigneeLabel(task.archived_by)}
                            </span>
                          ) : (
                            <span className="muted-text">Deleted user</span>
                          )}
                        </td>
                        <td className="date-cell">
                          <time dateTime={task.archived_at ?? undefined}>
                            {formatArchivedAt(task.archived_at)}
                          </time>
                        </td>
                        {canRestore && (
                          <td>
                            <button
                              type="button"
                              className="task-action-button"
                              onClick={() => void restore(task)}
                              disabled={restoringId !== null}
                            >
                              {restoringId === task.id ? "Restoring…" : "Restore"}
                            </button>
                          </td>
                        )}
                      </tr>
                    ))
                  )}
                </tbody>
              </table>
            </div>
          </section>

          {total > PAGE_SIZE && (
            <nav className="boards-pagination" aria-label="Archive pages">
              <span>
                {firstShown}–{lastShown} of {total}
              </span>
              <div className="boards-pagination-pages">
                <button
                  type="button"
                  onClick={() => goToPage(page - 1)}
                  disabled={loading || page <= 1}
                  aria-label="Previous page"
                >
                  <FontAwesomeIcon icon={faChevronLeft} />
                </button>
                {pageNumbers(page, lastPage).map((number, index) =>
                  number === null ? (
                    <span key={`gap-${index}`} className="boards-pagination-gap">
                      …
                    </span>
                  ) : (
                    <button
                      type="button"
                      key={number}
                      className={number === page ? "is-current" : undefined}
                      onClick={() => goToPage(number)}
                      disabled={loading}
                      aria-current={number === page ? "page" : undefined}
                    >
                      {number}
                    </button>
                  ),
                )}
                <button
                  type="button"
                  onClick={() => goToPage(page + 1)}
                  disabled={loading || page >= lastPage}
                  aria-label="Next page"
                >
                  <FontAwesomeIcon icon={faChevronRight} />
                </button>
              </div>
            </nav>
          )}
        </>
      )}
    </div>
  );
}
