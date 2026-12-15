import type { ReactNode } from "react";
import Link from "next/link";
import LogoutButton from "@/components/auth/logout-button";

type DashboardUser = {
  name: string;
  role: string;
};

type DashboardLayoutProps = {
  user: DashboardUser;
  activeNav: "overview" | "projects" | "boards" | "tasks" | "archive" | "jobs";
  breadcrumb: string;
  children: ReactNode;
};

function Icon({ name }: { name: string }) {
  const paths: Record<string, string> = {
    grid: "M3 3h7v7H3z M14 3h7v7h-7z M14 14h7v7h-7z M3 14h7v7H3z",
    pulse: "M3 12h4l3-8 4 16 3-8h4",
    folder: "M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
    tasks: "M9 5h11 M9 12h11 M9 19h11 M4 5h.01 M4 12h.01 M4 19h.01",
    archive: "M3 4h18v4H3z M5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8 M10 12h4",
  };

  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={paths[name] ?? paths.grid} />
    </svg>
  );
}

export default function DashboardLayout({
  user,
  activeNav,
  breadcrumb,
  children,
}: DashboardLayoutProps) {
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
          <Link className={`nav-item ${activeNav === "overview" ? "active" : ""}`} href="/">
            <Icon name="grid" />
            Overview
          </Link>

          <Link className={`nav-item ${activeNav === "projects" ? "active" : ""}`} href="/projects">
            <Icon name="folder" />
            Projects
          </Link>

          <Link className={`nav-item ${activeNav === "boards" ? "active" : ""}`} href="/boards">
            <Icon name="grid" />
            Boards
          </Link>

          <Link className={`nav-item ${activeNav === "tasks" ? "active" : ""}`} href="/#tasks">
            <Icon name="tasks" />
            Tasks
          </Link>

          <Link className={`nav-item ${activeNav === "archive" ? "active" : ""}`} href="/archive">
            <Icon name="archive" />
            Archive
          </Link>

          {user.role === "admin" && (
            <Link className={`nav-item ${activeNav === "jobs" ? "active" : ""}`} href="/admin/jobs">
              <Icon name="pulse" />
              Background jobs
            </Link>
          )}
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
            <div className="user-details">
              <strong>{user.name}</strong>
              <span>{user.role}</span>
            </div>
            <LogoutButton />
          </div>
        </div>
      </aside>

      <main className="main-content">
        <header className="topbar">
          <div className="breadcrumbs">
            <span>Workspace</span>
            <span className="crumb-divider">/</span>
            <strong>{breadcrumb}</strong>
          </div>

          <div className="topbar-actions">
            <div className="avatar avatar-purple top-avatar">{userInitials || "U"}</div>
          </div>
        </header>

        <div className="page-content">
          {children}

          <footer className="footer">
            <span>© 2026 Task Platform</span>
            <span><i /> All systems operational</span>
          </footer>
        </div>
      </main>
    </div>
  );
}
