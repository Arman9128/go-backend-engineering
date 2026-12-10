// Shapes of the Go API's project responses. This module has no "use client"
// so server pages can import from it too.

export type ProjectRef = {
  id: number;
  name: string;
};

export type ProjectItem = {
  id: number;
  owner_id: string;
  name: string;
  description: string;
  board_count: number;
  task_count: number;
  can_manage: boolean;
  created_at: string;
  updated_at: string;
};

export type ProjectBoard = {
  id: number;
  name: string;
  owner_id: string;
  is_default: boolean;
  role: "owner" | "editor" | "viewer" | "admin";
  task_count: number;
  project: ProjectRef | null;
  created_at: string;
  updated_at: string;
};

export type ProjectDetails = ProjectItem & {
  boards: ProjectBoard[];
};

export type ProjectAnalytics = {
  task_count: number;
  open_count: number;
  done_count: number;
  overdue_count: number;
  due_soon_count: number;
  unassigned_count: number;
  open_by_priority: Record<string, number>;
  by_board: {
    board_id: number;
    name: string;
    task_count: number;
    done_count: number;
    overdue_count: number;
  }[];
  by_assignee: {
    assignee: { id: string; name: string; email: string };
    open_count: number;
  }[];
  created_by_week: { week_start: string; count: number }[];
};

export const PRIORITY_ORDER = ["highest", "high", "medium", "low", "lowest"] as const;

export async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}
