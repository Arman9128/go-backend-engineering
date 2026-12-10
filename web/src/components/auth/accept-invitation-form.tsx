"use client";

import { useState, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";

export type InvitationDetails = {
  email: string;
  board_id: number;
  board_name: string;
  role: "editor" | "viewer";
  inviter_name: string;
  expires_at: string;
};

const roleDescriptions = {
  editor: "an editor, who can create and change tasks",
  viewer: "a viewer, who can read the board",
};

/**
 * AcceptInvitationForm creates the invited person's account with the
 * invitation's email and opens the board they were invited to.
 */
export default function AcceptInvitationForm({
  token,
  invitation,
}: {
  token: string;
  invitation: InvitationDetails;
}) {
  const router = useRouter();
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (password !== confirmation) {
      setError("The passwords do not match.");
      return;
    }
    setError("");
    setSubmitting(true);
    try {
      const response = await fetch(`/api/invitations/${token}/accept`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: name.trim(), password }),
      });
      const data = (await response.json().catch(() => ({}))) as {
        error?: string;
        board_id?: number;
      };
      if (!response.ok) {
        setError(data.error ?? "Unable to accept the invitation. Please try again.");
        setSubmitting(false);
        return;
      }
      router.replace(`/boards/${data.board_id ?? invitation.board_id}`);
      router.refresh();
    } catch {
      setError("Unable to connect. Please try again.");
      setSubmitting(false);
    }
  }

  return (
    <main className="auth-page">
      <section className="auth-card">
        <Link className="brand auth-brand" href="/">
          <span className="brand-mark" aria-hidden="true">T</span>
          <span>Task<span className="brand-light">Platform</span></span>
        </Link>

        <div className="auth-heading">
          <h1>Join {invitation.board_name}</h1>
          <p>Create your account to accept the invitation.</p>
        </div>

        <p className="invite-summary">
          <strong>{invitation.inviter_name || "A board owner"}</strong> invited you to the board{" "}
          <strong>{invitation.board_name}</strong> as {roleDescriptions[invitation.role]}.
        </p>

        <form className="auth-form" onSubmit={handleSubmit}>
          <label>
            Email address
            <input type="email" value={invitation.email} readOnly autoComplete="email" />
          </label>

          <label>
            Full name
            <input
              type="text"
              name="name"
              autoComplete="name"
              required
              maxLength={120}
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="Your name"
              autoFocus
            />
          </label>

          <label>
            Password
            <input
              type="password"
              name="password"
              autoComplete="new-password"
              required
              minLength={12}
              maxLength={128}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              placeholder="At least 12 characters"
            />
          </label>

          <label>
            Repeat the password
            <input
              type="password"
              name="confirmation"
              autoComplete="new-password"
              required
              minLength={12}
              maxLength={128}
              value={confirmation}
              onChange={(event) => setConfirmation(event.target.value)}
            />
          </label>

          {error && (
            <p className="auth-error" role="alert">
              {error}
            </p>
          )}

          <button className="primary-button auth-submit" type="submit" disabled={submitting}>
            {submitting ? "Please wait..." : "Create account and join"}
          </button>
        </form>

        <p className="auth-switch">
          Already have an account? <Link href="/login">Sign in</Link>
        </p>
      </section>
    </main>
  );
}
