"use client";

import { useCallback, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  BOARD_TASK_LIMIT,
  useBoardLiveUpdates,
  type BoardTask as TaskItem,
  type ConnectionState,
  type TaskStatus,
} from "@/components/boards/use-board-live-updates";
import BoardMembers, {
  roleLabels,
  type BoardRole,
} from "@/components/boards/board-members";

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  role: BoardRole;
  created_at: string;
  updated_at: string;
  task_count: number;
};

type KanbanBoardProps = {
  board: BoardItem;
  initialTasks: TaskItem[];
  total: number;
  wsUrl: string;
  currentUserId: string;
};

const connectionLabels: Record<ConnectionState, string> = {
  connecting: "Connecting…",
  syncing: "Synchronizing…",
  connected: "Live",
  reconnecting: "Reconnecting…",
};

const columns: {
  status: TaskStatus;
  title: string;
  description: string;
}[] = [
  { status: "pending", title: "Pending", description: "Waiting to be started" },
  { status: "processing", title: "In progress", description: "Currently being worked on" },
  { status: "completed", title: "Completed", description: "Successfully finished" },
  { status: "failed", title: "Failed", description: "Needs attention" },
  { status: "rejected", title: "Rejected", description: "Not approved" },
];

function BackIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M12.5 4.5 7 10l5.5 5.5M7.5 10H17" />
    </svg>
  );
}

function StatusIcon({ status }: { status: TaskStatus }) {
  const common = {
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.7,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true as const,
  };

  switch (status) {
    case "pending":
      return (
        <svg viewBox="0 0 20 20" {...common}>
          <circle cx="10" cy="10" r="7" />
          <path d="M10 6v4l2.5 1.5" />
        </svg>
      );
    case "processing":
      return (
        <svg viewBox="0 0 20 20" {...common}>
          <path d="M16.2 8A6.5 6.5 0 0 0 5 5.1L3.5 7" />
          <path d="M3.5 3.5V7H7" />
          <path d="M3.8 12A6.5 6.5 0 0 0 15 14.9l1.5-1.9" />
          <path d="M16.5 16.5V13H13" />
        </svg>
      );
    case "completed":
      return (
        <svg viewBox="0 0 20 20" {...common}>
          <path d="m4.5 10.5 3.5 3.5 7.5-8" />
        </svg>
      );
    case "failed":
      return (
        <svg viewBox="0 0 20 20" {...common}>
          <path d="M10 2.8 18 17H2z" />
          <path d="M10 7v4.5M10 14.5h.01" />
        </svg>
      );
    case "rejected":
      return (
        <svg viewBox="0 0 20 20" {...common}>
          <circle cx="10" cy="10" r="7" />
          <path d="m7 7 6 6m0-6-6 6" />
        </svg>
      );
  }
}

function GripIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <circle cx="7" cy="5" r="1" />
      <circle cx="13" cy="5" r="1" />
      <circle cx="7" cy="10" r="1" />
      <circle cx="13" cy="10" r="1" />
      <circle cx="7" cy="15" r="1" />
      <circle cx="13" cy="15" r="1" />
    </svg>
  );
}

function AddIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M10 4v12M4 10h12" />
    </svg>
  );
}

function formatDate(value: string): string {
  const date = new Date(value);

  if (Number.isNaN(date.getTime())) {
    return "Recently created";
  }

  return new Intl.DateTimeFormat("en", {
    month: "short",
    day: "numeric",
    year: "numeric",
  }).format(date);
}

export default function KanbanBoard({
  board,
  initialTasks,
  total: initialTotal,
  wsUrl,
  currentUserId,
}: KanbanBoardProps) {
  const router = useRouter();
  // Viewers see the board live but cannot change it; the API enforces the
  // same rule.
  const canEdit = board.role !== "viewer";
  const [membersOpen, setMembersOpen] = useState(false);
  const [tasks, setTasks] = useState(initialTasks);
  const [total, setTotal] = useState(initialTotal);
  const [draggedTaskId, setDraggedTaskId] = useState<number | null>(null);
  const [movingTaskIds, setMovingTaskIds] = useState<number[]>([]);
  const [error, setError] = useState<string | null>(null);

  // Take fresh server data after router.refresh() without an extra render
  // pass: https://react.dev/learn/you-might-not-need-an-effect
  const [serverData, setServerData] = useState({ initialTasks, initialTotal });
  if (
    serverData.initialTasks !== initialTasks ||
    serverData.initialTotal !== initialTotal
  ) {
    setServerData({ initialTasks, initialTotal });
    setTasks(initialTasks);
    setTotal(initialTotal);
  }

  const redirectToLogin = useCallback(() => router.replace("/login"), [router]);
  const connectionState = useBoardLiveUpdates({
    boardId: board.id,
    wsUrl,
    tasks,
    setTasks,
    setTotal,
    onUnauthorized: redirectToLogin,
  });

  async function handleDrop(
    event: React.DragEvent<HTMLElement>,
    status: TaskStatus,
    targetTaskId?: number,
  ) {
    event.preventDefault();
    event.stopPropagation();

    const taskId = Number(event.dataTransfer.getData("text/plain"));
    const task = tasks.find((item) => item.id === taskId);

    if (
      !canEdit ||
      !Number.isInteger(taskId) ||
      taskId <= 0 ||
      !task ||
      movingTaskIds.includes(taskId)
    ) {
      setDraggedTaskId(null);
      return;
    }

    if (total > BOARD_TASK_LIMIT || tasks.length !== total) {
      setError(
        "Reordering is unavailable because this board has more than 100 tasks or not all tasks are loaded.",
      );
      setDraggedTaskId(null);
      return;
    }

    if (targetTaskId === taskId) {
      setDraggedTaskId(null);
      return;
    }

    const destinationTasks = tasks
      .filter((item) => item.status === status && item.id !== taskId)
      .sort((a, b) => a.position - b.position || a.id - b.id);

    const orderedIds = destinationTasks.map((item) => item.id);
    const insertIndex =
      targetTaskId === undefined
        ? orderedIds.length
        : orderedIds.indexOf(targetTaskId);

    if (targetTaskId !== undefined && insertIndex === -1) {
      setDraggedTaskId(null);
      return;
    }

    orderedIds.splice(insertIndex, 0, taskId);

    if (
      task.status === status &&
      tasks
        .filter((item) => item.status === status)
        .sort((a, b) => a.position - b.position || a.id - b.id)
        .every((item, index) => item.id === orderedIds[index])
    ) {
      setDraggedTaskId(null);
      return;
    }

    setError(null);
    setMovingTaskIds((current) => [...current, taskId]);

    try {
      // One request moves the task and saves the destination order
      // atomically: the server applies both or neither.
      const moveResponse = await fetch(
        `/api/boards/${board.id}/tasks/${taskId}/move`,
        {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            status,
            task_ids: orderedIds,
          }),
        },
      );

      if (moveResponse.status === 401) {
        router.push("/login");
        return;
      }

      if (moveResponse.status === 409) {
        throw new Error(
          "The board was changed elsewhere. It has been reloaded; try the move again.",
        );
      }

      if (!moveResponse.ok) {
        const data = (await moveResponse.json().catch(() => null)) as
          | { error?: string }
          | null;

        throw new Error(
          data?.error || `Unable to move task (HTTP ${moveResponse.status})`,
        );
      }

      setTasks((current) =>
        current.map((item) => {
          const position = orderedIds.indexOf(item.id);

          if (position === -1) {
            return item;
          }

          return { ...item, status, position };
        }),
      );
    } catch (moveError) {
      setError(
        moveError instanceof Error
          ? moveError.message
          : "Unable to save task order",
      );
      router.refresh();
    } finally {
      setMovingTaskIds((current) => current.filter((id) => id !== taskId));
      setDraggedTaskId(null);
    }
  }

  return (
    <section className="kanban-page">
      <div className="kanban-heading">
        <div>
          <Link href="/boards" className="kanban-back-link">
            <BackIcon /> All boards
          </Link>

          <div className="kanban-title-row">
            <h1>{board.name}</h1>
            {board.is_default && (
              <span className="kanban-default-badge">Default board</span>
            )}
            <span className={`board-role-badge board-role-${board.role}`}>
              {canEdit ? roleLabels[board.role] : "View only"}
            </span>
            <button
              type="button"
              className="board-members-toggle"
              onClick={() => setMembersOpen((open) => !open)}
              aria-expanded={membersOpen}
            >
              Members
            </button>
          </div>

          <p className="kanban-subtitle">
            Organize tasks and move work through each stage.
          </p>
        </div>

        <div className="kanban-heading-count">
          <strong>{total}</strong>
          <span>{total === 1 ? "task" : "tasks"} on this board</span>
          <span
            className={`kanban-connection kanban-connection-${connectionState}`}
            aria-live="polite"
          >
            {connectionLabels[connectionState]}
          </span>
        </div>
      </div>

      {membersOpen && (
        <BoardMembers
          boardId={board.id}
          role={board.role}
          currentUserId={currentUserId}
          onClose={() => setMembersOpen(false)}
        />
      )}

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {total > tasks.length && (
        <div className="kanban-limit-notice" role="status">
          Showing the first {tasks.length} of {total} tasks.
        </div>
      )}

      <div className="kanban-columns">
        {columns.map((column) => {
          const columnTasks = tasks
            .filter((task) => task.status === column.status)
            .sort((a, b) => a.position - b.position || a.id - b.id);

          return (
            <section
              className={`kanban-column kanban-column-${column.status}`}
              key={column.status}
              onDragOver={canEdit ? (event) => event.preventDefault() : undefined}
              onDrop={canEdit ? (event) => handleDrop(event, column.status) : undefined}
              aria-label={`${column.title} tasks`}
            >
              <header className="kanban-column-header">
                <div className="kanban-column-title-wrap">
                  <span className="kanban-status-indicator"><StatusIcon status={column.status} /></span>
                  <h2>{column.title}</h2>
                  <span className="kanban-column-count">
                    {columnTasks.length}
                  </span>
                </div>
                <p>{column.description}</p>
              </header>

              <div className="kanban-column-body">
                {columnTasks.map((task) => {
                  const isMoving = movingTaskIds.includes(task.id);

                  return (
                    <article
                      className={`kanban-task-card${draggedTaskId === task.id ? " is-dragging" : ""}${isMoving ? " is-moving" : ""}`}
                      key={task.id}
                      draggable={canEdit && !isMoving}
                      onDragStart={(event) => {
                        event.dataTransfer.effectAllowed = "move";
                        event.dataTransfer.setData(
                          "text/plain",
                          String(task.id),
                        );
                        setDraggedTaskId(task.id);
                      }}
                      onDragOver={canEdit ? (event) => event.preventDefault() : undefined}
                      onDrop={
                        canEdit
                          ? (event) => void handleDrop(event, column.status, task.id)
                          : undefined
                      }
                      onDragEnd={() => setDraggedTaskId(null)}
                    >
                      <div className="kanban-task-card-top">
                        <span className="kanban-task-id">TASK-{task.id}</span>
                        {isMoving && (
                          <span className="kanban-task-saving">Saving…</span>
                        )}
                      </div>

                      <h3>{task.name}</h3>

                      {task.description && (
                        <p className="kanban-task-description">
                          {task.description}
                        </p>
                      )}

                      {task.tags.length > 0 && (
                        <div className="kanban-task-tags">
                          {task.tags.map((tag) => (
                            <span className="kanban-task-tag" key={tag}>
                              {tag}
                            </span>
                          ))}
                        </div>
                      )}

                      <footer className="kanban-task-card-footer">
                        <span>{formatDate(task.created_at)}</span>
                        {canEdit && (
                          <span
                            className="kanban-drag-hint"
                            aria-label="Drag to move task"
                          >
                            <GripIcon />
                          </span>
                        )}
                      </footer>
                    </article>
                  );
                })}

                {columnTasks.length === 0 && (
                  <div className="kanban-empty-column">
                    <span className="kanban-empty-icon"><AddIcon /></span>
                    <p>{canEdit ? "Drop tasks here" : "No tasks"}</p>
                  </div>
                )}
              </div>
            </section>
          );
        })}
      </div>
    </section>
  );
}
