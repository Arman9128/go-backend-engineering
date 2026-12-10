import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { notFound, redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import ProjectView from "@/components/projects/project-view";
import type {
  ProjectAnalytics,
  ProjectBoard,
  ProjectDetails,
} from "@/components/projects/types";

type RouteContext = {
  params: Promise<{ id: string }>;
};

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

async function ProjectPage({ params }: RouteContext) {
  const { id } = await params;
  if (!/^[1-9]\d*$/.test(id)) {
    notFound();
  }

  const cookieStore = await cookies();
  const headers = {
    cookie: cookieStore
      .getAll()
      .map(({ name, value }) => `${name}=${value}`)
      .join("; "),
  };

  const authResponse = await goAPI("/auth/me", { headers });
  if (authResponse.status === 401) {
    redirect("/login");
  }
  if (!authResponse.ok) {
    throw new Error("Unable to verify the current session");
  }
  const user = (await authResponse.json()) as UserResponse;

  const [projectResponse, analyticsResponse] = await Promise.all([
    goAPI(`/projects/${id}`, { headers }),
    goAPI(`/projects/${id}/analytics`, { headers }),
  ]);
  if (projectResponse.status === 401 || analyticsResponse.status === 401) {
    redirect("/login");
  }
  if (projectResponse.status === 404 || analyticsResponse.status === 404) {
    notFound();
  }
  if (!projectResponse.ok || !analyticsResponse.ok) {
    throw new Error("Unable to load the project");
  }
  const project = (await projectResponse.json()) as ProjectDetails;
  const analytics = (await analyticsResponse.json()) as ProjectAnalytics;

  // Boards the manager can add: the project owner's boards not already in
  // this project. A board in another project moves here when added.
  let candidates: ProjectBoard[] = [];
  if (project.can_manage) {
    const boardsResponse = await goAPI("/boards", { headers });
    if (boardsResponse.ok) {
      const { items } = (await boardsResponse.json()) as { items: ProjectBoard[] };
      candidates = items.filter(
        (board) =>
          board.owner_id === project.owner_id && board.project?.id !== project.id,
      );
    }
  }

  await connection();

  return (
    <DashboardLayout user={user} activeNav="projects" breadcrumb={`Projects / ${project.name}`}>
      <ProjectView project={project} analytics={analytics} candidates={candidates} />
    </DashboardLayout>
  );
}

export default function Page(props: RouteContext) {
  return (
    <Suspense fallback={<main className="auth-page">Loading project...</main>}>
      <ProjectPage {...props} />
    </Suspense>
  );
}
