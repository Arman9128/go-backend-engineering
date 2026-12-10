import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import ProjectsOverview from "@/components/projects/projects-overview";
import type { ProjectItem } from "@/components/projects/types";

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

async function ProjectsPage() {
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

  const projectsResponse = await goAPI("/projects", { headers });
  if (projectsResponse.status === 401) {
    redirect("/login");
  }
  if (!projectsResponse.ok) {
    throw new Error("Unable to load projects");
  }
  const { items } = (await projectsResponse.json()) as { items: ProjectItem[] };

  await connection();

  return (
    <DashboardLayout user={user} activeNav="projects" breadcrumb="Projects">
      <ProjectsOverview initialProjects={items} />
    </DashboardLayout>
  );
}

export default function Page() {
  return (
    <Suspense fallback={<main className="auth-page">Loading projects...</main>}>
      <ProjectsPage />
    </Suspense>
  );
}
