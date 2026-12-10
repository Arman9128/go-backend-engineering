"use client";

import { useEffect, useState } from "react";
import type { TaskAssignee } from "@/components/boards/use-board-live-updates";

// AssignableMember is a board member who may be assigned tasks: the API
// accepts owners and editors only.
export type AssignableMember = TaskAssignee;

type MemberResponse = {
  user_id: string;
  email: string;
  name: string;
  role: "owner" | "editor" | "viewer";
};

const avatarColors = ["#5b67e8", "#2f9e6b", "#d97706", "#0891b2", "#8b5cf6", "#d14343", "#4b5563"];

export function assigneeLabel(assignee: TaskAssignee): string {
  return assignee.name || assignee.email;
}

function initials(assignee: TaskAssignee): string {
  const words = assigneeLabel(assignee).split(/[\s@._-]+/).filter(Boolean);
  const letters = words.length > 1 ? words[0][0] + words[1][0] : (words[0] ?? "?").slice(0, 2);
  return letters.toUpperCase();
}

function avatarColor(id: string): string {
  let hash = 0;
  for (const char of id) hash = (hash * 31 + char.charCodeAt(0)) | 0;
  return avatarColors[Math.abs(hash) % avatarColors.length];
}

export function AssigneeAvatar({
  assignee,
  size = 24,
  role = "Assignee",
}: {
  assignee: TaskAssignee;
  size?: number;
  // Who the person is to the task, for the tooltip, e.g. "Author".
  role?: string;
}) {
  return (
    <span
      className="assignee-avatar"
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * 0.42),
        background: avatarColor(assignee.id),
      }}
      title={`${role}: ${assigneeLabel(assignee)}`}
      aria-label={`${role}: ${assigneeLabel(assignee)}`}
    >
      {initials(assignee)}
    </span>
  );
}

/**
 * useAssignableMembers loads the board's owners and editors. It returns
 * null while loading and an error message if loading failed.
 */
export function useAssignableMembers(
  boardId: number,
  enabled: boolean,
): { members: AssignableMember[] | null; error: string | null } {
  const [state, setState] = useState<{
    members: AssignableMember[] | null;
    error: string | null;
  }>({ members: null, error: null });

  useEffect(() => {
    if (!enabled) return;
    let active = true;

    fetch(`/api/boards/${boardId}/members`, { cache: "no-store" })
      .then(async (response) => {
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        const data = (await response.json()) as { items: MemberResponse[] };
        if (!active) return;
        setState({
          members: data.items
            .filter((member) => member.role !== "viewer")
            .map((member) => ({
              id: member.user_id,
              name: member.name,
              email: member.email,
            })),
          error: null,
        });
      })
      .catch((loadError: unknown) => {
        if (!active) return;
        setState({
          members: [],
          error: `Unable to load board members (${
            loadError instanceof Error ? loadError.message : "network error"
          }).`,
        });
      });

    return () => {
      active = false;
    };
  }, [boardId, enabled]);

  return state;
}
