"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  BOARD_TASK_CAP,
  useBoardLiveUpdates,
  type BoardStatus,
  type BoardTask as TaskItem,
  type ConnectionState,
} from "@/components/boards/use-board-live-updates";
import BoardMembers, {
  roleLabels,
  type BoardRole,
} from "@/components/boards/board-members";
import BoardWorkflow from "@/components/boards/board-workflow";
import BoardLabels from "@/components/boards/board-labels";
import { LabelChip, useBoardLabels } from "@/components/tasks/labels";
import TaskModal from "@/components/tasks/task-modal";
import { DueDateBadge } from "@/components/tasks/due-date";
import { PriorityIcon, descriptionText } from "@/components/tasks/priority";
import { AssigneeAvatar } from "@/components/tasks/assignee";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faChevronLeft,
  faChevronRight,
  faComment,
  faPlus,
} from "@fortawesome/free-solid-svg-icons";
import { readError } from "@/lib/api-error";

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  role: BoardRole;
  created_at: string;
  updated_at: string;
  task_count: number;
};

// useColumnScroller scrolls the column strip one column at a time and tells
// which directions are still open.
function useColumnScroller(columnCount: number) {
  const ref = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState({ overflow: false, start: true, end: true });

  useEffect(() => {
    const strip = ref.current;
    if (!strip) return;
    const update = () => {
      const max = strip.scrollWidth - strip.clientWidth;
      setEdges({
        overflow: max > 1,
        start: strip.scrollLeft <= 1,
        end: strip.scrollLeft >= max - 1,
      });
    };
    // The observer also reports the first size, so no initial call is needed.
    const observer = new ResizeObserver(update);
    observer.observe(strip);
    strip.addEventListener("scroll", update, { passive: true });
    return () => {
      observer.disconnect();
      strip.removeEventListener("scroll", update);
    };
  }, [columnCount]);

  const scroll = useCallback((direction: -1 | 1) => {
    const strip = ref.current;
    const column = strip?.firstElementChild as HTMLElement | null;
    if (!strip || !column) return;
    // One step is a column plus the gap; land on a column edge even after
    // a free scroll with the trackpad.
    const step = column.offsetWidth + parseFloat(getComputedStyle(strip).columnGap || "0");
    const current = Math.round(strip.scrollLeft / step);
    strip.scrollTo({ left: (current + direction) * step, behavior: "smooth" });
  }, []);

  return { ref, edges, scroll };
}

type KanbanBoardProps = {
  board: BoardItem;
  initialStatuses: BoardStatus[];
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

function BackIcon() {
  return (
    <svg viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M12.5 4.5 7 10l5.5 5.5M7.5 10H17" />
    </svg>
  );
}

// StatusIcon marks a column; its color comes from --status-color.
function StatusIcon() {
  return (
    <svg viewBox="0 0 20 20" aria-hidden="true">
      <circle cx="10" cy="10" r="4.5" fill="currentColor" stroke="none" />
    </svg>
  );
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

// How long a move that hit a conflict waits for the teammate's events
// before it is retried.
const MOVE_RETRY_DELAY_MS = 300;

// destinationOrder returns the order of the destination column with the
// task dropped before targetTaskId (or at the end), or null when the target
// task is not in the column or the drop changes nothing.
function destinationOrder(
  tasks: TaskItem[],
  taskId: number,
  statusId: number,
  targetTaskId?: number,
): number[] | null {
  const byPosition = (a: TaskItem, b: TaskItem) =>
    a.position - b.position || a.id - b.id;
  const column = tasks.filter((item) => item.status_id === statusId).sort(byPosition);
  const orderedIds = column.filter((item) => item.id !== taskId).map((item) => item.id);
  const insertIndex =
    targetTaskId === undefined ? orderedIds.length : orderedIds.indexOf(targetTaskId);

  if (insertIndex === -1) {
    return null;
  }
  orderedIds.splice(insertIndex, 0, taskId);

  const unchanged =
    column.length === orderedIds.length &&
    column.every((item, index) => item.id === orderedIds[index]);
  return unchanged ? null : orderedIds;
}

export default function KanbanBoard({
  board,
  initialStatuses,
  initialTasks,
  total: initialTotal,
  wsUrl,
  currentUserId,
}: KanbanBoardProps) {
  const router = useRouter();
  // Viewers see the board live but cannot change it; the API enforces the
  // same rule.
  const canEdit = board.role !== "viewer";
  // Only the owner (and admins) shape the workflow; the API enforces it.
  const canManageWorkflow = board.role === "owner" || board.role === "admin";
  const [panel, setPanel] = useState<"members" | "workflow" | "labels" | null>(null);
  // The task popup: a new task (in a chosen column) or an existing task.
  const [modal, setModal] = useState<
    { kind: "create"; statusId?: number } | { kind: "edit"; taskId: number } | null
  >(null);
  const [statuses, setStatuses] = useState(initialStatuses);
  const {
    ref: columnsRef,
    edges: columnEdges,
    scroll: scrollColumns,
  } = useColumnScroller(statuses.length);
  // Quick filter: show only tasks assigned to the current user.
  const [onlyMine, setOnlyMine] = useState(false);
  // Quick filter: show only tasks with this label; null shows all.
  const [labelFilter, setLabelFilter] = useState<number | null>(null);
  const { labels: boardLabels } = useBoardLabels(board.id);
  // A deleted label stops filtering.
  const activeLabelFilter =
    labelFilter !== null && boardLabels?.some((label) => label.id === labelFilter)
      ? labelFilter
      : null;
  const [tasks, setTasks] = useState(initialTasks);
  // The latest tasks, for a move that retries after a conflict: the drop
  // handler's own tasks are those of the render it started in.
  const tasksRef = useRef(tasks);
  useEffect(() => {
    tasksRef.current = tasks;
  }, [tasks]);
  const [total, setTotal] = useState(initialTotal);
  const [draggedTaskId, setDraggedTaskId] = useState<number | null>(null);
  const [movingTaskIds, setMovingTaskIds] = useState<number[]>([]);
  const [error, setError] = useState<string | null>(null);
  // The board's name, kept current when the owner renames it.
  const [boardName, setBoardName] = useState(board.name);
  const [deleted, setDeleted] = useState(false);

  // Take fresh server data after router.refresh() without an extra render
  // pass: https://react.dev/learn/you-might-not-need-an-effect
  const [serverData, setServerData] = useState({
    initialStatuses,
    initialTasks,
    initialTotal,
  });
  if (
    serverData.initialStatuses !== initialStatuses ||
    serverData.initialTasks !== initialTasks ||
    serverData.initialTotal !== initialTotal
  ) {
    setServerData({ initialStatuses, initialTasks, initialTotal });
    setStatuses(initialStatuses);
    setTasks(initialTasks);
    setTotal(initialTotal);
  }

  const redirectToLogin = useCallback(() => router.replace("/login"), [router]);
  const { connectionState, resync, removeTask } = useBoardLiveUpdates({
    boardId: board.id,
    wsUrl,
    tasks,
    statuses,
    setTasks,
    setTotal,
    setStatuses,
    onUnauthorized: redirectToLogin,
    onBoardRenamed: setBoardName,
    onBoardDeleted: () => setDeleted(true),
  });

  // The task open in the popup; the popup closes if the task disappears.
  const editingTask =
    modal?.kind === "edit"
      ? tasks.find((task) => task.id === modal.taskId)
      : undefined;

  const columns = [...statuses].sort(
    (a, b) => a.position - b.position || a.id - b.id,
  );

  async function handleDrop(
    event: React.DragEvent<HTMLElement>,
    status: BoardStatus,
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

    if (total > BOARD_TASK_CAP || tasks.length !== total) {
      setError(
        `Reordering is unavailable because this board has more than ${BOARD_TASK_CAP} tasks or not all tasks are loaded.`,
      );
      setDraggedTaskId(null);
      return;
    }

    if (targetTaskId === taskId) {
      setDraggedTaskId(null);
      return;
    }

    const firstOrder = destinationOrder(tasks, taskId, status.id, targetTaskId);
    if (firstOrder === null) {
      setDraggedTaskId(null);
      return;
    }

    setError(null);
    setMovingTaskIds((current) => [...current, taskId]);

    try {
      // One request moves the task and saves the destination order
      // atomically: the server applies both or neither.
      const sendMove = (orderedIds: number[]) =>
        fetch(`/api/boards/${board.id}/tasks/${taskId}/move`, {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ status_id: status.id, task_ids: orderedIds }),
        });

      let orderedIds = firstOrder;
      let moveResponse = await sendMove(orderedIds);

      if (moveResponse.status === 409) {
        // A teammate changed the column first, and their event is usually
        // already on its way: wait for it, then retry once from the updated
        // board instead of reloading the whole board.
        await new Promise((resolve) => setTimeout(resolve, MOVE_RETRY_DELAY_MS));
        const retryOrder = destinationOrder(
          tasksRef.current,
          taskId,
          status.id,
          targetTaskId,
        );
        if (retryOrder === null) {
          // The drop target is gone or the task is already in place.
          return;
        }
        orderedIds = retryOrder;
        moveResponse = await sendMove(orderedIds);
      }

      if (moveResponse.status === 401) {
        router.push("/login");
        return;
      }

      if (moveResponse.status === 409 || moveResponse.status === 404) {
        throw new Error(
          "The board was changed elsewhere. It has been reloaded; try the move again.",
        );
      }

      if (moveResponse.status === 429) {
        setError("Too many changes at once. Wait a moment and try again.");
        return;
      }

      if (!moveResponse.ok) {
        throw new Error(await readError(moveResponse, "Unable to move task"));
      }

      setTasks((current) =>
        current.map((item) => {
          const position = orderedIds.indexOf(item.id);

          if (position === -1) {
            return item;
          }

          return {
            ...item,
            status_id: status.id,
            status: { id: status.id, name: status.name, color: status.color },
            position,
          };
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

  if (deleted) {
    return (
      <section className="kanban-page">
        <div className="boards-empty" role="status">
          <h2>This board was deleted</h2>
          <p>
            &ldquo;{boardName}&rdquo; and its tasks were deleted by the board owner or an
            administrator.
          </p>
          <Link href="/boards" className="kanban-back-link">
            <BackIcon /> All boards
          </Link>
        </div>
      </section>
    );
  }

  return (
    <section className="kanban-page">
      <div className="kanban-heading">
        <div>
          <Link href="/boards" className="kanban-back-link">
            <BackIcon /> All boards
          </Link>

          <div className="kanban-title-row">
            <h1>{boardName}</h1>
            {board.is_default && (
              <span className="kanban-default-badge">Default board</span>
            )}
            <span className={`board-role-badge board-role-${board.role}`}>
              {canEdit ? roleLabels[board.role] : "View only"}
            </span>
            <button
              type="button"
              className="board-members-toggle"
              onClick={() =>
                setPanel((open) => (open === "members" ? null : "members"))
              }
              aria-expanded={panel === "members"}
            >
              Members
            </button>
            {canManageWorkflow && (
              <button
                type="button"
                className="board-members-toggle"
                onClick={() =>
                  setPanel((open) => (open === "workflow" ? null : "workflow"))
                }
                aria-expanded={panel === "workflow"}
              >
                Workflow
              </button>
            )}
            {canEdit && (
              <button
                type="button"
                className="board-members-toggle"
                onClick={() =>
                  setPanel((open) => (open === "labels" ? null : "labels"))
                }
                aria-expanded={panel === "labels"}
              >
                Labels
              </button>
            )}
            {canEdit && (
              <button
                type="button"
                className="kanban-create-button"
                onClick={() => setModal({ kind: "create" })}
              >
                <FontAwesomeIcon icon={faPlus} /> Create task
              </button>
            )}
          </div>

          <p className="kanban-subtitle">
            Organize tasks and move work through each stage.
          </p>

          <div className="kanban-filters">
            <button
              type="button"
              className={`kanban-filter${onlyMine ? " is-active" : ""}`}
              onClick={() => setOnlyMine((value) => !value)}
              aria-pressed={onlyMine}
            >
              Only my tasks
            </button>
            {boardLabels && boardLabels.length > 0 && (
              <select
                className={`kanban-filter kanban-label-filter${activeLabelFilter !== null ? " is-active" : ""}`}
                value={activeLabelFilter ?? ""}
                onChange={(event) =>
                  setLabelFilter(event.target.value === "" ? null : Number(event.target.value))
                }
                aria-label="Filter by label"
              >
                <option value="">All labels</option>
                {boardLabels.map((label) => (
                  <option key={label.id} value={label.id}>
                    {label.name}
                  </option>
                ))}
              </select>
            )}
          </div>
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

      {panel === "members" && (
        <BoardMembers
          boardId={board.id}
          role={board.role}
          currentUserId={currentUserId}
          onClose={() => setPanel(null)}
        />
      )}

      {panel === "labels" && canEdit && (
        <BoardLabels
          boardId={board.id}
          labels={boardLabels}
          onClose={() => setPanel(null)}
        />
      )}

      {panel === "workflow" && canManageWorkflow && (
        <BoardWorkflow
          boardId={board.id}
          statuses={statuses}
          onChanged={resync}
          onClose={() => setPanel(null)}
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

      {columnEdges.overflow && (
        <div className="kanban-scroll-controls">
          <button
            type="button"
            onClick={() => scrollColumns(-1)}
            disabled={columnEdges.start}
            aria-label="Scroll columns left"
            title="Previous column"
          >
            <FontAwesomeIcon icon={faChevronLeft} />
          </button>
          <button
            type="button"
            onClick={() => scrollColumns(1)}
            disabled={columnEdges.end}
            aria-label="Scroll columns right"
            title="Next column"
          >
            <FontAwesomeIcon icon={faChevronRight} />
          </button>
        </div>
      )}

      <div className="kanban-columns" ref={columnsRef}>
        {columns.map((column) => {
          // Tasks in the final column are done: never shown as overdue.
          const doneColumn = column.is_final;
          const columnTasks = tasks
            .filter((task) => task.status_id === column.id)
            .filter((task) => !onlyMine || task.assignee?.id === currentUserId)
            .filter(
              (task) =>
                activeLabelFilter === null ||
                task.labels.some((label) => label.id === activeLabelFilter),
            )
            .sort((a, b) => a.position - b.position || a.id - b.id);

          return (
            <section
              className="kanban-column"
              key={column.id}
              style={{ "--status-color": column.color } as React.CSSProperties}
              onDragOver={canEdit ? (event) => event.preventDefault() : undefined}
              onDrop={canEdit ? (event) => handleDrop(event, column) : undefined}
              aria-label={`${column.name} tasks`}
            >
              <header className="kanban-column-header">
                <div className="kanban-column-title-wrap">
                  <span className="kanban-status-indicator"><StatusIcon /></span>
                  <h2>{column.name}</h2>
                  <span className="kanban-column-count">
                    {columnTasks.length}
                  </span>
                  {canEdit && (
                    <button
                      type="button"
                      className="kanban-column-add"
                      onClick={() => setModal({ kind: "create", statusId: column.id })}
                      aria-label={`Create task in ${column.name}`}
                      title={`Create task in ${column.name}`}
                    >
                      <FontAwesomeIcon icon={faPlus} />
                    </button>
                  )}
                </div>
                {column.is_initial && <p>New tasks start here</p>}
                {column.is_final && <p>Tasks here are done</p>}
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
                          ? (event) => void handleDrop(event, column, task.id)
                          : undefined
                      }
                      onDragEnd={() => setDraggedTaskId(null)}
                      onClick={() => setModal({ kind: "edit", taskId: task.id })}
                      onKeyDown={(event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          setModal({ kind: "edit", taskId: task.id });
                        }
                      }}
                      role="button"
                      tabIndex={0}
                      aria-label={`Open TASK-${task.id}: ${task.name}`}
                    >
                      <div className="kanban-task-card-top">
                        <span className="kanban-task-id">TASK-{task.id}</span>
                        <PriorityIcon priority={task.priority} />
                        {isMoving && (
                          <span className="kanban-task-saving">Saving…</span>
                        )}
                      </div>

                      <h3>{task.name}</h3>

                      {task.description && (
                        <p className="kanban-task-description">
                          {descriptionText(task.description)}
                        </p>
                      )}

                      {task.labels.length > 0 && (
                        <div className="kanban-task-labels">
                          {task.labels.map((label) => (
                            <LabelChip key={label.id} label={label} />
                          ))}
                        </div>
                      )}

                      <footer className="kanban-task-card-footer">
                        <span>{formatDate(task.created_at)}</span>
                        {task.due_date && (
                          <DueDateBadge dueDate={task.due_date} done={doneColumn} />
                        )}
                        {task.comment_count > 0 && (
                          <span
                            className="kanban-task-comments"
                            title={`${task.comment_count} comment${task.comment_count === 1 ? "" : "s"}`}
                          >
                            <FontAwesomeIcon icon={faComment} />
                            {task.comment_count}
                          </span>
                        )}
                        {task.assignee && (
                          <AssigneeAvatar assignee={task.assignee} size={22} />
                        )}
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

      {modal?.kind === "create" && (
        <TaskModal
          boardId={board.id}
          statuses={columns}
          initialStatusId={
            modal.statusId ?? columns.find((column) => column.is_initial)?.id
          }
          currentUserId={currentUserId}
          onSaved={resync}
          onClose={() => setModal(null)}
        />
      )}

      {editingTask && (
        <TaskModal
          key={editingTask.id}
          boardId={board.id}
          task={editingTask}
          readOnly={!canEdit}
          canModerate={canManageWorkflow}
          currentUserId={currentUserId}
          onSaved={resync}
          // A task archived from the popup leaves the board at once; its
          // live event finds it gone and does not count it again.
          onArchived={canEdit ? removeTask : undefined}
          onClose={() => setModal(null)}
        />
      )}
    </section>
  );
}
