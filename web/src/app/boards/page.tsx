import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import BoardsOverview from "@/components/boards/boards-overview";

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

async function BoardsPage() {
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

  await connection();

  return (
    <DashboardLayout
      user={user}
      activeNav="boards"
      breadcrumb="Boards"
    >
      <BoardsOverview initialBoards={boardData.items} />
    </DashboardLayout>
  );
}

export default function Page() {
  return (
    <Suspense fallback={<main className="auth-page">Loading boards...</main>}>
      <BoardsPage />
    </Suspense>
  );
}
