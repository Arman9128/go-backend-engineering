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

// Copies of BOARD_TASK_PAGE_SIZE and BOARD_TASK_CAP in
// use-board-live-updates.ts: a server component cannot read values from a
// client module. Keep them equal.
const TASK_PAGE_SIZE = 100;
const TASK_CAP = 2000;

type BoardTasksResult =
  | { ok: true; items: BoardTask[]; total: number }
  | { ok: false; status: number };

// loadBoardTasks loads a board's tasks page by page until it has `total`
// tasks, a page comes back empty, or TASK_CAP is reached. Pages are merged by
// task id, because positions can shift between requests; the client's live
// resync corrects any gap. It mirrors loadBoardTasks in
// use-board-live-updates.ts.
async function loadBoardTasks(
  id: string,
  headers: Record<string, string>,
): Promise<BoardTasksResult> {
  const tasksById = new Map<number, BoardTask>();
  let total = 0;

  for (let offset = 0; offset < TASK_CAP; offset += TASK_PAGE_SIZE) {
    const response = await goAPI(
      `/boards/${id}/tasks?limit=${TASK_PAGE_SIZE}&offset=${offset}`,
      { headers },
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
      offset + TASK_PAGE_SIZE >= total
    ) {
      break;
    }
  }

  return { ok: true, items: [...tasksById.values()], total };
}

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

  const [statusesResponse, taskData] = await Promise.all([
    goAPI(`/boards/${id}/statuses`, { headers }),
    loadBoardTasks(id, headers),
  ]);

  if (
    statusesResponse.status === 401 ||
    (!taskData.ok && taskData.status === 401)
  ) {
    redirect("/login");
  }

  if (
    statusesResponse.status === 404 ||
    (!taskData.ok && taskData.status === 404)
  ) {
    notFound();
  }

  if (!statusesResponse.ok) {
    throw new Error("Unable to load board workflow");
  }

  if (!taskData.ok) {
    throw new Error("Unable to load board tasks");
  }

  const statusData = (await statusesResponse.json()) as StatusListResponse;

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
