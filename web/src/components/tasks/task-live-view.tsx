"use client";

import { Fragment, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faPlus } from "@fortawesome/free-solid-svg-icons";
import TaskModal from "@/components/tasks/task-modal";
import { DueDateBadge, formatDueDate } from "@/components/tasks/due-date";
import {
  announceLabelsChanged,
  isLabelList,
  LabelChip,
  type TaskLabel,
} from "@/components/tasks/labels";
import {
  PriorityIcon,
  descriptionText,
  isPriority,
  type TaskPriority,
} from "@/components/tasks/priority";
import {
  AssigneeAvatar,
  assigneeLabel,
} from "@/components/tasks/assignee";
import {
  announceCommentsChanged,
  isAssignee,
  isDueDate,
  type BoardTask,
  type ConnectionState,
  type TaskAssignee,
} from "@/components/boards/use-board-live-updates";

// The task list shows tasks across columns, so it has no column position.
type TaskItem = Omit<BoardTask, "position">;

type TaskListResponse = {
  items: TaskItem[];
  total: number;
  limit: number;
  offset: number;
};

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  // The user's role on the board: owner, editor, viewer or admin.
  role: string;
  created_at: string;
  updated_at: string;
};

type TaskActivity = {
  id: number;
  task_id: number;
  actor_id: string | null;
  action: "created" | "updated" | "moved" | "archived" | "restored" | "deleted";
  details: Record<string, unknown>;
  created_at: string;
};

type TaskActivityListResponse = {
  items: TaskActivity[];
  total: number;
  limit: number;
  offset: number;
};

const ACTIVITY_PAGE_SIZE = 10;

function activityDescription(activity: TaskActivity): string {
  const details = activity.details;
  const value = (key: string): string =>
    typeof details[key] === "string" ? details[key] as string : "";

  switch (activity.action) {
    case "created":
      return `Created task "${value("name")}".`;
    case "updated": {
      const changes: string[] = [];

      for (const field of ["name", "description", "priority", "assignee", "due_date", "labels"]) {
        const change = details[field];

        if (typeof change !== "object" || change === null) continue;

        const values = change as Record<string, unknown>;
        const oldValue = typeof values.old === "string" ? values.old : "";
        const newValue = typeof values.new === "string" ? values.new : "";

        if (oldValue !== newValue) {
          changes.push(
            field === "name"
              ? `Name: "${oldValue}" → "${newValue}"`
              : field === "priority"
                ? `Priority: ${oldValue} → ${newValue}`
                : field === "assignee"
                  ? `Assignee: ${oldValue || "Unassigned"} → ${newValue || "Unassigned"}`
                  : field === "due_date"
                    ? `Due date: ${oldValue ? formatDueDate(oldValue, true) : "None"} → ${newValue ? formatDueDate(newValue, true) : "None"}`
                    : field === "labels"
                      ? `Labels: ${oldValue || "None"} → ${newValue || "None"}`
                      : "Description updated",
          );
        }
      }

      const reason =
        value("reason") === "member_removed"
          ? " (member left the board)"
          : value("reason") === "member_became_viewer"
            ? " (member became a viewer)"
            : "";
      return changes.length > 0 ? changes.join(" · ") + reason : "Task updated.";
    }
    case "moved":
      if (value("reason") === "workflow_migrated") {
        return `Moved: ${value("old_status")} → ${value("new_status")} (board workflow updated).`;
      }
      if (value("reason") === "status_deleted") {
        return `Moved: ${value("old_status")} → ${value("new_status")} (column "${value("old_status")}" was deleted).`;
      }
      return details.old_status_id === details.new_status_id
        ? `Reordered within ${value("new_status")}.`
        : `Moved: ${value("old_status")} → ${value("new_status")}.`;
    case "archived":
      return value("status")
        ? `Archived from ${value("status")}.`
        : "Archived.";
    case "restored":
      return value("status")
        ? `Restored to ${value("status")}.`
        : "Restored.";
    case "deleted":
      return `Deleted task "${value("name")}".`;
  }
}

const activityLabels: Record<TaskActivity["action"], string> = {
  created: "Created",
  updated: "Updated",
  moved: "Moved",
  archived: "Archived",
  restored: "Restored",
  deleted: "Deleted",
};

type TaskMovedEvent = {
  event_id: number;
  event_type: "task.moved";
  payload: {
    id: number;
    user_id: string | null;
    board_id: number;
    old_status_id: number;
    new_status_id: number;
    task_ids: number[];
  };
};

// WorkflowChangedEvent reports a change to a board's columns; it concerns
// the board, not one task.
type WorkflowChangedEvent = {
  event_id: number;
  event_type: "board.workflow_changed";
  payload: {
    board_id: number;
  };
};

type TaskCreatedEvent = {
  event_id: number;
  event_type: "task.created";
  payload: TaskItem & {
    user_id: string | null;
  };
};

type TaskUpdatedEvent = {
  event_id: number;
  event_type: "task.updated";
  payload: {
    id: number;
    user_id: string | null;
    name: string;
    description: string;
    priority: TaskPriority;
    assignee: TaskAssignee | null;
    due_date: string | null;
    labels: TaskLabel[];
  };
};

type TaskCommentsChangedEvent = {
  event_id: number;
  event_type: "task.comments_changed";
  payload: {
    id: number;
    comment_count: number;
  };
};

type TaskDeletedEvent = {
  event_id: number;
  event_type: "task.deleted";
  payload: {
    id: number;
    user_id: string | null;
  };
};

type TaskArchivedEvent = {
  event_id: number;
  event_type: "task.archived";
  payload: {
    id: number;
    board_id: number;
  };
};

type TaskRestoredEvent = {
  event_id: number;
  event_type: "task.restored";
  payload: {
    id: number;
    board_id: number;
  };
};

type TaskEvent =
  | TaskMovedEvent
  | TaskCreatedEvent
  | TaskUpdatedEvent
  | TaskCommentsChangedEvent
  | TaskDeletedEvent
  | TaskArchivedEvent
  | TaskRestoredEvent;

const TASKS_PAGE_SIZE = 20;

function isPositiveInteger(value: unknown): value is number {
  return Number.isSafeInteger(value) && (value as number) > 0;
}

type BoardChangeEvent =
  | {
      event_id: number;
      event_type: "board.updated";
      payload: { board_id: number; name: string };
    }
  | {
      event_id: number;
      event_type: "board.deleted";
      payload: { board_id: number };
    };

function isBoardChangeEvent(value: unknown): value is BoardChangeEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as {
    event_id?: unknown;
    event_type?: unknown;
    payload?: Record<string, unknown> | null;
  };
  const payload = event.payload;
  if (
    !isPositiveInteger(event.event_id) ||
    typeof payload !== "object" ||
    payload === null ||
    !isPositiveInteger(payload.board_id)
  ) {
    return false;
  }
  return (
    event.event_type === "board.deleted" ||
    (event.event_type === "board.updated" &&
      typeof payload.name === "string" &&
      payload.name.trim() !== "")
  );
}

type LabelsChangedEvent = {
  event_id: number;
  event_type: "board.labels_changed";
  payload: { board_id: number };
};

function isLabelsChangedEvent(value: unknown): value is LabelsChangedEvent {
  if (typeof value !== "object" || value === null) return false;
  const event = value as Partial<LabelsChangedEvent>;
  return (
    isPositiveInteger(event.event_id) &&
    event.event_type === "board.labels_changed" &&
    typeof event.payload === "object" &&
    event.payload !== null &&
    isPositiveInteger(event.payload.board_id)
  );
}

function isWorkflowChangedEvent(value: unknown): value is WorkflowChangedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<WorkflowChangedEvent>;
  return (
    isPositiveInteger(event.event_id) &&
    event.event_type === "board.workflow_changed" &&
    typeof event.payload === "object" &&
    event.payload !== null &&
    isPositiveInteger(event.payload.board_id)
  );
}

function isTaskMovedEvent(value: unknown): value is TaskMovedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<TaskMovedEvent>;
  const payload = event.payload;

  return (
    Number.isSafeInteger(event.event_id) &&
    (event.event_id ?? 0) > 0 &&
    event.event_type === "task.moved" &&
    typeof payload === "object" &&
    payload !== null &&
    Number.isSafeInteger(payload.id) &&
    (payload.id ?? 0) > 0 &&
    Number.isSafeInteger(payload.board_id) &&
    (payload.board_id ?? 0) > 0 &&
    isPositiveInteger(payload.old_status_id) &&
    isPositiveInteger(payload.new_status_id) &&
    Array.isArray(payload.task_ids) &&
    payload.task_ids.every((id) => Number.isSafeInteger(id) && id > 0)
  );
}

function isTaskCreatedEvent(value: unknown): value is TaskCreatedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<TaskCreatedEvent>;
  const payload = event.payload;

  return (
    Number.isSafeInteger(event.event_id) &&
    (event.event_id ?? 0) > 0 &&
    event.event_type === "task.created" &&
    typeof payload === "object" &&
    payload !== null &&
    Number.isSafeInteger(payload.id) &&
    (payload.id ?? 0) > 0 &&
    (payload.user_id === null || typeof payload.user_id === "string") &&
    typeof payload.name === "string" &&
    payload.name.trim().length > 0 &&
    typeof payload.description === "string" &&
    isPositiveInteger(payload.status_id) &&
    typeof payload.status === "object" &&
    payload.status !== null &&
    typeof payload.status.name === "string" &&
    typeof payload.created_at === "string" &&
    Number.isFinite(Date.parse(payload.created_at)) &&
    isLabelList(payload.labels)
  );
}

function isTaskUpdatedEvent(value: unknown): value is TaskUpdatedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<TaskUpdatedEvent>;
  const payload = event.payload;

  return (
    Number.isSafeInteger(event.event_id) &&
    (event.event_id ?? 0) > 0 &&
    event.event_type === "task.updated" &&
    typeof payload === "object" &&
    payload !== null &&
    Number.isSafeInteger(payload.id) &&
    (payload.id ?? 0) > 0 &&
    (payload.user_id === null || typeof payload.user_id === "string") &&
    typeof payload.name === "string" &&
    payload.name.trim().length > 0 &&
    typeof payload.description === "string" &&
    isPriority(payload.priority) &&
    isAssignee(payload.assignee) &&
    isDueDate(payload.due_date) &&
    isLabelList(payload.labels)
  );
}

function isTaskCommentsChangedEvent(value: unknown): value is TaskCommentsChangedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<TaskCommentsChangedEvent>;
  const payload = event.payload;

  return (
    isPositiveInteger(event.event_id) &&
    event.event_type === "task.comments_changed" &&
    typeof payload === "object" &&
    payload !== null &&
    isPositiveInteger(payload.id) &&
    Number.isSafeInteger(payload.comment_count) &&
    payload.comment_count >= 0
  );
}

function isTaskDeletedEvent(value: unknown): value is TaskDeletedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<TaskDeletedEvent>;
  const payload = event.payload;

  return (
    Number.isSafeInteger(event.event_id) &&
    (event.event_id ?? 0) > 0 &&
    event.event_type === "task.deleted" &&
    typeof payload === "object" &&
    payload !== null &&
    Number.isSafeInteger(payload.id) &&
    (payload.id ?? 0) > 0 &&
    (payload.user_id === null || typeof payload.user_id === "string")
  );
}

// isTaskArchiveEvent accepts task.archived and task.restored: both concern
// one task of one board, and the list reloads for either.
function isTaskArchiveEvent(
  value: unknown,
): value is TaskArchivedEvent | TaskRestoredEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as {
    event_id?: unknown;
    event_type?: unknown;
    payload?: Record<string, unknown> | null;
  };
  const payload = event.payload;

  return (
    isPositiveInteger(event.event_id) &&
    (event.event_type === "task.archived" || event.event_type === "task.restored") &&
    typeof payload === "object" &&
    payload !== null &&
    isPositiveInteger(payload.id) &&
    isPositiveInteger(payload.board_id) &&
    isPositiveInteger(payload.status_id)
  );
}

function isTaskEvent(value: unknown): value is TaskEvent {
  return (
    isTaskCreatedEvent(value) ||
    isTaskMovedEvent(value) ||
    isTaskUpdatedEvent(value) ||
    isTaskCommentsChangedEvent(value) ||
    isTaskDeletedEvent(value) ||
    isTaskArchiveEvent(value)
  );
}

function Icon({ name }: { name: "grid" | "clock" | "check" | "alert" | "list" }) {
  const paths = {
    list: "M9 6h11 M9 12h11 M9 18h11 M4 6h.01 M4 12h.01 M4 18h.01",
    grid: "M3 3h7v7H3z M14 3h7v7h-7z M14 14h7v7h-7z M3 14h7v7H3z",
    clock: "M12 8v4l3 2 M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0",
    check: "M20 6 9 17l-5-5",
    alert: "M12 9v4 M12 17h.01 M10.3 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.7 3.86a2 2 0 0 0-3.4 0z",
  };

  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}

export default function TaskLiveView({
  initialBoards,
  initialBoardId,
  initialTasks,
  initialTotal,
  currentUserId,
  wsUrl,
}: {
  initialBoards: BoardItem[];
  initialBoardId: number;
  initialTasks: TaskItem[];
  initialTotal: number;
  currentUserId: string;
  wsUrl: string;
}) {
  const router = useRouter();
  const [boards, setBoards] = useState(initialBoards);
  const [selectedBoardId, setSelectedBoardId] = useState(initialBoardId);
  const selectedRole = boards.find((board) => board.id === selectedBoardId)?.role;
  const [newBoardName, setNewBoardName] = useState("");
  const [boardError, setBoardError] = useState<string | null>(null);
  const [creatingBoard, setCreatingBoard] = useState(false);
  const [tasks, setTasks] = useState(initialTasks);
  const [total, setTotal] = useState(initialTotal);
  const [currentPage, setCurrentPage] = useState(1);
  const currentPageRef = useRef(1);
  const [connectionState, setConnectionState] = useState<ConnectionState>("connecting");
  // The task popup: a new task, or the ID of the task being edited.
  const [modal, setModal] = useState<
    { kind: "create" } | { kind: "edit"; taskId: number } | null
  >(null);
  const [busyTaskID, setBusyTaskID] = useState<number | null>(null);
  const [mutationError, setMutationError] = useState<string | null>(null);
  const [activityTaskID, setActivityTaskID] = useState<number | null>(null);
  const [activityItems, setActivityItems] = useState<TaskActivity[]>([]);
  const [activityTotal, setActivityTotal] = useState(0);
  const [activityLoading, setActivityLoading] = useState(false);
  const [activityError, setActivityError] = useState<string | null>(null);

  // Applies a rename or deletion of a board; set on every render so it sees
  // the current boards.
  const boardChangeRef = useRef<(event: BoardChangeEvent) => void>(() => {});
  useEffect(() => {
    boardChangeRef.current = (event) => {
      const boardId = event.payload.board_id;
      if (event.event_type === "board.updated") {
        const { name } = event.payload;
        setBoards((current) =>
          current.map((board) => (board.id === boardId ? { ...board, name } : board)),
        );
        return;
      }

      const remaining = boards.filter((board) => board.id !== boardId);
      setBoards(remaining);
      if (boardId === selectedBoardId) {
        const next = remaining.find((board) => board.is_default) ?? remaining[0];
        if (next) selectBoard(next.id);
        setBoardError("The selected board was deleted.");
      }
    };
  });

  function selectBoard(boardId: number) {
    if (boardId === selectedBoardId) return;

    setSelectedBoardId(boardId);
    currentPageRef.current = 1;
    setCurrentPage(1);
    setTasks([]);
    setTotal(0);
    setBoardError(null);
    setModal(null);
    setActivityTaskID(null);
    setActivityItems([]);
    setActivityTotal(0);
  }

  async function createBoard() {
    const name = newBoardName.trim();
    if (!name || creatingBoard) return;

    setCreatingBoard(true);
    setBoardError(null);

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
      selectBoard(board.id);
    } catch (error) {
      setBoardError(error instanceof Error ? error.message : "Unable to create board.");
    } finally {
      setCreatingBoard(false);
    }
  }

  async function loadTaskActivity(taskID: number) {
    setActivityTaskID(taskID);
    setActivityItems([]);
    setActivityTotal(0);
    setActivityError(null);
    setActivityLoading(true);

    try {
      const response = await fetch(
        `/api/tasks/${taskID}/activity?limit=${ACTIVITY_PAGE_SIZE}&offset=0`,
        { cache: "no-store" },
      );

      if (response.status === 401) {
        router.replace("/login");
        return;
      }

      if (!response.ok) {
        setActivityError(`Unable to load activity (${response.status}).`);
        return;
      }

      const data = (await response.json()) as TaskActivityListResponse;
      setActivityItems(data.items);
      setActivityTotal(data.total);
    } catch {
      setActivityError("Network error. Please try again.");
    } finally {
      setActivityLoading(false);
    }
  }

  function closeTaskActivity() {
    setActivityTaskID(null);
    setActivityItems([]);
    setActivityTotal(0);
    setActivityError(null);
    setActivityLoading(false);
  }

  function changePage(nextPage: number) {
    const totalPages = Math.max(1, Math.ceil(total / TASKS_PAGE_SIZE));
    const page = Math.min(Math.max(nextPage, 1), totalPages);

    if (page === currentPageRef.current) return;

    currentPageRef.current = page;
    setCurrentPage(page);
    window.dispatchEvent(new Event("tasks:refresh"));
  }

  function refreshTasks() {
    window.dispatchEvent(new Event("tasks:refresh"));
  }

  // The task open in the popup; the popup closes if the task leaves the
  // current page.
  const editingTask =
    modal?.kind === "edit"
      ? tasks.find((task) => task.id === modal.taskId)
      : undefined;

  // A task archived from the popup leaves the list at once; the reload
  // brings the new total, so its live event changes nothing more.
  function handleArchived(taskID: number) {
    setTasks((current) => current.filter((task) => task.id !== taskID));
    if (activityTaskID === taskID) closeTaskActivity();
    refreshTasks();
  }

  async function deleteTask(taskID: number) {
    if (!window.confirm("Are you sure you want to delete this task?")) return;

    setBusyTaskID(taskID);
    setMutationError(null);

    try {
      const response = await fetch(`/api/tasks/${taskID}`, {
        method: "DELETE",
      });

      if (response.status === 401) {
        router.replace("/login");
        return;
      }

      if (!response.ok) {
        setMutationError(
          response.status === 409
            ? "Unable to delete task due to a conflict."
            : response.status === 404
              ? "Task not found."
              : `Unable to delete task (${response.status}).`,
        );
        return;
      }

      if (modal?.kind === "edit" && modal.taskId === taskID) setModal(null);
      window.dispatchEvent(new Event("tasks:refresh"));
    } catch {
      setMutationError("Network error. Please try again.");
    } finally {
      setBusyTaskID(null);
    }
  }

  useEffect(() => {
    let active = true;
    let socket: WebSocket | null = null;
    let reconnectTimer: number | undefined;
    let reconnectAttempts = 0;
    let syncing = false;
    let refreshAfterSync = false;
    let bufferedEvents: TaskEvent[] = [];
    const processedEventIDs = new Set<number>();
    // The newest event applied to each task. The outbox publishes a task's
    // events in order, so an older one arriving later is out of date.
    const lastEventByTask = new Map<number, number>();
    // Comment events carry only the comment count, so they are ordered
    // among themselves, apart from the task's other events.
    const lastCommentEventByTask = new Map<number, number>();
    let knownTaskIDs = new Set<number>();
    let syncController: AbortController | null = null;

    function requestReconcile() {
      syncing = true;
      bufferedEvents = [];
      void reconcile();
    }

    function applyEvent(event: TaskEvent) {
      if (processedEventIDs.has(event.event_id)) return;

      const order =
        event.event_type === "task.comments_changed"
          ? lastCommentEventByTask
          : lastEventByTask;
      const lastEventID = order.get(event.payload.id);
      if (lastEventID !== undefined && event.event_id < lastEventID) return;

      processedEventIDs.add(event.event_id);
      order.set(event.payload.id, event.event_id);

      if (event.event_type === "task.comments_changed") {
        const { id, comment_count: commentCount } = event.payload;
        setTasks((current) =>
          current.map((task) =>
            task.id === id ? { ...task, comment_count: commentCount } : task,
          ),
        );
        announceCommentsChanged({ taskId: id, commentCount });
        return;
      }

      if (event.event_type === "task.created") {
        if (knownTaskIDs.has(event.payload.id)) return;

        knownTaskIDs.add(event.payload.id);

        if (syncing) {
          refreshAfterSync = true;
        } else {
          requestReconcile();
        }

        return;
      }

      if (event.event_type === "task.updated") {
        setTasks((current) =>
          current.map((task) =>
            task.id === event.payload.id
              ? {
                  ...task,
                  name: event.payload.name,
                  description: event.payload.description,
                  priority: event.payload.priority,
                  assignee: event.payload.assignee,
                  due_date: event.payload.due_date,
                  labels: event.payload.labels,
                }
              : task,
          ),
        );
        return;
      }

      // An archived task leaves the list like a deleted one, and a restored
      // task comes back like a new one; the reload brings the total.
      if (event.event_type === "task.archived") {
        if (event.payload.board_id !== selectedBoardId) return;
        knownTaskIDs.delete(event.payload.id);
        setTasks((current) => current.filter((task) => task.id !== event.payload.id));
        reloadTasks();
        return;
      }

      if (event.event_type === "task.restored") {
        if (event.payload.board_id !== selectedBoardId) return;
        reloadTasks();
        return;
      }

      if (event.event_type === "task.deleted") {
        knownTaskIDs.delete(event.payload.id);
        setTasks((current) => current.filter((task) => task.id !== event.payload.id));

        if (syncing) {
          refreshAfterSync = true;
        } else {
          requestReconcile();
        }

        return;
      }

      // task.moved carries only status IDs; reload to get the new column.
      if (knownTaskIDs.has(event.payload.id)) reloadTasks();
    }

    function reloadTasks() {
      if (syncing) {
        refreshAfterSync = true;
      } else {
        requestReconcile();
      }
    }

    async function reconcile() {
      syncController?.abort();
      syncController = new AbortController();

      try {
        const offset = (currentPageRef.current - 1) * TASKS_PAGE_SIZE;
        const response = await fetch(
          `/api/boards/${selectedBoardId}/tasks?limit=${TASKS_PAGE_SIZE}&offset=${offset}`,
          {
            cache: "no-store",
            signal: syncController.signal,
          },
        );

        if (response.status === 401) {
          router.replace("/login");
          return;
        }

        if (!response.ok) {
          throw new Error(`Task synchronization failed: ${response.status}`);
        }

        const data = (await response.json()) as TaskListResponse;

        if (!active || socket?.readyState !== WebSocket.OPEN) return;

        setTotal(data.total);
        const lastPage = Math.max(1, Math.ceil(data.total / TASKS_PAGE_SIZE));

        if (currentPageRef.current > lastPage) {
          currentPageRef.current = lastPage;
          setCurrentPage(lastPage);
          void reconcile();
          return;
        }

        setTasks(data.items);
        knownTaskIDs = new Set(data.items.map((task) => task.id));

        const eventsToApply = bufferedEvents;
        bufferedEvents = [];

        for (const event of eventsToApply) {
          applyEvent(event);
        }

        if (refreshAfterSync) {
          refreshAfterSync = false;
          void reconcile();
          return;
        }

        syncing = false;
        reconnectAttempts = 0;
        setConnectionState("connected");
      } catch (error) {
        if (error instanceof DOMException && error.name === "AbortError") return;

        if (active) {
          console.error("Unable to synchronize tasks after WebSocket connection", error);
          socket?.close();
        }
      }
    }

    const handleTasksRefresh = () => {
      if (socket?.readyState !== WebSocket.OPEN) return;

      requestReconcile();
    };

    window.addEventListener("tasks:refresh", handleTasksRefresh);

    function scheduleReconnect() {
      if (!active || reconnectTimer !== undefined) return;

      const delay = Math.min(1000 * 2 ** reconnectAttempts, 30000);
      const jitter = Math.floor(Math.random() * 500);
      reconnectAttempts += 1;

      reconnectTimer = window.setTimeout(() => {
        reconnectTimer = undefined;
        connect();
      }, delay + jitter);
    }

    function connect() {
      if (!active) return;

      setConnectionState("connecting");

      const currentSocket = new WebSocket(wsUrl);
      socket = currentSocket;

      currentSocket.onopen = () => {
        if (!active || socket !== currentSocket) {
          currentSocket.close();
          return;
        }

        syncing = true;
        bufferedEvents = [];
        setConnectionState("syncing");
        void reconcile();
      };

      currentSocket.onmessage = (message: MessageEvent<string>) => {
        let event: unknown;

        try {
          event = JSON.parse(message.data);
        } catch {
          return;
        }

        // Renamed, recolored or deleted columns change how the selected
        // board's tasks look: reload them.
        if (isWorkflowChangedEvent(event)) {
          if (event.payload.board_id === selectedBoardId) reloadTasks();
          return;
        }

        // Renamed, recolored or deleted labels change the task rows too.
        if (isLabelsChangedEvent(event)) {
          if (event.payload.board_id === selectedBoardId) {
            reloadTasks();
            announceLabelsChanged(selectedBoardId);
          }
          return;
        }

        if (isBoardChangeEvent(event)) {
          boardChangeRef.current(event);
          return;
        }

        if (!isTaskEvent(event)) return;

        if (syncing) {
          bufferedEvents.push(event);
        } else {
          applyEvent(event);
        }
      };

      currentSocket.onclose = () => {
        if (socket !== currentSocket) return;

        syncController?.abort();
        syncing = false;
        refreshAfterSync = false;
        bufferedEvents = [];
        setConnectionState("reconnecting");
        scheduleReconnect();
      };

      currentSocket.onerror = () => currentSocket.close();
    }

    connect();

    return () => {
      active = false;
      window.removeEventListener("tasks:refresh", handleTasksRefresh);
      syncController?.abort();

      if (reconnectTimer !== undefined) {
        window.clearTimeout(reconnectTimer);
      }

      socket?.close();
    };
  }, [router, wsUrl, selectedBoardId]);

  // Columns differ between boards, so the dashboard summarizes priorities.
  function countPriorities(...values: TaskPriority[]): number {
    return tasks.filter((task) => values.includes(task.priority)).length;
  }

  const stats = [
    {
      label: "Total tasks",
      value: String(total),
      note: "in your workspace",
      icon: "grid" as const,
      color: "blue",
    },
    {
      label: "High priority",
      value: String(countPriorities("highest", "high")),
      note: `of latest ${tasks.length} tasks`,
      icon: "alert" as const,
      color: "red",
    },
    {
      label: "Medium priority",
      value: String(countPriorities("medium")),
      note: `of latest ${tasks.length} tasks`,
      icon: "clock" as const,
      color: "orange",
    },
    {
      label: "Low priority",
      value: String(countPriorities("low", "lowest")),
      note: `of latest ${tasks.length} tasks`,
      icon: "list" as const,
      color: "green",
    },
  ];

  const connectionLabels: Record<ConnectionState, string> = {
    connecting: "Connecting…",
    connected: "Live updates connected",
    syncing: "Synchronizing tasks…",
    reconnecting: "Reconnecting…",
  };

  return (
    <>
      <section className="stats-grid" aria-label="Task statistics">
        {stats.map((stat) => (
          <article className="stat-card" key={stat.label}>
            <div className="stat-top">
              <span className="stat-label">{stat.label}</span>
              <span className={`stat-icon ${stat.color}`}><Icon name={stat.icon} /></span>
            </div>
            <div className="stat-value">{stat.value}</div>
            <div className="stat-footer"><span>{stat.note}</span></div>
          </article>
        ))}
      </section>

      <section className="panel tasks-panel" id="tasks">
        <div className="panel-heading tasks-heading">
          <div>
            <h2>Recent tasks</h2>
            <p>Latest {tasks.length} of {total} tasks</p>
            <p aria-live="polite">{connectionLabels[connectionState]}</p>
          </div>
          <div className="board-toolbar">
            <select
              className="board-select"
              value={selectedBoardId}
              onChange={(event) => selectBoard(Number(event.target.value))}
              aria-label="Select board"
            >
              {boards.map((board) => (
                <option key={board.id} value={board.id}>{board.name}</option>
              ))}
            </select>
            <form
              className="board-create-form"
              onSubmit={(event) => {
                event.preventDefault();
                void createBoard();
              }}
            >
              <input
                type="text"
                value={newBoardName}
                onChange={(event) => setNewBoardName(event.target.value)}
                placeholder="New board name"
                aria-label="New board name"
                maxLength={100}
              />
              <button type="submit" disabled={creatingBoard || !newBoardName.trim()}>
                {creatingBoard ? "Adding..." : "Add board"}
              </button>
            </form>
            {boardError && <p className="board-error" role="alert">{boardError}</p>}
          </div>
          <div className="task-create">
            <button
              className="primary-button"
              type="button"
              onClick={() => setModal({ kind: "create" })}
            >
              <FontAwesomeIcon icon={faPlus} /> Create task
            </button>
          </div>
        </div>

        {mutationError && (
          <p className="task-mutation-error" role="alert">{mutationError}</p>
        )}

        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>TASK</th>
                <th>LABELS</th>
                <th>STATUS</th>
                <th>ASSIGNEE</th>
                <th>DUE</th>
                <th>CREATED</th>
                <th>ACTIONS</th>
              </tr>
            </thead>
            <tbody>
              {tasks.length === 0 ? (
                <tr><td colSpan={7} className="empty-state">No tasks yet. Create your first task to see it here.</td></tr>
              ) : (
                tasks.map((task) => {
                  const isBusy = busyTaskID === task.id;

                  return (
                    <Fragment key={task.id}>
                    <tr>
                      <td>
                        <div className="task-name">
                          <div className="task-name-title">
                            <PriorityIcon priority={task.priority} />
                            {task.name}
                          </div>
                          <span>
                            #{task.id}
                            {task.comment_count > 0 &&
                              ` · ${task.comment_count} comment${task.comment_count === 1 ? "" : "s"}`}
                          </span>
                          {task.description && (
                            <p className="task-description">
                              {descriptionText(task.description)}
                            </p>
                          )}
                        </div>
                      </td>
                      <td>
                        <div className="task-tags">
                          {task.labels.length > 0
                            ? task.labels.map((label) => <LabelChip key={label.id} label={label} />)
                            : <span className="muted-text">—</span>}
                        </div>
                      </td>
                      <td>
                        <span
                          className="status"
                          style={{ "--status-color": task.status.color } as React.CSSProperties}
                        >
                          <i />{task.status.name}
                        </span>
                      </td>
                      <td>
                        {task.assignee ? (
                          <span className="assignee-cell">
                            <AssigneeAvatar assignee={task.assignee} size={22} />
                            {assigneeLabel(task.assignee)}
                          </span>
                        ) : (
                          <span className="muted-text">Unassigned</span>
                        )}
                      </td>
                      <td className="date-cell">
                        {task.due_date ? (
                          <DueDateBadge dueDate={task.due_date} done={false} withYear />
                        ) : (
                          <span className="muted-text">—</span>
                        )}
                      </td>
                      <td className="date-cell">
                        {new Intl.DateTimeFormat("en-US", { month: "short", day: "2-digit", year: "numeric" }).format(new Date(task.created_at))}
                      </td>
                      <td>
                        <div className="task-actions">
                          <button
                            type="button"
                            className="task-action-button secondary"
                            onClick={() =>
                              activityTaskID === task.id
                                ? closeTaskActivity()
                                : void loadTaskActivity(task.id)
                            }
                            aria-expanded={activityTaskID === task.id}
                            aria-controls={`task-activity-${task.id}`}
                            disabled={activityLoading && activityTaskID === task.id}
                          >
                            {activityTaskID === task.id ? "Hide activity" : "Activity"}
                          </button>
                          <button
                            type="button"
                            className="task-action-button"
                            onClick={() => setModal({ kind: "edit", taskId: task.id })}
                            disabled={busyTaskID !== null}
                          >
                            Edit
                          </button>
                          <button
                            type="button"
                            className="task-action-button danger"
                            onClick={() => void deleteTask(task.id)}
                            disabled={busyTaskID !== null}
                          >
                            {isBusy ? "Deleting…" : "Delete"}
                          </button>
                        </div>
                      </td>
                    </tr>
                    {activityTaskID === task.id && (
                      <tr key={`${task.id}-activity`} className="task-activity-row">
                        <td colSpan={7}>
                          <div
                            id={`task-activity-${task.id}`}
                            className="task-activity-panel"
                          >
                            <div className="task-activity-heading">
                              <strong>Activity history</strong>
                              <span>{activityTotal} events</span>
                            </div>

                            {activityLoading ? (
                              <p className="muted-text">Loading activity…</p>
                            ) : activityError ? (
                              <p className="task-mutation-error">{activityError}</p>
                            ) : activityItems.length === 0 ? (
                              <p className="muted-text">No activity recorded yet.</p>
                            ) : (
                              <ul className="task-activity-list">
                                {activityItems.map((activity) => (
                                  <li key={activity.id} className="task-activity-item">
                                    <div className="task-activity-meta">
                                      <strong>
                                        {activityLabels[activity.action] ?? activity.action}
                                      </strong>
                                      <span>
                                        {activity.actor_id
                                          ? `User · ${activity.actor_id.slice(0, 8)}`
                                          : "System"}
                                      </span>
                                      <time dateTime={activity.created_at}>
                                        {new Intl.DateTimeFormat("en-US", {
                                          month: "short",
                                          day: "2-digit",
                                          year: "numeric",
                                          hour: "2-digit",
                                          minute: "2-digit",
                                        }).format(new Date(activity.created_at))}
                                      </time>
                                    </div>
                                    <p>{activityDescription(activity)}</p>
                                  </li>
                                ))}
                              </ul>
                            )}
                          </div>
                        </td>
                      </tr>
                    )}
                    </Fragment>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
        <div className="tasks-pagination" aria-label="Task pagination">
          <span>
            Page {currentPage} of {Math.max(1, Math.ceil(total / TASKS_PAGE_SIZE))}
          </span>
          <div className="tasks-pagination-actions">
            <button
              type="button"
              className="task-action-button secondary"
              onClick={() => changePage(currentPage - 1)}
              disabled={currentPage <= 1}
              aria-label="Previous page"
            >
              Previous
            </button>
            <button
              type="button"
              className="task-action-button secondary"
              onClick={() => changePage(currentPage + 1)}
              disabled={currentPage >= Math.max(1, Math.ceil(total / TASKS_PAGE_SIZE))}
              aria-label="Next page"
            >
              Next
            </button>
          </div>
        </div>
      </section>

      {modal?.kind === "create" && (
        <TaskModal
          boardId={selectedBoardId}
          currentUserId={currentUserId}
          onSaved={refreshTasks}
          onClose={() => setModal(null)}
        />
      )}

      {editingTask && (
        <TaskModal
          key={editingTask.id}
          boardId={selectedBoardId}
          task={editingTask}
          readOnly={selectedRole === "viewer"}
          canModerate={selectedRole === "owner" || selectedRole === "admin"}
          currentUserId={currentUserId}
          onSaved={refreshTasks}
          onArchived={selectedRole === "viewer" ? undefined : handleArchived}
          onClose={() => setModal(null)}
        />
      )}
    </>
  );
}
