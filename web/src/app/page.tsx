import { Suspense } from "react";
import { connection } from "next/server";
import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import Link from "next/link";
import { goAPI } from "@/lib/server/go-api";
import CreateTaskForm from "@/components/tasks/create-task-form";

type UserResponse = {
  id: string;
  email: string;
  name: string;
  role: string;
};

type TaskItem = {
  id: number;
  name: string;
  status: "pending" | "processing" | "completed" | "failed" | "rejected";
  created_at: string;
  tags: string[];
};

type TaskListResponse = {
  items: TaskItem[];
  total: number;
  limit: number;
  offset: number;
};

function Icon({ name }: { name: string }) {
  const paths: Record<string, string> = {
    grid: "M3 3h7v7H3z M14 3h7v7h-7z M14 14h7v7h-7z M3 14h7v7H3z",
    tasks: "M9 5h11 M9 12h11 M9 19h11 M4 5h.01 M4 12h.01 M4 19h.01",
    users: "M16 21v-2a4 4 0 0 0-4-4H8a4 4 0 0 0-4 4v2 M10 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8 M20 8v6 M23 11h-6",
    chart: "M3 3v18h18 M18 17V9 M13 17V5 M8 17v-3",
    settings: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8 M19.4 15a1.7 1.7 0 0 0 .34 1.88l.06.06-1.7 2.94-.08-.02a1.7 1.7 0 0 0-1.77.43l-.05.06h-3.4l-.05-.06a1.7 1.7 0 0 0-1.77-.43l-.08.02-1.7-2.94.06-.06A1.7 1.7 0 0 0 9.6 15l-.08-.03v-3.4l.08-.03a1.7 1.7 0 0 0-.34-1.88l-.06-.06 1.7-2.94.08.02a1.7 1.7 0 0 0 1.77-.43l.05-.06h3.4l.05.06a1.7 1.7 0 0 0 1.77.43l.08-.02 1.7 2.94-.06.06A1.7 1.7 0 0 0 19.6 12l.08.03v3.4z",
    bell: "M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9 M10 21h4",
    search: "M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16 M21 21l-4.35-4.35",
    clock: "M12 8v4l3 2 M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0",
    check: "M20 6 9 17l-5-5",
    alert: "M12 9v4 M12 17h.01 M10.3 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.7 3.86a2 2 0 0 0-3.4 0z",
    arrow: "M7 17 17 7 M7 7h10v10",
    more: "M12 5h.01 M12 12h.01 M12 19h.01",
  };

  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={paths[name] ?? paths.grid} />
    </svg>
  );
}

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

  const tasksResponse = await goAPI("/tasks?limit=20&offset=0", {
    headers: {
      cookie: cookieHeader,
    },
  });

  if (tasksResponse.status === 401) {
    redirect("/login");
  }

  if (!tasksResponse.ok) {
    throw new Error("Unable to load tasks");
  }

  const taskData = (await tasksResponse.json()) as TaskListResponse;
  const tasks = taskData.items;

  const stats = [
    {
      label: "Total tasks",
      value: String(taskData.total),
      note: "in your workspace",
      icon: "grid",
      color: "blue",
    },
    {
      label: "In progress",
      value: String(tasks.filter((task) => task.status === "processing").length),
      note: `of latest ${tasks.length} tasks`,
      icon: "clock",
      color: "orange",
    },
    {
      label: "Completed",
      value: String(tasks.filter((task) => task.status === "completed").length),
      note: `of latest ${tasks.length} tasks`,
      icon: "check",
      color: "green",
    },
    {
      label: "Failed tasks",
      value: String(tasks.filter((task) => task.status === "failed").length),
      note: `of latest ${tasks.length} tasks`,
      icon: "alert",
      color: "red",
    },
  ];

  await connection();

  const userInitials = user.name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((part) => part[0]?.toUpperCase() ?? "")
    .join("");

  return (
    <div className="dashboard">
      <aside className="sidebar">
        <Link className="brand" href="/">
          <span className="brand-mark"><Icon name="grid" /></span>
          <span>Task<span className="brand-light">Platform</span></span>
        </Link>

        <div className="sidebar-label">WORKSPACE</div>
        <nav className="nav-list" aria-label="Main navigation">
          <Link className="nav-item active" href="/"><Icon name="grid" />Overview</Link>
          <a className="nav-item" href="#tasks"><Icon name="tasks" />Tasks<span className="nav-count">{taskData.total}</span></a>
        </nav>

        <div className="sidebar-bottom">
          <div className="plan-card">
            <div className="plan-icon">✦</div>
            <strong>Task Platform</strong>
            <p>Your workspace is up and running.</p>
            <div className="plan-status"><span /> System operational</div>
          </div>
          <div className="sidebar-user">
            <div className="avatar avatar-purple">{userInitials || "U"}</div>
            <div className="user-details"><strong>{user.name}</strong><span>{user.role}</span></div>
            <span className="user-menu">···</span>
          </div>
        </div>
      </aside>

      <main className="main-content">
        <header className="topbar">
          <div className="breadcrumbs"><span>Workspace</span><span className="crumb-divider">/</span><strong>Overview</strong></div>
          <div className="topbar-actions">
            <div className="avatar avatar-purple top-avatar">{userInitials || "U"}</div>
          </div>
        </header>

        <div className="page-content">
          <section className="welcome-row">
            <div>
              <div className="eyebrow">{new Intl.DateTimeFormat("en-US", { weekday: "long", month: "long", day: "numeric", year: "numeric" }).format(new Date()).toUpperCase()}</div>
              <h1>Welcome back, {user.name} <span>✦</span></h1>
              <p className="page-subtitle">Here&apos;s an overview of your workspace tasks.</p>
            </div>
          </section>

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
              <div><h2>Recent tasks</h2><p>Latest {tasks.length} of {taskData.total} tasks</p></div>
              <CreateTaskForm />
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

          <footer className="footer"><span>© 2026 Task Platform</span><span><i /> All systems operational</span></footer>
        </div>
      </main>
    </div>
  );
}

export default function Home() {
  return (
    <Suspense fallback={<main className="auth-page">Loading workspace...</main>}>
      <Dashboard />
    </Suspense>
  );
}
