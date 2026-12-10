import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import TaskLiveView from "@/components/tasks/task-live-view";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import type {
  TaskAssignee,
  TaskStatusRef,
} from "@/components/boards/use-board-live-updates";
import type { TaskPriority } from "@/components/tasks/priority";
import type { TaskLabel } from "@/components/tasks/labels";

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

type TaskItem = {
  id: number;
  name: string;
  description: string;
  priority: TaskPriority;
  assignee: TaskAssignee | null;
  due_date: string | null;
  comment_count: number;
  status_id: number;
  status: TaskStatusRef;
  created_at: string;
  labels: TaskLabel[];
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
  role: string;
  created_at: string;
  updated_at: string;
  task_count: number;
};

type BoardListResponse = {
  items: BoardItem[];
};

async function Dashboard() {
  const cookieStore = await cookies();
  const cookieHeader = cookieStore
    .getAll()
    .map(({ name, value }) => `${name}=${value}`)
    .join("; ");

  const authResponse = await goAPI("/auth/me", {
    headers: {
      cookie: cookieHeader,
    },
  });

  if (authResponse.status === 401) {
    redirect("/login");
  }

  if (!authResponse.ok) {
    throw new Error("Unable to verify the current session");
  }

  const user = (await authResponse.json()) as UserResponse;

  const boardsResponse = await goAPI("/boards", {
    headers: {
      cookie: cookieHeader,
    },
  });

  if (boardsResponse.status === 401) {
    redirect("/login");
  }

  if (!boardsResponse.ok) {
    throw new Error("Unable to load boards");
  }

  const boardData = (await boardsResponse.json()) as BoardListResponse;
  const initialBoard = boardData.items.find((board) => board.is_default) ?? boardData.items[0];

  if (!initialBoard) {
    throw new Error("No boards are available for this workspace");
  }

  const tasksResponse = await goAPI(
    `/boards/${initialBoard.id}/tasks?limit=20&offset=0`,
    {
      headers: {
        cookie: cookieHeader,
      },
    },
  );

  if (tasksResponse.status === 401) {
    redirect("/login");
  }

  if (!tasksResponse.ok) {
    throw new Error("Unable to load tasks");
  }

  const taskData = (await tasksResponse.json()) as TaskListResponse;
  const tasks = taskData.items;

  const apiBaseUrl = process.env.GO_API_URL;
  if (!apiBaseUrl) {
    throw new Error("Backend API URL is not configured");
  }

  const websocketUrl = new URL("/ws", apiBaseUrl);
  websocketUrl.protocol = websocketUrl.protocol === "https:" ? "wss:" : "ws:";

  await connection();

  return (
    <DashboardLayout
      user={user}
      activeNav="overview"
      breadcrumb="Overview"
      taskCount={taskData.total}
    >
      <section className="welcome-row">
        <div>
          <div className="eyebrow">
            {new Intl.DateTimeFormat("en-US", {
              weekday: "long",
              month: "long",
              day: "numeric",
              year: "numeric",
            }).format(new Date()).toUpperCase()}
          </div>
          <h1>Welcome back, {user.name} <span>✦</span></h1>
          <p className="page-subtitle">
            Here&apos;s an overview of your workspace tasks.
          </p>
        </div>
      </section>

      <TaskLiveView
        initialBoards={boardData.items}
        initialBoardId={initialBoard.id}
        initialTasks={tasks}
        initialTotal={taskData.total}
        currentUserId={user.id}
        wsUrl={websocketUrl.toString()}
      />
    </DashboardLayout>
  );
}

export default function Home() {
  return (
    <Suspense fallback={<main className="auth-page">Loading workspace...</main>}>
      <Dashboard />
    </Suspense>
  );
}
