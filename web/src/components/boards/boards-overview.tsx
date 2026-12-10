"use client";

import { useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  role: "owner" | "editor" | "viewer" | "admin";
  created_at: string;
  updated_at: string;
  task_count: number;
};

function BoardIcon({ variant }: { variant: number }) {
  const icons = [
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <rect x="3" y="3" width="8" height="8" rx="2" />
      <rect x="13" y="3" width="8" height="5" rx="2" />
      <rect x="13" y="10" width="8" height="11" rx="2" />
      <rect x="3" y="13" width="8" height="8" rx="2" />
    </svg>,
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H17a3 3 0 0 1 3 3v12a3 3 0 0 1-3 3H6.5A2.5 2.5 0 0 1 4 18.5z" />
      <path d="M4 6h13M8 10h8M8 14h6" />
      <path d="M4 18h13" />
    </svg>,
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true">
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 3.5v17M3.5 12h17" />
      <path d="m6 6 12 12M18 6 6 18" />
    </svg>,
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true">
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

export default function BoardsOverview({
  initialBoards,
}: {
  initialBoards: BoardItem[];
}) {
  const router = useRouter();
  const [boards, setBoards] = useState(initialBoards);
  const [newBoardName, setNewBoardName] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function createBoard(event: React.FormEvent<HTMLFormElement>) {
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
        const result = await response.json().catch(() => ({}));
        throw new Error(result.error ?? "Unable to create board.");
      }

      const board = (await response.json()) as BoardItem;

      setBoards((current) => [...current, board]);
      setNewBoardName("");
      router.push(`/boards/${board.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to create board.");
    } finally {
      setCreating(false);
    }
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
          <span className="boards-total">{boards.length}</span>
          <span>{boards.length === 1 ? "Board" : "Boards"} in workspace</span>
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
        <div className="boards-grid">
          {boards.map((board, index) => (
            <Link
              className="board-card"
              href={`/boards/${board.id}`}
              key={board.id}
            >
              <div className="board-card-top">
                <div className={`board-card-icon board-card-icon-${index % 4}`}>
                  <BoardIcon variant={index % 4} />
                </div>

                <span className="board-card-arrow">
                  <ArrowIcon />
                </span>
              </div>

              <div className="board-card-title-row">
                <h3>{board.name}</h3>
                {board.is_default && (
                  <span className="board-default-badge">Default</span>
                )}
                {(board.role === "editor" || board.role === "viewer") && (
                  <span className={`board-role-badge board-role-${board.role}`}>
                    Shared · {board.role === "editor" ? "Editor" : "Viewer"}
                  </span>
                )}
              </div>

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
            </Link>
          ))}
        </div>
      ) : (
        <div className="boards-empty">
          <div className="boards-empty-icon">
            <EmptyIcon />
          </div>
          <h2>No boards yet</h2>
          <p>Create your first board to start organizing your tasks.</p>
        </div>
      )}
    </div>
  );
}
