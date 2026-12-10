import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import BoardsOverview from "@/components/boards/boards-overview";
import { BOARDS_PAGE_SIZE } from "@/components/boards/boards-pagination";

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
  project: { id: number; name: string } | null;
};

type BoardPageResponse = {
  items: BoardItem[];
  total: number;
};

type PageProps = {
  searchParams: Promise<{ page?: string | string[] }>;
};

async function BoardsPage({ searchParams }: PageProps) {
  const { page: pageParam } = await searchParams;
  const requestedPage =
    typeof pageParam === "string" && /^[1-9]\d{0,5}$/.test(pageParam)
      ? Number(pageParam)
      : 1;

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

  const offset = (requestedPage - 1) * BOARDS_PAGE_SIZE;
  const boardsResponse = await goAPI(
    `/boards?limit=${BOARDS_PAGE_SIZE}&offset=${offset}`,
    { headers },
  );

  if (boardsResponse.status === 401) {
    redirect("/login");
  }

  if (!boardsResponse.ok) {
    throw new Error("Unable to load boards");
  }

  const boardData = (await boardsResponse.json()) as BoardPageResponse;

  await connection();

  return (
    <DashboardLayout
      user={user}
      activeNav="boards"
      breadcrumb="Boards"
    >
      <BoardsOverview
        initialBoards={boardData.items}
        initialTotal={boardData.total}
        initialPage={requestedPage}
      />
    </DashboardLayout>
  );
}

export default function Page(props: PageProps) {
  return (
    <Suspense fallback={<main className="auth-page">Loading boards...</main>}>
      <BoardsPage {...props} />
    </Suspense>
  );
}
