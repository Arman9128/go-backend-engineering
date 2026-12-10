"use client";

import { useEffect, useRef, useState } from "react";
import type { Dispatch, SetStateAction } from "react";

export type TaskStatus =
  | "pending"
  | "processing"
  | "completed"
  | "failed"
  | "rejected";

export type BoardTask = {
  id: number;
  name: string;
  description: string;
  status: TaskStatus;
  position: number;
  created_at: string;
  tags: string[];
};

export type ConnectionState =
  | "connecting"
  | "syncing"
  | "connected"
  | "reconnecting";

// The board page loads at most this many tasks; see the reorder limit in
// KanbanBoard.
export const BOARD_TASK_LIMIT = 100;

const validStatuses: TaskStatus[] = [
  "pending",
  "processing",
  "completed",
  "failed",
  "rejected",
];

type BoardEvent =
  | {
      event_id: number;
      event_type: "task.created";
      payload: { id: number; board_id: number | null };
    }
  | {
      event_id: number;
      event_type: "task.moved";
      payload: {
        id: number;
        board_id: number;
        new_status: TaskStatus;
        task_ids: number[];
      };
    }
  | {
      event_id: number;
      event_type: "task.status_changed";
      payload: { id: number; new_status: TaskStatus };
    }
  | {
      event_id: number;
      event_type: "task.updated";
      payload: { id: number; name: string; description: string };
    }
  | {
      event_id: number;
      event_type: "task.deleted";
      payload: { id: number };
    };

function isPositiveInteger(value: unknown): value is number {
  return Number.isSafeInteger(value) && (value as number) > 0;
}

function isStatus(value: unknown): value is TaskStatus {
  return validStatuses.includes(value as TaskStatus);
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
    payload === null ||
    !isPositiveInteger(payload.id)
  ) {
    return null;
  }

  switch (event.event_type) {
    case "task.created":
      return payload.board_id === null || isPositiveInteger(payload.board_id)
        ? (event as BoardEvent)
        : null;
    case "task.moved":
      return isPositiveInteger(payload.board_id) &&
        isStatus(payload.new_status) &&
        Array.isArray(payload.task_ids) &&
        payload.task_ids.every(isPositiveInteger)
        ? (event as BoardEvent)
        : null;
    case "task.status_changed":
      return isStatus(payload.new_status) ? (event as BoardEvent) : null;
    case "task.updated":
      return typeof payload.name === "string" &&
        typeof payload.description === "string"
        ? (event as BoardEvent)
        : null;
    case "task.deleted":
      return event as BoardEvent;
    default:
      return null;
  }
}

type TaskListResponse = {
  items: BoardTask[];
  total: number;
};

/**
 * useBoardLiveUpdates keeps a board's tasks in sync with changes made in
 * other browsers. After every (re)connection it reloads the board through
 * the REST API, buffering events that arrive meanwhile; it then applies
 * events as they come. Duplicate events, and events older than one already
 * applied to the same task, are ignored.
 */
export function useBoardLiveUpdates({
  boardId,
  wsUrl,
  tasks,
  setTasks,
  setTotal,
  onUnauthorized,
}: {
  boardId: number;
  wsUrl: string;
  tasks: BoardTask[];
  setTasks: Dispatch<SetStateAction<BoardTask[]>>;
  setTotal: Dispatch<SetStateAction<number>>;
  onUnauthorized: () => void;
}): ConnectionState {
  const [connectionState, setConnectionState] =
    useState<ConnectionState>("connecting");

  // Event handlers run outside React's render cycle and read the latest
  // tasks through these refs.
  const tasksRef = useRef(tasks);
  const onUnauthorizedRef = useRef(onUnauthorized);
  useEffect(() => {
    tasksRef.current = tasks;
    onUnauthorizedRef.current = onUnauthorized;
  });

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

    function hasTask(id: number): boolean {
      return tasksRef.current.some((task) => task.id === id);
    }

    function isStale(event: BoardEvent): boolean {
      if (appliedEventIDs.has(event.event_id)) return true;

      const last = lastEventByTask.get(event.payload.id);
      if (last !== undefined && event.event_id < last) return true;

      appliedEventIDs.add(event.event_id);
      lastEventByTask.set(event.payload.id, event.event_id);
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
          const { id, new_status: newStatus } = event.payload;

          setTasks((current) =>
            current.map((task) => {
              const position = positions.get(task.id);
              if (task.id === id) {
                return { ...task, status: newStatus, position: position ?? task.position };
              }
              return position === undefined ? task : { ...task, position };
            }),
          );
          return;
        }

        case "task.status_changed": {
          const { id, new_status: newStatus } = event.payload;
          setTasks((current) =>
            current.map((task) =>
              task.id === id ? { ...task, status: newStatus } : task,
            ),
          );
          return;
        }

        case "task.updated": {
          const { id, name, description } = event.payload;
          setTasks((current) =>
            current.map((task) =>
              task.id === id ? { ...task, name, description } : task,
            ),
          );
          return;
        }

        case "task.deleted": {
          const { id } = event.payload;
          if (!hasTask(id)) return;
          setTasks((current) => current.filter((task) => task.id !== id));
          setTotal((current) => Math.max(0, current - 1));
          return;
        }
      }
    }

    async function reconcile() {
      syncController?.abort();
      const controller = new AbortController();
      syncController = controller;

      try {
        const response = await fetch(
          `/api/boards/${boardId}/tasks?limit=${BOARD_TASK_LIMIT}&offset=0`,
          { cache: "no-store", signal: controller.signal },
        );

        if (response.status === 401) {
          onUnauthorizedRef.current();
          return;
        }
        if (!response.ok) {
          throw new Error(`Board synchronization failed: ${response.status}`);
        }

        const data = (await response.json()) as TaskListResponse;
        if (!active || controller.signal.aborted) return;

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

    connect();

    return () => {
      active = false;
      window.clearTimeout(reconnectTimer);
      syncController?.abort();
      socket?.close();
    };
  }, [boardId, wsUrl, setTasks, setTotal]);

  return connectionState;
}
