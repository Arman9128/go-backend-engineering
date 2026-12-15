import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import TaskArchive, { type ArchiveBoard } from "@/components/archive/task-archive";

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

type BoardListResponse = {
  items: ArchiveBoard[];
};

type SearchParam = string | string[] | undefined;

type PageProps = {
  searchParams: Promise<{ board?: SearchParam; page?: SearchParam; q?: SearchParam }>;
};

// The API accepts search terms of at most this many characters.
const MAX_SEARCH_LENGTH = 200;

function single(value: SearchParam): string | undefined {
  return typeof value === "string" ? value : undefined;
}

async function ArchivePage({ searchParams }: PageProps) {
  const params = await searchParams;
  const boardParam = single(params.board);
  const pageParam = single(params.page);
  const requestedPage =
    pageParam !== undefined && /^[1-9]\d{0,5}$/.test(pageParam) ? Number(pageParam) : 1;
  const requestedSearch = (single(params.q) ?? "").trim().slice(0, MAX_SEARCH_LENGTH).trim();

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

  // Every board the user can open, as the dashboard loads them.
  const boardsResponse = await goAPI("/boards", { headers });

  if (boardsResponse.status === 401) {
    redirect("/login");
  }

  if (!boardsResponse.ok) {
    throw new Error("Unable to load boards");
  }

  const boardData = (await boardsResponse.json()) as BoardListResponse;
  const boards = boardData.items.map(({ id, name, is_default, role }) => ({
    id,
    name,
    is_default,
    role,
  }));

  // An unknown or inaccessible board falls back to the default board.
  const requestedBoard =
    boardParam !== undefined && /^[1-9]\d{0,17}$/.test(boardParam)
      ? boards.find((board) => board.id === Number(boardParam))
      : undefined;
  const initialBoard =
    requestedBoard ?? boards.find((board) => board.is_default) ?? boards[0];

  await connection();

  return (
    <DashboardLayout user={user} activeNav="archive" breadcrumb="Archive">
      <TaskArchive
        boards={boards}
        initialBoardId={initialBoard?.id ?? null}
        initialPage={requestedPage}
        initialSearch={requestedSearch}
      />
    </DashboardLayout>
  );
}

export default function Page(props: PageProps) {
  return (
    <Suspense fallback={<main className="auth-page">Loading archive...</main>}>
      <ArchivePage {...props} />
    </Suspense>
  );
}
