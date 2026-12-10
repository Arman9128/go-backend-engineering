import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { notFound, redirect } from "next/navigation";
import { goAPI } from "@/lib/server/go-api";
import DashboardLayout from "@/components/dashboard/dashboard-layout";
import JobsDashboard from "@/components/jobs/jobs-dashboard";
import type { JobSnapshot } from "@/components/jobs/types";

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

async function JobsPage() {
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

  // The page covers every user's events, so only administrators see it.
  if (user.role !== "admin") {
    notFound();
  }

  const jobsResponse = await goAPI("/admin/jobs", { headers });
  if (jobsResponse.status === 401) {
    redirect("/login");
  }
  if (jobsResponse.status === 403) {
    notFound();
  }
  if (!jobsResponse.ok) {
    throw new Error("Unable to load the job status");
  }
  const snapshot = (await jobsResponse.json()) as JobSnapshot;

  await connection();

  return (
    <DashboardLayout user={user} activeNav="jobs" breadcrumb="Background jobs">
      <JobsDashboard initialSnapshot={snapshot} />
    </DashboardLayout>
  );
}

export default function Page() {
  return (
    <Suspense fallback={<main className="auth-page">Loading job status...</main>}>
      <JobsPage />
    </Suspense>
  );
}
