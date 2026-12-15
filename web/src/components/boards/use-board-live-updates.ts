"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import type { Dispatch, SetStateAction } from "react";
import { isPriority, type TaskPriority } from "@/components/tasks/priority";
import {
  announceLabelsChanged,
  isLabelList,
  type TaskLabel,
} from "@/components/tasks/labels";

// TaskAssignee is the board owner or editor a task is assigned to.
export type TaskAssignee = {
  id: string;
  name: string;
  email: string;
};

export function isAssignee(value: unknown): value is TaskAssignee | null {
  if (value === null) return true;
  if (typeof value !== "object") return false;
  const assignee = value as Record<string, unknown>;
  return (
    typeof assignee.id === "string" &&
    typeof assignee.name === "string" &&
    typeof assignee.email === "string"
  );
}

// isDueDate accepts a "YYYY-MM-DD" calendar day or null.
export function isDueDate(value: unknown): value is string | null {
  return (
    value === null ||
    (typeof value === "string" && /^\d{4}-\d{2}-\d{2}$/.test(value))
  );
}

// TASK_COMMENTS_CHANGED is the window event dispatched when a live update
// reports that a task's comments changed, so an open task popup reloads them.
export const TASK_COMMENTS_CHANGED = "task-comments:changed";

export type TaskCommentsChangedDetail = {
  taskId: number;
  commentCount: number;
};

export function announceCommentsChanged(detail: TaskCommentsChangedDetail) {
  window.dispatchEvent(
    new CustomEvent<TaskCommentsChangedDetail>(TASK_COMMENTS_CHANGED, { detail }),
  );
}

export type TaskStatusRef = {
  id: number;
  name: string;
  color: string;
};

// BoardStatus is one column of a board's workflow.
export type BoardStatus = TaskStatusRef & {
  board_id: number;
  position: number;
  is_initial: boolean;
  // Exactly one column is final: its tasks are done and never overdue.
  is_final: boolean;
  task_count: number;
};

export type BoardTask = {
  id: number;
  name: string;
  // Sanitized HTML from the rich-text editor.
  description: string;
  priority: TaskPriority;
  assignee: TaskAssignee | null;
  // Calendar day "YYYY-MM-DD", or null.
  due_date: string | null;
  comment_count: number;
  status_id: number;
  status: TaskStatusRef;
  position: number;
  created_at: string;
  // In name order.
  labels: TaskLabel[];
};

export type ConnectionState =
  | "connecting"
  | "syncing"
  | "connected"
  | "reconnecting";

// The board loads its tasks in pages of BOARD_TASK_PAGE_SIZE (the API
// maximum), up to BOARD_TASK_CAP tasks; see the reorder limit in KanbanBoard.
// The server page in app/boards/[id]/page.tsx keeps its own copies of these
// values, because a server component cannot read values from this client
// module.
export const BOARD_TASK_PAGE_SIZE = 100;
export const BOARD_TASK_CAP = 2000;

type BoardEvent =
  | {
      event_id: number;
      event_type: "task.created";
      payload: { id: number; board_id: number };
    }
  | {
      event_id: number;
      event_type: "task.moved";
      payload: {
        id: number;
        board_id: number;
        new_status_id: number;
        task_ids: number[];
      };
    }
  | {
      event_id: number;
      event_type: "board.workflow_changed";
      payload: { board_id: number };
    }
  | {
      event_id: number;
      event_type: "board.labels_changed";
      payload: { board_id: number };
    }
  | {
      event_id: number;
      event_type: "board.updated";
      payload: { board_id: number; name: string };
    }
  | {
      event_id: number;
      event_type: "board.deleted";
      payload: { board_id: number };
    }
  | {
      event_id: number;
      event_type: "task.updated";
      payload: {
        id: number;
        name: string;
        description: string;
        priority: TaskPriority;
        assignee: TaskAssignee | null;
        due_date: string | null;
        labels: TaskLabel[];
      };
    }
  | {
      event_id: number;
      event_type: "task.comments_changed";
      payload: { id: number; comment_count: number };
    }
  | {
      event_id: number;
      event_type: "task.deleted";
      payload: { id: number };
    }
  | {
      event_id: number;
      event_type: "task.archived";
      payload: { id: number; board_id: number };
    }
  | {
      event_id: number;
      event_type: "task.restored";
      payload: { id: number; board_id: number };
    };

function isPositiveInteger(value: unknown): value is number {
  return Number.isSafeInteger(value) && (value as number) > 0;
}

// parseBoardEvent validates an untrusted WebSocket message and returns the
// event, or null for anything this page does not handle.
function parseBoardEvent(data: string): BoardEvent | null {
  let value: unknown;
  try {
    value = JSON.parse(data);
  } catch {
    return null;
  }

  if (typeof value !== "object" || value === null) return null;

  const event = value as {
    event_id?: unknown;
    event_type?: unknown;
    payload?: Record<string, unknown> | null;
  };
  const payload = event.payload;

  if (
    !isPositiveInteger(event.event_id) ||
    typeof payload !== "object" ||
    payload === null
  ) {
    return null;
  }

  // Board events concern a board, not a task.
  if (
    event.event_type === "board.workflow_changed" ||
    event.event_type === "board.labels_changed" ||
    event.event_type === "board.deleted"
  ) {
    return isPositiveInteger(payload.board_id) ? (event as BoardEvent) : null;
  }
  if (event.event_type === "board.updated") {
    return isPositiveInteger(payload.board_id) &&
      typeof payload.name === "string" &&
      payload.name.trim() !== ""
      ? (event as BoardEvent)
      : null;
  }
  if (!isPositiveInteger(payload.id)) return null;

  switch (event.event_type) {
    case "task.created":
      return isPositiveInteger(payload.board_id) ? (event as BoardEvent) : null;
    case "task.moved":
      return isPositiveInteger(payload.board_id) &&
        isPositiveInteger(payload.new_status_id) &&
        Array.isArray(payload.task_ids) &&
        payload.task_ids.every(isPositiveInteger)
        ? (event as BoardEvent)
        : null;
    case "task.updated":
      return typeof payload.name === "string" &&
        typeof payload.description === "string" &&
        isPriority(payload.priority) &&
        isAssignee(payload.assignee) &&
        isDueDate(payload.due_date) &&
        isLabelList(payload.labels)
        ? (event as BoardEvent)
        : null;
    case "task.comments_changed":
      return Number.isSafeInteger(payload.comment_count) &&
        (payload.comment_count as number) >= 0
        ? (event as BoardEvent)
        : null;
    case "task.deleted":
      return event as BoardEvent;
    case "task.archived":
    case "task.restored":
      return isPositiveInteger(payload.board_id) ? (event as BoardEvent) : null;
    default:
      return null;
  }
}

type TaskListResponse = {
  items: BoardTask[];
  total: number;
};

type StatusListResponse = {
  items: BoardStatus[];
};

type BoardTasksResult =
  | { ok: true; items: BoardTask[]; total: number }
  | { ok: false; status: number };

/**
 * loadBoardTasks loads a board's tasks page by page until it has `total`
 * tasks, a page comes back empty, or BOARD_TASK_CAP is reached. Pages are
 * merged by task id: the list is ordered by position, which can shift
 * between requests, so the result may hold fewer than `total` tasks; the
 * next resync corrects that. Every request uses the given signal.
 */
async function loadBoardTasks(
  boardId: number,
  signal: AbortSignal,
): Promise<BoardTasksResult> {
  const tasksById = new Map<number, BoardTask>();
  let total = 0;

  for (
    let offset = 0;
    offset < BOARD_TASK_CAP;
    offset += BOARD_TASK_PAGE_SIZE
  ) {
    const response = await fetch(
      `/api/boards/${boardId}/tasks?limit=${BOARD_TASK_PAGE_SIZE}&offset=${offset}`,
      { cache: "no-store", signal },
    );
    if (!response.ok) return { ok: false, status: response.status };

    const page = (await response.json()) as TaskListResponse;
    total = page.total;
    for (const task of page.items) {
      if (!tasksById.has(task.id)) tasksById.set(task.id, task);
    }

    if (
      page.items.length === 0 ||
      tasksById.size >= total ||
      offset + BOARD_TASK_PAGE_SIZE >= total
    ) {
      break;
    }
  }

  return { ok: true, items: [...tasksById.values()], total };
}

/**
 * useBoardLiveUpdates keeps a board's columns and tasks in sync with
 * changes made in other browsers. After every (re)connection, and after
 * every change to the board's workflow, it reloads the board through the
 * REST API, buffering events that arrive meanwhile; it then applies events
 * as they come. Duplicate events, and events older than one already applied
 * to the same task, are ignored.
 *
 * The returned resync function reloads the board on demand, for example
 * after this browser changed the workflow. removeTask takes a task off the
 * board once, for example after this browser archived it: the total drops
 * only if the task was still on the board, so the live event of the same
 * change does not count it twice.
 */
export function useBoardLiveUpdates({
  boardId,
  wsUrl,
  tasks,
  statuses,
  setTasks,
  setTotal,
  setStatuses,
  onUnauthorized,
  onBoardRenamed,
  onBoardDeleted,
}: {
  boardId: number;
  wsUrl: string;
  tasks: BoardTask[];
  statuses: BoardStatus[];
  setTasks: Dispatch<SetStateAction<BoardTask[]>>;
  setTotal: Dispatch<SetStateAction<number>>;
  setStatuses: Dispatch<SetStateAction<BoardStatus[]>>;
  onUnauthorized: () => void;
  onBoardRenamed?: (name: string) => void;
  // The board was deleted by its owner or an administrator.
  onBoardDeleted?: () => void;
}): {
  connectionState: ConnectionState;
  resync: () => void;
  removeTask: (id: number) => void;
} {
  const [connectionState, setConnectionState] =
    useState<ConnectionState>("connecting");
  const resyncRef = useRef<() => void>(() => {});

  // Event handlers run outside React's render cycle and read the latest
  // tasks through these refs.
  const tasksRef = useRef(tasks);
  const statusesRef = useRef(statuses);
  const onUnauthorizedRef = useRef(onUnauthorized);
  const onBoardRenamedRef = useRef(onBoardRenamed);
  const onBoardDeletedRef = useRef(onBoardDeleted);
  useEffect(() => {
    tasksRef.current = tasks;
    statusesRef.current = statuses;
    onUnauthorizedRef.current = onUnauthorized;
    onBoardRenamedRef.current = onBoardRenamed;
    onBoardDeletedRef.current = onBoardDeleted;
  });

  // removeTask drops a task and counts it out of the total, once: the ref is
  // updated at once, so a second call for the same task (a live event after
  // this browser's own change, or the other way round) changes nothing.
  const removeTask = useCallback(
    (id: number) => {
      if (!tasksRef.current.some((task) => task.id === id)) return;
      tasksRef.current = tasksRef.current.filter((task) => task.id !== id);
      setTasks((current) => current.filter((task) => task.id !== id));
      setTotal((current) => Math.max(0, current - 1));
    },
    [setTasks, setTotal],
  );

  useEffect(() => {
    let active = true;
    let socket: WebSocket | null = null;
    let reconnectTimer: number | undefined;
    let reconnectAttempts = 0;
    let syncing = false;
    let resyncAfterSync = false;
    let bufferedEvents: BoardEvent[] = [];
    let syncController: AbortController | null = null;
    const appliedEventIDs = new Set<number>();
    const lastEventByTask = new Map<number, number>();
    // Comment events carry only the comment count, so they are ordered
    // among themselves, apart from the task's other events.
    const lastCommentEventByTask = new Map<number, number>();

    function isStale(event: BoardEvent): boolean {
      if (appliedEventIDs.has(event.event_id)) return true;
      if (!("id" in event.payload)) {
        // Board events are not ordered per task.
        appliedEventIDs.add(event.event_id);
        return false;
      }

      const order =
        event.event_type === "task.comments_changed"
          ? lastCommentEventByTask
          : lastEventByTask;
      const last = order.get(event.payload.id);
      if (last !== undefined && event.event_id < last) return true;

      appliedEventIDs.add(event.event_id);
      order.set(event.payload.id, event.event_id);
      return false;
    }

    function requestResync() {
      if (syncing) {
        resyncAfterSync = true;
        return;
      }
      syncing = true;
      bufferedEvents = [];
      setConnectionState("syncing");
      void reconcile();
    }

    function applyEvent(event: BoardEvent) {
      if (isStale(event)) return;

      switch (event.event_type) {
        case "task.created":
          // The payload lacks the fields a card needs, so reload the board.
          if (event.payload.board_id === boardId) requestResync();
          return;

        case "task.moved": {
          if (event.payload.board_id !== boardId) return;

          const positions = new Map(
            event.payload.task_ids.map((id, index) => [id, index]),
          );
          const { id, new_status_id: statusId } = event.payload;
          const status = statusesRef.current.find((item) => item.id === statusId);
          if (!status) {
            // A column this page does not know yet: reload the board.
            requestResync();
            return;
          }

          setTasks((current) =>
            current.map((task) => {
              const position = positions.get(task.id);
              if (task.id === id) {
                return {
                  ...task,
                  status_id: status.id,
                  status: { id: status.id, name: status.name, color: status.color },
                  position: position ?? task.position,
                };
              }
              return position === undefined ? task : { ...task, position };
            }),
          );
          return;
        }

        case "board.workflow_changed":
          // Columns were added, changed, reordered or removed, and tasks
          // may have moved with them: reload both.
          if (event.payload.board_id === boardId) requestResync();
          return;

        case "board.labels_changed":
          // Cards show label names and colors: reload the board, and tell
          // label lists on this page to reload.
          if (event.payload.board_id === boardId) {
            requestResync();
            announceLabelsChanged(boardId);
          }
          return;

        case "board.updated":
          if (event.payload.board_id === boardId) {
            onBoardRenamedRef.current?.(event.payload.name);
          }
          return;

        case "board.deleted":
          if (event.payload.board_id === boardId) {
            onBoardDeletedRef.current?.();
          }
          return;

        case "task.updated": {
          const { id, name, description, priority, assignee, due_date, labels } =
            event.payload;
          setTasks((current) =>
            current.map((task) =>
              task.id === id
                ? { ...task, name, description, priority, assignee, due_date, labels }
                : task,
            ),
          );
          return;
        }

        case "task.comments_changed": {
          const { id, comment_count: commentCount } = event.payload;
          setTasks((current) =>
            current.map((task) =>
              task.id === id ? { ...task, comment_count: commentCount } : task,
            ),
          );
          announceCommentsChanged({ taskId: id, commentCount });
          return;
        }

        case "task.deleted":
          removeTask(event.payload.id);
          return;

        case "task.archived":
          // Like a deletion for the board.
          if (event.payload.board_id === boardId) removeTask(event.payload.id);
          return;

        case "task.restored":
          // The payload lacks the fields a card needs, so reload the board,
          // as for a new task.
          if (event.payload.board_id === boardId) requestResync();
          return;
      }
    }

    async function reconcile() {
      syncController?.abort();
      const controller = new AbortController();
      syncController = controller;

      try {
        const [statusResponse, data] = await Promise.all([
          fetch(`/api/boards/${boardId}/statuses`, {
            cache: "no-store",
            signal: controller.signal,
          }),
          loadBoardTasks(boardId, controller.signal),
        ]);

        if (statusResponse.status === 401 || (!data.ok && data.status === 401)) {
          onUnauthorizedRef.current();
          return;
        }
        if (!statusResponse.ok || !data.ok) {
          throw new Error(
            `Board synchronization failed: ${statusResponse.status}/${data.ok ? 200 : data.status}`,
          );
        }

        const statusData = (await statusResponse.json()) as StatusListResponse;
        if (!active || controller.signal.aborted) return;

        statusesRef.current = statusData.items;
        setStatuses(statusData.items);
        tasksRef.current = data.items;
        setTasks(data.items);
        setTotal(data.total);

        if (resyncAfterSync) {
          resyncAfterSync = false;
          void reconcile();
          return;
        }

        const pending = bufferedEvents;
        bufferedEvents = [];
        syncing = false;
        for (const event of pending) applyEvent(event);

        reconnectAttempts = 0;
        setConnectionState("connected");
      } catch (error) {
        if (error instanceof DOMException && error.name === "AbortError") return;
        if (!active) return;

        console.error("Unable to synchronize the board", error);
        socket?.close();
      }
    }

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
      const current = new WebSocket(wsUrl);
      socket = current;

      current.onopen = () => {
        if (!active || socket !== current) {
          current.close();
          return;
        }
        syncing = false;
        resyncAfterSync = false;
        requestResync();
      };

      current.onmessage = (message: MessageEvent<string>) => {
        const event = parseBoardEvent(message.data);
        if (!event) return;

        if (syncing) {
          bufferedEvents.push(event);
        } else {
          applyEvent(event);
        }
      };

      current.onclose = () => {
        if (socket !== current) return;

        syncController?.abort();
        syncing = false;
        resyncAfterSync = false;
        bufferedEvents = [];
        if (!active) return;

        setConnectionState("reconnecting");
        scheduleReconnect();
      };

      current.onerror = () => current.close();
    }

    resyncRef.current = () => {
      if (active && socket?.readyState === WebSocket.OPEN) requestResync();
    };

    connect();

    return () => {
      active = false;
      window.clearTimeout(reconnectTimer);
      syncController?.abort();
      socket?.close();
    };
  }, [boardId, wsUrl, setTasks, setTotal, setStatuses, removeTask]);

  const resync = useCallback(() => resyncRef.current(), []);
  return { connectionState, resync, removeTask };
}
