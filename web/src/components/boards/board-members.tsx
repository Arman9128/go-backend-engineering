"use client";

import { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";

export type BoardRole = "owner" | "editor" | "viewer" | "admin";
type AssignableRole = "editor" | "viewer";

type BoardMember = {
  user_id: string;
  email: string;
  name: string;
  role: Exclude<BoardRole, "admin">;
  created_at: string;
};

type BoardMembersProps = {
  boardId: number;
  role: BoardRole;
  currentUserId: string;
  onClose: () => void;
};

export const roleLabels: Record<BoardRole, string> = {
  owner: "Owner",
  editor: "Editor",
  viewer: "Viewer",
  admin: "Admin",
};

async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}

export default function BoardMembers({
  boardId,
  role,
  currentUserId,
  onClose,
}: BoardMembersProps) {
  const router = useRouter();
  const canManage = role === "owner" || role === "admin";
  const [members, setMembers] = useState<BoardMember[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [email, setEmail] = useState("");
  const [newRole, setNewRole] = useState<AssignableRole>("editor");

  const request = useCallback(
    async (path: string, init: RequestInit, fallback: string) => {
      const response = await fetch(`/api/boards/${boardId}/members${path}`, {
        ...init,
        headers: init.body
          ? { "Content-Type": "application/json" }
          : undefined,
      });
      if (response.status === 401) {
        router.replace("/login");
        return null;
      }
      if (!response.ok) {
        throw new Error(await readError(response, fallback));
      }
      return response;
    },
    [boardId, router],
  );

  const fetchMembers = useCallback(async (): Promise<BoardMember[] | null> => {
    const response = await request("", { method: "GET" }, "Unable to load members");
    if (!response) return null;
    const data = (await response.json()) as { items: BoardMember[] };
    return data.items;
  }, [request]);

  // Load the members when the panel opens; ignore a response that arrives
  // after it has closed.
  useEffect(() => {
    let active = true;
    fetchMembers().then(
      (items) => {
        if (active && items) setMembers(items);
      },
      (loadError: unknown) => {
        if (active) {
          setError(loadError instanceof Error ? loadError.message : "Unable to load members");
        }
      },
    );
    return () => {
      active = false;
    };
  }, [fetchMembers]);

  async function reload() {
    const items = await fetchMembers();
    if (items) setMembers(items);
  }

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(null);
    try {
      await action();
    } catch (actionError) {
      setError(actionError instanceof Error ? actionError.message : "Request failed");
    } finally {
      setBusy(false);
    }
  }

  function addMember(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void run(async () => {
      const response = await request(
        "",
        { method: "POST", body: JSON.stringify({ email: email.trim(), role: newRole }) },
        "Unable to add member",
      );
      if (!response) return;
      setEmail("");
      await reload();
    });
  }

  function changeRole(member: BoardMember, role: AssignableRole) {
    void run(async () => {
      const response = await request(
        `/${member.user_id}`,
        { method: "PATCH", body: JSON.stringify({ role }) },
        "Unable to change role",
      );
      if (!response) return;
      await reload();
    });
  }

  function removeMember(member: BoardMember) {
    const leaving = member.user_id === currentUserId;
    const question = leaving
      ? "Leave this board? You will lose access to its tasks."
      : `Remove ${member.email} from this board?`;
    if (!window.confirm(question)) return;

    void run(async () => {
      const response = await request(
        `/${member.user_id}`,
        { method: "DELETE" },
        leaving ? "Unable to leave the board" : "Unable to remove member",
      );
      if (!response) return;
      if (leaving) {
        router.push("/boards");
        router.refresh();
        return;
      }
      await reload();
    });
  }

  return (
    <aside className="board-members" aria-label="Board members">
      <header className="board-members-header">
        <h2>Members</h2>
        <button type="button" className="board-members-close" onClick={onClose}>
          Close
        </button>
      </header>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {canManage && (
        <form className="board-members-form" onSubmit={addMember}>
          <input
            type="email"
            required
            placeholder="Email of a registered user"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            disabled={busy}
            aria-label="Member email"
          />
          <select
            value={newRole}
            onChange={(event) => setNewRole(event.target.value as AssignableRole)}
            disabled={busy}
            aria-label="Member role"
          >
            <option value="editor">Editor</option>
            <option value="viewer">Viewer</option>
          </select>
          <button type="submit" disabled={busy || email.trim() === ""}>
            Add
          </button>
        </form>
      )}

      {members === null && !error && <p className="board-members-empty">Loading…</p>}

      {members && (
        <ul className="board-members-list">
          {members.map((member) => {
            const isOwner = member.role === "owner";
            const isSelf = member.user_id === currentUserId;
            return (
              <li key={member.user_id}>
                <div className="board-members-identity">
                  <strong>
                    {member.name || member.email}
                    {isSelf && <span className="board-members-you"> (you)</span>}
                  </strong>
                  <span>{member.email}</span>
                </div>

                {canManage && !isOwner ? (
                  <select
                    value={member.role}
                    onChange={(event) =>
                      changeRole(member, event.target.value as AssignableRole)
                    }
                    disabled={busy}
                    aria-label={`Role of ${member.email}`}
                  >
                    <option value="editor">Editor</option>
                    <option value="viewer">Viewer</option>
                  </select>
                ) : (
                  <span className={`board-role-badge board-role-${member.role}`}>
                    {roleLabels[member.role]}
                  </span>
                )}

                {!isOwner && (canManage || isSelf) && (
                  <button
                    type="button"
                    className="board-members-remove"
                    onClick={() => removeMember(member)}
                    disabled={busy}
                  >
                    {isSelf ? "Leave" : "Remove"}
                  </button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </aside>
  );
}
