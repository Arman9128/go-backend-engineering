"use client";

import { useCallback, useEffect, useState, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faChevronLeft,
  faChevronRight,
  faFolderOpen,
  faPen,
  faTrashCan,
  faXmark,
} from "@fortawesome/free-solid-svg-icons";
import { BOARDS_PAGE_SIZE } from "@/components/boards/boards-pagination";

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  role: "owner" | "editor" | "viewer" | "admin";
  created_at: string;
  updated_at: string;
  task_count: number;
  project: { id: number; name: string } | null;
};

function BoardIcon({ variant }: { variant: number }) {
  const icons = [
    <svg key="grid" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <rect x="3" y="3" width="8" height="8" rx="2" />
      <rect x="13" y="3" width="8" height="5" rx="2" />
      <rect x="13" y="10" width="8" height="11" rx="2" />
      <rect x="3" y="13" width="8" height="8" rx="2" />
    </svg>,
    <svg key="book" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H17a3 3 0 0 1 3 3v12a3 3 0 0 1-3 3H6.5A2.5 2.5 0 0 1 4 18.5z" />
      <path d="M4 6h13M8 10h8M8 14h6" />
      <path d="M4 18h13" />
    </svg>,
    <svg key="target" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 3.5v17M3.5 12h17" />
      <path d="m6 6 12 12M18 6 6 18" />
    </svg>,
    <svg key="checklist" viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H17a3 3 0 0 1 3 3v12a3 3 0 0 1-3 3H6.5A2.5 2.5 0 0 1 4 18.5z" />
      <path d="M8 8h8M8 12h5M8 16h7" />
      <path d="m16 15 2 2 3-4" />
    </svg>,
  ];

  return <>{icons[variant % icons.length]}</>;
}

function PlusIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M10 4v12M4 10h12" />
    </svg>
  );
}

function ArrowIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M5 15 15 5M6 5h9v9" />
    </svg>
  );
}

function TasksIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M7 5h9M7 10h9M7 15h9" />
      <path d="m3 5 1 1 2-2M3 10l1 1 2-2M3 15l1 1 2-2" />
    </svg>
  );
}

function EmptyIcon() {
  return (
    <svg viewBox="0 0 48 48" fill="none" aria-hidden="true">
      <rect x="6" y="7" width="36" height="34" rx="7" />
      <path d="M6 17h36M18 17v24M30 17v24" />
      <path d="M13 12h.01M18 12h.01M23 12h.01" />
    </svg>
  );
}

type BoardPageResponse = {
  items: BoardItem[];
  total: number;
};

type Dialog = { kind: "rename" | "delete"; board: BoardItem } | null;

async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}

function formatDate(value: string) {
  const date = new Date(value);

  if (Number.isNaN(date.getTime())) return "Recently updated";

  return new Intl.DateTimeFormat("en-US", {
    month: "short",
    day: "numeric",
    year: "numeric",
  }).format(date);
}

// pageNumbers returns the pages to offer: the first, the last, and those
// around the current one, with null for each gap.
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

/**
 * BoardsOverview lists the user's boards a page at a time and lets them
 * create boards and, as owner or administrator, rename and delete them.
 */
export default function BoardsOverview({
  initialBoards,
  initialTotal,
  initialPage,
}: {
  initialBoards: BoardItem[];
  initialTotal: number;
  initialPage: number;
}) {
  const router = useRouter();
  const [boards, setBoards] = useState(initialBoards);
  const [total, setTotal] = useState(initialTotal);
  const [page, setPage] = useState(initialPage);
  const [loading, setLoading] = useState(false);
  const [newBoardName, setNewBoardName] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [dialog, setDialog] = useState<Dialog>(null);
  const [renameValue, setRenameValue] = useState("");
  const [confirmValue, setConfirmValue] = useState("");
  const [dialogError, setDialogError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const lastPage = Math.max(1, Math.ceil(total / BOARDS_PAGE_SIZE));

  const loadPage = useCallback(
    async (target: number) => {
      setLoading(true);
      setError(null);
      try {
        let current = Math.max(1, target);
        let data: BoardPageResponse;
        for (;;) {
          const offset = (current - 1) * BOARDS_PAGE_SIZE;
          const response = await fetch(
            `/api/boards?limit=${BOARDS_PAGE_SIZE}&offset=${offset}`,
            { cache: "no-store" },
          );
          if (response.status === 401) {
            router.replace("/login");
            return;
          }
          if (!response.ok) {
            throw new Error(await readError(response, "Unable to load boards"));
          }
          data = (await response.json()) as BoardPageResponse;
          // Past the end, for example after deleting the last board of the
          // last page: go to the new last page.
          const last = Math.max(1, Math.ceil(data.total / BOARDS_PAGE_SIZE));
          if (data.items.length > 0 || current <= last) break;
          current = last;
        }

        setBoards(data.items);
        setTotal(data.total);
        setPage(current);
        window.history.replaceState(
          null,
          "",
          current > 1 ? `/boards?page=${current}` : "/boards",
        );
      } catch (loadError) {
        setError(loadError instanceof Error ? loadError.message : "Unable to load boards.");
      } finally {
        setLoading(false);
      }
    },
    [router],
  );

  // A page past the end, from an old link, shows the last page instead.
  useEffect(() => {
    if (initialBoards.length === 0 && initialTotal > 0) {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      void loadPage(Math.ceil(initialTotal / BOARDS_PAGE_SIZE));
    }
  }, [initialBoards.length, initialTotal, loadPage]);

  // Escape closes a dialog unless a request is running.
  useEffect(() => {
    if (!dialog) return;
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape" && !saving) setDialog(null);
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [dialog, saving]);

  async function createBoard(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();

    const name = newBoardName.trim();
    if (!name || creating) return;

    setCreating(true);
    setError(null);

    try {
      const response = await fetch("/api/boards", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name }),
      });

      if (response.status === 401) {
        router.replace("/login");
        return;
      }

      if (!response.ok) {
        throw new Error(await readError(response, "Unable to create board"));
      }

      const board = (await response.json()) as BoardItem;
      setNewBoardName("");
      router.push(`/boards/${board.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to create board.");
    } finally {
      setCreating(false);
    }
  }

  function openDialog(kind: "rename" | "delete", board: BoardItem) {
    setDialog({ kind, board });
    setRenameValue(board.name);
    setConfirmValue("");
    setDialogError(null);
  }

  async function submitDialog(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!dialog || saving) return;
    const { kind, board } = dialog;

    const name = renameValue.trim();
    if (kind === "rename" && (name === "" || name === board.name)) return;

    setSaving(true);
    setDialogError(null);
    try {
      const response = await fetch(`/api/boards/${board.id}`, {
        method: kind === "rename" ? "PATCH" : "DELETE",
        headers: kind === "rename" ? { "Content-Type": "application/json" } : undefined,
        body: kind === "rename" ? JSON.stringify({ name }) : undefined,
      });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        throw new Error(
          await readError(
            response,
            kind === "rename" ? "Unable to rename board" : "Unable to delete board",
          ),
        );
      }

      if (kind === "rename") {
        const renamed = (await response.json()) as BoardItem;
        setBoards((current) =>
          current.map((item) =>
            item.id === renamed.id
              ? { ...item, name: renamed.name, updated_at: renamed.updated_at }
              : item,
          ),
        );
      } else {
        await loadPage(page);
      }
      setDialog(null);
    } catch (submitError) {
      setDialogError(submitError instanceof Error ? submitError.message : "Request failed");
    } finally {
      setSaving(false);
    }
  }

  // Deleting a board with tasks asks for its name, as the tasks go with it.
  const deleteNeedsName = dialog?.kind === "delete" && dialog.board.task_count > 0;
  const canSubmitDialog =
    dialog?.kind === "rename"
      ? renameValue.trim() !== "" && renameValue.trim() !== dialog.board.name
      : !deleteNeedsName || confirmValue.trim() === dialog?.board.name;

  const firstShown = total === 0 ? 0 : (page - 1) * BOARDS_PAGE_SIZE + 1;
  const lastShown = (page - 1) * BOARDS_PAGE_SIZE + boards.length;

  return (
    <div className="boards-page">
      <section className="boards-heading">
        <div>
          <div className="eyebrow">YOUR WORKSPACE</div>
          <h1>Your boards</h1>
          <p className="page-subtitle">
            Organize projects, collaborate with your team, and keep work moving.
          </p>
        </div>

        <div className="boards-heading-meta">
          <span className="boards-total">{total}</span>
          <span>{total === 1 ? "Board" : "Boards"} in workspace</span>
        </div>
      </section>

      <section className="boards-toolbar">
        <div>
          <h2>All boards</h2>
          <p>Choose a workspace to view and manage its tasks.</p>
        </div>

        <form className="boards-create-form" onSubmit={createBoard}>
          <input
            type="text"
            value={newBoardName}
            onChange={(event) => setNewBoardName(event.target.value)}
            placeholder="Name your new board"
            aria-label="New board name"
            maxLength={100}
          />
          <button type="submit" disabled={creating || !newBoardName.trim()}>
            <PlusIcon />
            {creating ? "Creating..." : "Create board"}
          </button>
        </form>
      </section>

      {error && (
        <p className="boards-error" role="alert">
          {error}
        </p>
      )}

      {boards.length > 0 ? (
        <div className={`boards-grid${loading ? " is-loading" : ""}`} aria-busy={loading}>
          {boards.map((board, index) => {
            const variant = ((page - 1) * BOARDS_PAGE_SIZE + index) % 4;
            const canManage = board.role === "owner" || board.role === "admin";
            return (
              <article className="board-card" key={board.id}>
                <div className="board-card-top">
                  <div className={`board-card-icon board-card-icon-${variant}`}>
                    <BoardIcon variant={variant} />
                  </div>

                  {canManage ? (
                    <div className="board-card-actions">
                      <button
                        type="button"
                        onClick={() => openDialog("rename", board)}
                        aria-label={`Rename ${board.name}`}
                        title="Rename board"
                      >
                        <FontAwesomeIcon icon={faPen} />
                      </button>
                      <button
                        type="button"
                        className="danger"
                        onClick={() => openDialog("delete", board)}
                        disabled={board.is_default}
                        aria-label={`Delete ${board.name}`}
                        title={
                          board.is_default
                            ? "The default board cannot be deleted"
                            : "Delete board"
                        }
                      >
                        <FontAwesomeIcon icon={faTrashCan} />
                      </button>
                    </div>
                  ) : (
                    <span className="board-card-arrow">
                      <ArrowIcon />
                    </span>
                  )}
                </div>

                <div className="board-card-title-row">
                  <h3>
                    {/* The link covers the whole card; see .board-card-link. */}
                    <Link className="board-card-link" href={`/boards/${board.id}`}>
                      {board.name}
                    </Link>
                  </h3>
                  {board.is_default && (
                    <span className="board-default-badge">Default</span>
                  )}
                  {(board.role === "editor" || board.role === "viewer") && (
                    <span className={`board-role-badge board-role-${board.role}`}>
                      Shared · {board.role === "editor" ? "Editor" : "Viewer"}
                    </span>
                  )}
                </div>

                {board.project && (
                  <Link
                    className="board-project-badge"
                    href={`/projects/${board.project.id}`}
                    title={`Project: ${board.project.name}`}
                  >
                    <FontAwesomeIcon icon={faFolderOpen} />
                    {board.project.name}
                  </Link>
                )}

                <div className="board-card-bottom">
                  <div className="board-task-count">
                    <span className="board-task-count-icon">
                      <TasksIcon />
                    </span>
                    <strong>{board.task_count}</strong>
                    <span>{board.task_count === 1 ? "task" : "tasks"}</span>
                  </div>

                  <span className="board-updated">
                    Updated {formatDate(board.updated_at)}
                  </span>
                </div>
              </article>
            );
          })}
        </div>
      ) : (
        !loading && (
          <div className="boards-empty">
            <div className="boards-empty-icon">
              <EmptyIcon />
            </div>
            <h2>No boards yet</h2>
            <p>Create your first board to start organizing your tasks.</p>
          </div>
        )
      )}

      {total > BOARDS_PAGE_SIZE && (
        <nav className="boards-pagination" aria-label="Board pages">
          <span>
            {firstShown}–{lastShown} of {total}
          </span>
          <div className="boards-pagination-pages">
            <button
              type="button"
              onClick={() => void loadPage(page - 1)}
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
                  onClick={() => void loadPage(number)}
                  disabled={loading}
                  aria-current={number === page ? "page" : undefined}
                >
                  {number}
                </button>
              ),
            )}
            <button
              type="button"
              onClick={() => void loadPage(page + 1)}
              disabled={loading || page >= lastPage}
              aria-label="Next page"
            >
              <FontAwesomeIcon icon={faChevronRight} />
            </button>
          </div>
        </nav>
      )}

      {dialog && (
        <div
          className="task-modal-backdrop"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && !saving) setDialog(null);
          }}
        >
          <div
            className="task-modal board-dialog"
            role="dialog"
            aria-modal="true"
            aria-labelledby="board-dialog-title"
          >
            <form onSubmit={submitDialog}>
              <header className="task-modal-header">
                <h2 id="board-dialog-title">
                  {dialog.kind === "rename" ? "Rename board" : "Delete board"}
                </h2>
                <button
                  type="button"
                  className="task-modal-close"
                  onClick={() => setDialog(null)}
                  disabled={saving}
                  aria-label="Close"
                >
                  <FontAwesomeIcon icon={faXmark} />
                </button>
              </header>

              <div className="task-modal-body">
                {dialog.kind === "rename" ? (
                  <label className="task-modal-field">
                    <span>Board name</span>
                    <input
                      value={renameValue}
                      onChange={(event) => setRenameValue(event.target.value)}
                      maxLength={100}
                      autoFocus
                      required
                    />
                  </label>
                ) : (
                  <>
                    <p className="board-dialog-warning">
                      Delete <strong>{dialog.board.name}</strong>?{" "}
                      {dialog.board.task_count > 0
                        ? `Its ${dialog.board.task_count} ${dialog.board.task_count === 1 ? "task" : "tasks"}, their comments, the workflow and all memberships will be deleted too.`
                        : "Its workflow and memberships will be deleted too."}{" "}
                      This cannot be undone.
                    </p>
                    {deleteNeedsName && (
                      <label className="task-modal-field">
                        <span>Type the board name to confirm</span>
                        <input
                          value={confirmValue}
                          onChange={(event) => setConfirmValue(event.target.value)}
                          placeholder={dialog.board.name}
                          autoFocus
                        />
                      </label>
                    )}
                  </>
                )}

                {dialogError && (
                  <div className="kanban-error" role="alert">
                    {dialogError}
                  </div>
                )}
              </div>

              <footer className="task-modal-footer">
                <button
                  type="button"
                  className="task-modal-secondary"
                  onClick={() => setDialog(null)}
                  disabled={saving}
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className={dialog.kind === "delete" ? "task-modal-danger" : "task-modal-primary"}
                  disabled={saving || !canSubmitDialog}
                >
                  {dialog.kind === "rename"
                    ? saving ? "Saving…" : "Save"
                    : saving ? "Deleting…" : "Delete board"}
                </button>
              </footer>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
