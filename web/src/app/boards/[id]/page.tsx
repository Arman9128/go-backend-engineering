import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { notFound, redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import KanbanBoard from "@/components/boards/kanban-board";
import type {
  BoardStatus,
  BoardTask,
} from "@/components/boards/use-board-live-updates";

type RouteContext = {
  params: Promise<{ id: string }>;
};

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

type BoardItem = {
  id: number;
  name: string;
  is_default: boolean;
  role: "owner" | "editor" | "viewer" | "admin";
  created_at: string;
  updated_at: string;
  task_count: number;
};

type BoardListResponse = {
  items: BoardItem[];
};

type StatusListResponse = {
  items: BoardStatus[];
};

type TaskListResponse = {
  items: BoardTask[];
  total: number;
  limit: number;
  offset: number;
};

async function BoardDetails({ params }: RouteContext) {
  const { id } = await params;

  if (!/^[1-9]\d*$/.test(id)) {
    notFound();
  }

  const cookieStore = await cookies();
  const cookieHeader = cookieStore
    .getAll()
    .map(({ name, value }) => `${name}=${value}`)
    .join("; ");

  const headers = { cookie: cookieHeader };

  const authResponse = await goAPI("/auth/me", { headers });

  if (authResponse.status === 401) {
    redirect("/login");
  }

  if (!authResponse.ok) {
    throw new Error("Unable to verify the current session");
  }

  const user = (await authResponse.json()) as UserResponse;

  const boardsResponse = await goAPI("/boards", { headers });

  if (boardsResponse.status === 401) {
    redirect("/login");
  }

  if (!boardsResponse.ok) {
    throw new Error("Unable to load boards");
  }

  const boardData = (await boardsResponse.json()) as BoardListResponse;
  const board = boardData.items.find((item) => item.id === Number(id));

  if (!board) {
    notFound();
  }

  const [statusesResponse, tasksResponse] = await Promise.all([
    goAPI(`/boards/${id}/statuses`, { headers }),
    goAPI(`/boards/${id}/tasks?limit=100&offset=0`, { headers }),
  ]);

  if (statusesResponse.status === 401 || tasksResponse.status === 401) {
    redirect("/login");
  }

  if (statusesResponse.status === 404 || tasksResponse.status === 404) {
    notFound();
  }

  if (!statusesResponse.ok) {
    throw new Error("Unable to load board workflow");
  }

  if (!tasksResponse.ok) {
    throw new Error("Unable to load board tasks");
  }

  const statusData = (await statusesResponse.json()) as StatusListResponse;
  const taskData = (await tasksResponse.json()) as TaskListResponse;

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
      activeNav="boards"
      breadcrumb={board.name}
      taskCount={taskData.total}
    >
      <KanbanBoard
        board={board}
        initialStatuses={statusData.items}
        initialTasks={taskData.items}
        total={taskData.total}
        wsUrl={websocketUrl.toString()}
        currentUserId={user.id}
      />
    </DashboardLayout>
  );
}

export default function Page({ params }: RouteContext) {
  return (
    <Suspense fallback={<main className="auth-page">Loading board...</main>}>
      <BoardDetails params={params} />
    </Suspense>
  );
}
