"use client";

import { Fragment, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import CreateTaskForm from "@/components/tasks/create-task-form";
import type {
  StatusCategory,
  TaskStatusRef,
} from "@/components/boards/use-board-live-updates";

type TaskItem = {
  id: number;
  name: string;
  description: string;
  status_id: number;
  status: TaskStatusRef;
  created_at: string;
  tags: string[];
};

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
  created_at: string;
  updated_at: string;
};

type TaskActivity = {
  id: number;
  task_id: number;
  actor_id: string | null;
  action: "created" | "updated" | "moved" | "deleted";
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

const categoryLabels: Record<StatusCategory, string> = {
  todo: "To do",
  in_progress: "In progress",
  done: "Done",
};

function activityDescription(activity: TaskActivity): string {
  const details = activity.details;
  const value = (key: string): string =>
    typeof details[key] === "string" ? details[key] as string : "";

  switch (activity.action) {
    case "created":
      return `Created task "${value("name")}".`;
    case "updated": {
      const changes: string[] = [];

      for (const field of ["name", "description"]) {
        const change = details[field];

        if (typeof change !== "object" || change === null) continue;

        const values = change as Record<string, unknown>;
        const oldValue = typeof values.old === "string" ? values.old : "";
        const newValue = typeof values.new === "string" ? values.new : "";

        if (oldValue !== newValue) {
          changes.push(
            field === "name"
              ? `Name: "${oldValue}" → "${newValue}"`
              : "Description updated",
          );
        }
      }

      return changes.length > 0 ? changes.join(" · ") : "Task updated.";
    }
    case "moved":
      if (value("reason") === "status_deleted") {
        return `Moved: ${value("old_status")} → ${value("new_status")} (column "${value("old_status")}" was deleted).`;
      }
      return details.old_status_id === details.new_status_id
        ? `Reordered within ${value("new_status")}.`
        : `Moved: ${value("old_status")} → ${value("new_status")}.`;
    case "deleted":
      return `Deleted task "${value("name")}".`;
  }
}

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

type TaskEvent =
  | TaskMovedEvent
  | TaskCreatedEvent
  | TaskUpdatedEvent
  | TaskDeletedEvent;

type ConnectionState = "connecting" | "connected" | "syncing" | "reconnecting";

const TASKS_PAGE_SIZE = 20;

function isPositiveInteger(value: unknown): value is number {
  return Number.isSafeInteger(value) && (value as number) > 0;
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
    Array.isArray(payload.tags) &&
    payload.tags.every((tag) => typeof tag === "string")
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
    typeof payload.description === "string"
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

function isTaskEvent(value: unknown): value is TaskEvent {
  return (
    isTaskCreatedEvent(value) ||
    isTaskMovedEvent(value) ||
    isTaskUpdatedEvent(value) ||
    isTaskDeletedEvent(value)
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
  wsUrl,
}: {
  initialBoards: BoardItem[];
  initialBoardId: number;
  initialTasks: TaskItem[];
  initialTotal: number;
  wsUrl: string;
}) {
  const router = useRouter();
  const [boards, setBoards] = useState(initialBoards);
  const [selectedBoardId, setSelectedBoardId] = useState(initialBoardId);
  const [newBoardName, setNewBoardName] = useState("");
  const [boardError, setBoardError] = useState<string | null>(null);
  const [creatingBoard, setCreatingBoard] = useState(false);
  const [tasks, setTasks] = useState(initialTasks);
  const [total, setTotal] = useState(initialTotal);
  const [currentPage, setCurrentPage] = useState(1);
  const currentPageRef = useRef(1);
  const [connectionState, setConnectionState] = useState<ConnectionState>("connecting");
  const [editingTaskID, setEditingTaskID] = useState<number | null>(null);
  const [editName, setEditName] = useState("");
  const [editDescription, setEditDescription] = useState("");
  const [busyTaskID, setBusyTaskID] = useState<number | null>(null);
  const [mutationError, setMutationError] = useState<string | null>(null);
  const [activityTaskID, setActivityTaskID] = useState<number | null>(null);
  const [activityItems, setActivityItems] = useState<TaskActivity[]>([]);
  const [activityTotal, setActivityTotal] = useState(0);
  const [activityLoading, setActivityLoading] = useState(false);
  const [activityError, setActivityError] = useState<string | null>(null);

  function selectBoard(boardId: number) {
    if (boardId === selectedBoardId) return;

    setSelectedBoardId(boardId);
    currentPageRef.current = 1;
    setCurrentPage(1);
    setTasks([]);
    setTotal(0);
    setBoardError(null);
    setEditingTaskID(null);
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

  function startEditing(task: TaskItem) {
    setEditingTaskID(task.id);
    setEditName(task.name);
    setEditDescription(task.description);
    setMutationError(null);
  }

  function cancelEditing() {
    setEditingTaskID(null);
    setEditName("");
    setEditDescription("");
    setMutationError(null);
  }

  useEffect(() => {
    if (editingTaskID === null) return;

    const editingTask = tasks.find((task) => task.id === editingTaskID);

    if (!editingTask) {
      setEditingTaskID(null);
      setEditName("");
      setEditDescription("");
      setMutationError("This task is no longer available.");
    }
  }, [tasks, editingTaskID]);

  async function updateTask(taskID: number) {
    const name = editName.trim();

    if (!name) {
      setMutationError("Task name cannot be empty.");
      return;
    }

    setBusyTaskID(taskID);
    setMutationError(null);

    try {
      const response = await fetch(`/api/tasks/${taskID}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name,
          description: editDescription.trim(),
        }),
      });

      if (response.status === 401) {
        router.replace("/login");
        return;
      }

      if (!response.ok) {
        setMutationError(
          response.status === 404
            ? "Task not found."
            : `Unable to update task (${response.status}).`,
        );
        return;
      }

      cancelEditing();
      window.dispatchEvent(new Event("tasks:refresh"));
    } catch {
      setMutationError("Network error. Please try again.");
    } finally {
      setBusyTaskID(null);
    }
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

      if (editingTaskID === taskID) cancelEditing();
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
    let knownTaskIDs = new Set<number>();
    let syncController: AbortController | null = null;

    function requestReconcile() {
      syncing = true;
      bufferedEvents = [];
      void reconcile();
    }

    function applyEvent(event: TaskEvent) {
      if (processedEventIDs.has(event.event_id)) return;

      const lastEventID = lastEventByTask.get(event.payload.id);
      if (lastEventID !== undefined && event.event_id < lastEventID) return;

      processedEventIDs.add(event.event_id);
      lastEventByTask.set(event.payload.id, event.event_id);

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
                }
              : task,
          ),
        );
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

  // Columns are per board, so the dashboard groups tasks by category.
  function countByCategory(category: StatusCategory): number {
    return tasks.filter((task) => task.status.category === category).length;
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
      label: "To do",
      value: String(countByCategory("todo")),
      note: `of latest ${tasks.length} tasks`,
      icon: "list" as const,
      color: "red",
    },
    {
      label: "In progress",
      value: String(countByCategory("in_progress")),
      note: `of latest ${tasks.length} tasks`,
      icon: "clock" as const,
      color: "orange",
    },
    {
      label: "Done",
      value: String(countByCategory("done")),
      note: `of latest ${tasks.length} tasks`,
      icon: "check" as const,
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
          <CreateTaskForm boardId={selectedBoardId} />
        </div>

        {mutationError && (
          <p className="task-mutation-error" role="alert">{mutationError}</p>
        )}

        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th>TASK</th>
                <th>TAGS</th>
                <th>STATUS</th>
                <th>CREATED</th>
                <th>ACTIONS</th>
              </tr>
            </thead>
            <tbody>
              {tasks.length === 0 ? (
                <tr><td colSpan={5} className="empty-state">No tasks yet. Create your first task to see it here.</td></tr>
              ) : (
                tasks.map((task) => {
                  const isEditing = editingTaskID === task.id;
                  const isBusy = busyTaskID === task.id;

                  return (
                    <Fragment key={task.id}>
                    <tr>
                      <td>
                        {isEditing ? (
                          <div className="task-edit-form">
                            <input
                              aria-label="Task name"
                              value={editName}
                              onChange={(event) => setEditName(event.target.value)}
                              maxLength={200}
                              disabled={isBusy}
                            />
                            <textarea
                              aria-label="Task description"
                              value={editDescription}
                              onChange={(event) => setEditDescription(event.target.value)}
                              rows={3}
                              maxLength={5000}
                              disabled={isBusy}
                            />
                          </div>
                        ) : (
                          <div className="task-name">
                            {task.name}
                            <span>#{task.id}</span>
                            {task.description && (
                              <p className="task-description">{task.description}</p>
                            )}
                          </div>
                        )}
                      </td>
                      <td>
                        <div className="task-tags">
                          {task.tags.length > 0
                            ? task.tags.map((tag) => <span className="tag-chip" key={tag}>{tag}</span>)
                            : <span className="muted-text">—</span>}
                        </div>
                      </td>
                      <td>
                        <span
                          className="status"
                          style={{ "--status-color": task.status.color } as React.CSSProperties}
                          title={categoryLabels[task.status.category]}
                        >
                          <i />{task.status.name}
                        </span>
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
                          {isEditing ? (
                            <>
                              <button
                                type="button"
                                className="task-action-button"
                                onClick={() => void updateTask(task.id)}
                                disabled={isBusy}
                              >
                                {isBusy ? "Saving…" : "Save"}
                              </button>
                              <button
                                type="button"
                                className="task-action-button secondary"
                                onClick={cancelEditing}
                                disabled={isBusy}
                              >
                                Cancel
                              </button>
                            </>
                          ) : (
                            <>
                              <button
                                type="button"
                                className="task-action-button"
                                onClick={() => startEditing(task)}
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
                            </>
                          )}
                        </div>
                      </td>
                    </tr>
                    {activityTaskID === task.id && (
                      <tr key={`${task.id}-activity`} className="task-activity-row">
                        <td colSpan={5}>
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
                                        {activity.action === "created" ? "Created" :
                                          activity.action === "updated" ? "Updated" :
                                          activity.action === "moved" ? "Moved" :
                                          "Deleted"}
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
    </>
  );
}
