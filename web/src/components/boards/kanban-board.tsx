"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";

type TaskStatus =
  | "pending"
  | "processing"
  | "completed"
  | "failed"
  | "rejected";

type TaskItem = {
  id: number;
  name: string;
  description: string;
  status: TaskStatus;
  position: number;
  created_at: string;
  tags: string[];
};

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  created_at: string;
  updated_at: string;
  task_count: number;
};

type KanbanBoardProps = {
  board: BoardItem;
  initialTasks: TaskItem[];
  total: number;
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
  total,
}: KanbanBoardProps) {
  const router = useRouter();
  const [tasks, setTasks] = useState(initialTasks);
  const [draggedTaskId, setDraggedTaskId] = useState<number | null>(null);
  const [movingTaskIds, setMovingTaskIds] = useState<number[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setTasks(initialTasks);
  }, [initialTasks]);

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
      !Number.isInteger(taskId) ||
      taskId <= 0 ||
      !task ||
      movingTaskIds.includes(taskId)
    ) {
      setDraggedTaskId(null);
      return;
    }

    if (total > 100 || tasks.length !== total) {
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
      if (task.status !== status) {
        const statusResponse = await fetch(`/api/tasks/${taskId}/status`, {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ status }),
        });

        if (statusResponse.status === 401) {
          router.push("/login");
          return;
        }

        if (!statusResponse.ok) {
          const data = (await statusResponse.json().catch(() => null)) as
            | { error?: string }
            | null;

          throw new Error(data?.error || "Unable to update task status");
        }
      }

      const orderResponse = await fetch(
        `/api/boards/${board.id}/tasks/order`,
        {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            status,
            task_ids: orderedIds,
          }),
        },
      );

      if (orderResponse.status === 401) {
        router.push("/login");
        return;
      }

      if (!orderResponse.ok) {
        const data = (await orderResponse.json().catch(() => null)) as
          | { error?: string }
          | null;

        throw new Error(data?.error || "Unable to save task order");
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
          </div>

          <p className="kanban-subtitle">
            Organize tasks and move work through each stage.
          </p>
        </div>

        <div className="kanban-heading-count">
          <strong>{total}</strong>
          <span>{total === 1 ? "task" : "tasks"} on this board</span>
        </div>
      </div>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {total > initialTasks.length && (
        <div className="kanban-limit-notice" role="status">
          Showing the first {initialTasks.length} of {total} tasks.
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
              onDragOver={(event) => event.preventDefault()}
              onDrop={(event) => handleDrop(event, column.status)}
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
                      draggable={!isMoving}
                      onDragStart={(event) => {
                        event.dataTransfer.effectAllowed = "move";
                        event.dataTransfer.setData(
                          "text/plain",
                          String(task.id),
                        );
                        setDraggedTaskId(task.id);
                      }}
                      onDragOver={(event) => event.preventDefault()}
                      onDrop={(event) =>
                        void handleDrop(event, column.status, task.id)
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
                        <span
                          className="kanban-drag-hint"
                          aria-label="Drag to move task"
                        >
                          <GripIcon />
                        </span>
                      </footer>
                    </article>
                  );
                })}

                {columnTasks.length === 0 && (
                  <div className="kanban-empty-column">
                    <span className="kanban-empty-icon"><AddIcon /></span>
                    <p>Drop tasks here</p>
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
