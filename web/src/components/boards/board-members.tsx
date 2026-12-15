"use client";

import { useCallback, useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faXmark } from "@fortawesome/free-solid-svg-icons";
import { readError } from "@/lib/api-error";

export type BoardRole = "owner" | "editor" | "viewer" | "admin";
type AssignableRole = "editor" | "viewer";

type BoardMember = {
  user_id: string;
  email: string;
  name: string;
  role: Exclude<BoardRole, "admin">;
  created_at: string;
};

type BoardInvitation = {
  id: number;
  email: string;
  role: AssignableRole;
  invited_by_name: string;
  created_at: string;
  expires_at: string;
};

const invitationDate = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
});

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
  const [invitations, setInvitations] = useState<BoardInvitation[]>([]);
  const [invitationsEnabled, setInvitationsEnabled] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const request = useCallback(
    async (path: string, init: RequestInit, fallback: string, collection = "members") => {
      const response = await fetch(`/api/boards/${boardId}/${collection}${path}`, {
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

  // Pending invitations are only visible to those who manage members.
  const fetchInvitations = useCallback(async () => {
    if (!canManage) return null;
    const response = await request("", { method: "GET" }, "Unable to load invitations", "invitations");
    if (!response) return null;
    return (await response.json()) as { items: BoardInvitation[]; enabled: boolean };
  }, [canManage, request]);

  // Load the members when the panel opens; ignore a response that arrives
  // after it has closed.
  useEffect(() => {
    let active = true;
    fetchInvitations().then(
      (data) => {
        if (active && data) {
          setInvitations(data.items);
          setInvitationsEnabled(data.enabled);
        }
      },
      (loadError: unknown) => {
        if (active) {
          setError(loadError instanceof Error ? loadError.message : "Unable to load invitations");
        }
      },
    );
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
  }, [fetchMembers, fetchInvitations]);

  async function reload() {
    const items = await fetchMembers();
    if (items) setMembers(items);
  }

  async function reloadInvitations() {
    const data = await fetchInvitations().catch(() => null);
    if (data) {
      setInvitations(data.items);
      setInvitationsEnabled(data.enabled);
    }
  }

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setError(null);
    setNotice(null);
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
      const address = email.trim();
      let response: Response | null;
      try {
        response = await request(
          "",
          { method: "POST", body: JSON.stringify({ email: address, role: newRole }) },
          "Unable to add member",
        );
      } finally {
        // A failed email still leaves an invitation that can be resent.
        await reloadInvitations();
      }
      if (!response) return;
      setEmail("");
      if (response.status === 202) {
        setNotice(`Invitation sent to ${address}.`);
        return;
      }
      await reload();
    });
  }

  function resendInvitation(invitation: BoardInvitation) {
    void run(async () => {
      try {
        const response = await request(
          `/${invitation.id}/resend`,
          { method: "POST" },
          "Unable to resend the invitation",
          "invitations",
        );
        if (!response) return;
        setNotice(`A new invitation link was sent to ${invitation.email}.`);
      } finally {
        await reloadInvitations();
      }
    });
  }

  function revokeInvitation(invitation: BoardInvitation) {
    if (!window.confirm(`Revoke the invitation for ${invitation.email}? Its link will stop working.`)) return;
    void run(async () => {
      try {
        await request(`/${invitation.id}`, { method: "DELETE" }, "Unable to revoke the invitation", "invitations");
      } finally {
        await reloadInvitations();
      }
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
        <button
          type="button"
          className="board-panel-close"
          aria-label="Close"
          title="Close"
          onClick={onClose}
        >
          <FontAwesomeIcon icon={faXmark} />
        </button>
      </header>

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {notice && (
        <div className="board-members-notice" role="status">
          {notice}
        </div>
      )}

      {canManage && (
        <form className="board-members-form" onSubmit={addMember}>
          <input
            type="email"
            required
            placeholder={invitationsEnabled ? "Email address" : "Email of a registered user"}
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
      {canManage && invitationsEnabled && (
        <p className="board-members-hint">
          Someone without an account gets an email invitation to sign up and join.
        </p>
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

      {canManage && invitations.length > 0 && (
        <section className="board-invitations" aria-label="Pending invitations">
          <h3>Pending invitations</h3>
          <ul className="board-members-list">
            {invitations.map((invitation) => {
              // Compared at render: a stale label only lasts until the
              // panel re-renders.
              // eslint-disable-next-line react-hooks/purity
              const expired = new Date(invitation.expires_at).getTime() <= Date.now();
              return (
                <li key={invitation.id}>
                  <div className="board-members-identity">
                    <strong>{invitation.email}</strong>
                    <span className={expired ? "board-invitation-expired" : undefined}>
                      {roleLabels[invitation.role]} ·{" "}
                      {expired
                        ? "link expired"
                        : `expires ${invitationDate.format(new Date(invitation.expires_at))}`}
                    </span>
                  </div>
                  <button
                    type="button"
                    className="board-members-remove"
                    onClick={() => resendInvitation(invitation)}
                    disabled={busy || !invitationsEnabled}
                  >
                    Resend
                  </button>
                  <button
                    type="button"
                    className="board-members-remove"
                    onClick={() => revokeInvitation(invitation)}
                    disabled={busy}
                  >
                    Revoke
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
      )}
    </aside>
  );
}
