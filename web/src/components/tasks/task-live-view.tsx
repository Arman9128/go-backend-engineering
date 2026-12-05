"use client";

import { useEffect, useState, type ReactNode } from "react";
import { useRouter } from "next/navigation";

type TaskStatus = "pending" | "processing" | "completed" | "failed" | "rejected";

type TaskItem = {
  id: number;
  name: string;
  status: TaskStatus;
  created_at: string;
  tags: string[];
};

type TaskListResponse = {
  items: TaskItem[];
  total: number;
  limit: number;
  offset: number;
};

type TaskStatusChangedEvent = {
  event_id: number;
  event_type: "task.status_changed";
  payload: {
    id: number;
    user_id: string | null;
    old_status: TaskStatus;
    new_status: TaskStatus;
  };
};

type TaskCreatedEvent = {
  event_id: number;
  event_type: "task.created";
  payload: TaskItem & {
    user_id: string | null;
  };
};

type TaskEvent = TaskStatusChangedEvent | TaskCreatedEvent;

type ConnectionState = "connecting" | "connected" | "syncing" | "reconnecting";

const validStatuses: TaskStatus[] = [
  "pending",
  "processing",
  "completed",
  "failed",
  "rejected",
];

function isTaskStatusChangedEvent(value: unknown): value is TaskStatusChangedEvent {
  if (typeof value !== "object" || value === null) return false;

  const event = value as Partial<TaskStatusChangedEvent>;
  const payload = event.payload;

  return (
    Number.isSafeInteger(event.event_id) &&
    (event.event_id ?? 0) > 0 &&
    event.event_type === "task.status_changed" &&
    typeof payload === "object" &&
    payload !== null &&
    Number.isSafeInteger(payload.id) &&
    (payload.id ?? 0) > 0 &&
    validStatuses.includes(payload.old_status) &&
    validStatuses.includes(payload.new_status)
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
    validStatuses.includes(payload.status) &&
    typeof payload.created_at === "string" &&
    Number.isFinite(Date.parse(payload.created_at)) &&
    Array.isArray(payload.tags) &&
    payload.tags.every((tag) => typeof tag === "string")
  );
}

function isTaskEvent(value: unknown): value is TaskEvent {
  return isTaskCreatedEvent(value) || isTaskStatusChangedEvent(value);
}

function Icon({ name }: { name: "grid" | "clock" | "check" | "alert" }) {
  const paths = {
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
  initialTasks,
  initialTotal,
  wsUrl,
  children,
}: {
  initialTasks: TaskItem[];
  initialTotal: number;
  wsUrl: string;
  children: ReactNode;
}) {
  const router = useRouter();
  const [tasks, setTasks] = useState(initialTasks);
  const [total, setTotal] = useState(initialTotal);
  const [connectionState, setConnectionState] = useState<ConnectionState>("connecting");

  useEffect(() => {
    let active = true;
    let socket: WebSocket | null = null;
    let reconnectTimer: number | undefined;
    let reconnectAttempts = 0;
    let syncing = false;
    let bufferedEvents: TaskEvent[] = [];
    let lastEventId = 0;
    let knownTaskIDs = new Set<number>();
    let syncController: AbortController | null = null;

    function applyEvent(event: TaskEvent) {
      if (event.event_id <= lastEventId) return;

      lastEventId = event.event_id;

      if (event.event_type === "task.created") {
        if (knownTaskIDs.has(event.payload.id)) return;

        knownTaskIDs.add(event.payload.id);
        setTasks((current) => [event.payload, ...current].slice(0, 20));
        setTotal((current) => current + 1);
        return;
      }

      setTasks((current) =>
        current.map((task) =>
          task.id === event.payload.id
            ? { ...task, status: event.payload.new_status }
            : task,
        ),
      );
    }

    async function reconcile() {
      syncController?.abort();
      syncController = new AbortController();

      try {
        const response = await fetch("/api/tasks?limit=20&offset=0", {
          cache: "no-store",
          signal: syncController.signal,
        });

        if (response.status === 401) {
          router.replace("/login");
          return;
        }

        if (!response.ok) {
          throw new Error(`Task synchronization failed: ${response.status}`);
        }

        const data = (await response.json()) as TaskListResponse;

        if (!active || socket?.readyState !== WebSocket.OPEN) return;

        setTasks(data.items);
        setTotal(data.total);
        knownTaskIDs = new Set(data.items.map((task) => task.id));

        for (const event of bufferedEvents) {
          applyEvent(event);
        }

        bufferedEvents = [];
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

      syncing = true;
      bufferedEvents = [];
      void reconcile();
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
  }, [router, wsUrl]);

  const stats = [
    {
      label: "Total tasks",
      value: String(total),
      note: "in your workspace",
      icon: "grid" as const,
      color: "blue",
    },
    {
      label: "In progress",
      value: String(tasks.filter((task) => task.status === "processing").length),
      note: `of latest ${tasks.length} tasks`,
      icon: "clock" as const,
      color: "orange",
    },
    {
      label: "Completed",
      value: String(tasks.filter((task) => task.status === "completed").length),
      note: `of latest ${tasks.length} tasks`,
      icon: "check" as const,
      color: "green",
    },
    {
      label: "Failed tasks",
      value: String(tasks.filter((task) => task.status === "failed").length),
      note: `of latest ${tasks.length} tasks`,
      icon: "alert" as const,
      color: "red",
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
          {children}
        </div>

        <div className="table-wrap">
          <table>
            <thead><tr><th>TASK</th><th>TAGS</th><th>STATUS</th><th>CREATED</th></tr></thead>
            <tbody>
              {tasks.length === 0 ? (
                <tr><td colSpan={4} className="empty-state">No tasks yet. Create your first task to see it here.</td></tr>
              ) : (
                tasks.map((task) => (
                  <tr key={task.id}>
                    <td><div className="task-name">{task.name}<span>#{task.id}</span></div></td>
                    <td>
                      <div className="task-tags">
                        {task.tags.length > 0
                          ? task.tags.map((tag) => <span className="tag-chip" key={tag}>{tag}</span>)
                          : <span className="muted-text">—</span>}
                      </div>
                    </td>
                    <td>
                      <span className={`status status-${task.status}`}>
                        <i />{task.status.charAt(0).toUpperCase() + task.status.slice(1)}
                      </span>
                    </td>
                    <td className="date-cell">
                      {new Intl.DateTimeFormat("en-US", { month: "short", day: "2-digit", year: "numeric" }).format(new Date(task.created_at))}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>
    </>
  );
}
