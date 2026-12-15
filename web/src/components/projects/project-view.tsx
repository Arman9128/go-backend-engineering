"use client";

import { useEffect, useState, useTransition, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faArrowLeft,
  faLayerGroup,
  faPen,
  faPlus,
  faTrashCan,
  faXmark,
} from "@fortawesome/free-solid-svg-icons";
import ProjectAnalyticsView from "@/components/projects/project-analytics";
import { Select } from "@/components/ui/select";
import { readError } from "@/lib/api-error";
import {
  type ProjectAnalytics,
  type ProjectBoard,
  type ProjectDetails,
} from "@/components/projects/types";

type Dialog = "edit" | "delete" | null;

/**
 * ProjectView shows a project's boards and analytics. Its owner, or an
 * administrator, can edit and delete the project and add or remove boards.
 * The data comes from the server page; after a change, router.refresh()
 * loads it again.
 */
export default function ProjectView({
  project,
  analytics,
  candidates,
}: {
  project: ProjectDetails;
  analytics: ProjectAnalytics;
  candidates: ProjectBoard[];
}) {
  const router = useRouter();
  const [refreshing, startRefresh] = useTransition();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [selectedBoard, setSelectedBoard] = useState("");

  const [dialog, setDialog] = useState<Dialog>(null);
  const [nameValue, setNameValue] = useState(project.name);
  const [descriptionValue, setDescriptionValue] = useState(project.description);
  const [dialogError, setDialogError] = useState<string | null>(null);

  const working = busy || refreshing;

  useEffect(() => {
    if (!dialog) return;
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape" && !busy) setDialog(null);
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [dialog, busy]);

  // send runs one request and reports whether it succeeded.
  async function send(
    url: string,
    init: RequestInit,
    fallback: string,
    report: (message: string) => void,
  ): Promise<boolean> {
    setBusy(true);
    try {
      const response = await fetch(url, init);
      if (response.status === 401) {
        router.replace("/login");
        return false;
      }
      if (!response.ok) {
        report(await readError(response, fallback));
        return false;
      }
      return true;
    } catch {
      report(fallback);
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function setBoardProject(boardID: number, projectID: number | null) {
    setError(null);
    const ok = await send(
      `/api/boards/${boardID}/project`,
      {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ project_id: projectID }),
      },
      projectID === null ? "Unable to remove the board" : "Unable to add the board",
      setError,
    );
    if (ok) {
      setSelectedBoard("");
      startRefresh(() => router.refresh());
    }
  }

  function addBoard(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selectedBoard || working) return;
    void setBoardProject(Number(selectedBoard), project.id);
  }

  function openDialog(kind: "edit" | "delete") {
    setNameValue(project.name);
    setDescriptionValue(project.description);
    setDialogError(null);
    setDialog(kind);
  }

  async function submitDialog(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!dialog || busy) return;

    if (dialog === "delete") {
      const ok = await send(
        `/api/projects/${project.id}`,
        { method: "DELETE" },
        "Unable to delete the project",
        setDialogError,
      );
      if (ok) router.push("/projects");
      return;
    }

    const changes: { name?: string; description?: string } = {};
    if (nameValue.trim() !== project.name) changes.name = nameValue.trim();
    if (descriptionValue.trim() !== project.description) {
      changes.description = descriptionValue.trim();
    }
    if (Object.keys(changes).length === 0) {
      setDialog(null);
      return;
    }
    const ok = await send(
      `/api/projects/${project.id}`,
      {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(changes),
      },
      "Unable to save the project",
      setDialogError,
    );
    if (ok) {
      setDialog(null);
      startRefresh(() => router.refresh());
    }
  }

  return (
    <div className="boards-page project-page">
      <Link className="project-back-link" href="/projects">
        <FontAwesomeIcon icon={faArrowLeft} /> All projects
      </Link>

      <section className="boards-heading">
        <div>
          <div className="eyebrow">PROJECT</div>
          <h1>{project.name}</h1>
          <p className="page-subtitle">
            {project.description || "No description yet."}
          </p>
        </div>

        {project.can_manage && (
          <div className="project-heading-actions">
            <button type="button" onClick={() => openDialog("edit")}>
              <FontAwesomeIcon icon={faPen} /> Edit
            </button>
            <button type="button" className="danger" onClick={() => openDialog("delete")}>
              <FontAwesomeIcon icon={faTrashCan} /> Delete
            </button>
          </div>
        )}
      </section>

      <ProjectAnalyticsView analytics={analytics} />

      <section className="project-boards" aria-busy={working}>
        <header className="project-section-header">
          <div>
            <h2>Boards</h2>
            <p>
              {project.boards.length === 0
                ? "No boards you can open are in this project yet."
                : `${project.boards.length} ${project.boards.length === 1 ? "board" : "boards"} you can open.`}
            </p>
          </div>

          {project.can_manage && (
            <form className="boards-create-form" onSubmit={addBoard}>
              <Select
                className="boards-create-select"
                value={selectedBoard}
                onChange={setSelectedBoard}
                options={candidates.map((board) => ({
                  value: String(board.id),
                  label: board.project
                    ? `${board.name} (moves from ${board.project.name})`
                    : board.name,
                }))}
                placeholder={
                  candidates.length === 0 ? "No boards to add" : "Choose a board…"
                }
                aria-label="Board to add"
                disabled={candidates.length === 0 || working}
              />
              <button type="submit" disabled={!selectedBoard || working}>
                <FontAwesomeIcon icon={faPlus} />
                Add board
              </button>
            </form>
          )}
        </header>

        {error && (
          <p className="boards-error" role="alert">
            {error}
          </p>
        )}

        {project.boards.length > 0 && (
          <ul className="project-board-list">
            {project.boards.map((board) => (
              <li key={board.id}>
                <span className="project-board-icon">
                  <FontAwesomeIcon icon={faLayerGroup} />
                </span>
                <Link href={`/boards/${board.id}`}>{board.name}</Link>
                {board.role !== "owner" && board.role !== "admin" && (
                  <span className={`board-role-badge board-role-${board.role}`}>
                    {board.role === "editor" ? "Editor" : "Viewer"}
                  </span>
                )}
                <span className="project-board-count">
                  {board.task_count} {board.task_count === 1 ? "task" : "tasks"}
                </span>
                {project.can_manage && (
                  <button
                    type="button"
                    onClick={() => void setBoardProject(board.id, null)}
                    disabled={working}
                    aria-label={`Remove ${board.name} from the project`}
                    title="Remove from project"
                  >
                    <FontAwesomeIcon icon={faXmark} />
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      {dialog && (
        <div
          className="task-modal-backdrop"
          onMouseDown={(event) => {
            if (event.target === event.currentTarget && !busy) setDialog(null);
          }}
        >
          <div
            className="task-modal board-dialog"
            role="dialog"
            aria-modal="true"
            aria-labelledby="project-dialog-title"
          >
            <form onSubmit={submitDialog}>
              <header className="task-modal-header">
                <h2 id="project-dialog-title">
                  {dialog === "edit" ? "Edit project" : "Delete project"}
                </h2>
                <button
                  type="button"
                  className="task-modal-close"
                  onClick={() => setDialog(null)}
                  disabled={busy}
                  aria-label="Close"
                >
                  <FontAwesomeIcon icon={faXmark} />
                </button>
              </header>

              <div className="task-modal-body">
                {dialog === "edit" ? (
                  <>
                    <label className="task-modal-field">
                      <span>Name</span>
                      <input
                        value={nameValue}
                        onChange={(event) => setNameValue(event.target.value)}
                        maxLength={100}
                        autoFocus
                        required
                      />
                    </label>
                    <label className="task-modal-field">
                      <span>Description</span>
                      <textarea
                        value={descriptionValue}
                        onChange={(event) => setDescriptionValue(event.target.value)}
                        maxLength={1000}
                        rows={4}
                      />
                    </label>
                  </>
                ) : (
                  <p className="board-dialog-warning">
                    Delete <strong>{project.name}</strong>? Its boards are kept and
                    simply leave the project.
                  </p>
                )}

                {dialogError && (
                  <div className="kanban-error" role="alert">
                    {dialogError}
                  </div>
                )}
              </div>

              <footer className="task-modal-footer">
                <button
                  type="button"
                  className="task-modal-secondary"
                  onClick={() => setDialog(null)}
                  disabled={busy}
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  className={dialog === "delete" ? "task-modal-danger" : "task-modal-primary"}
                  disabled={busy || (dialog === "edit" && nameValue.trim() === "")}
                >
                  {dialog === "edit"
                    ? busy ? "Saving…" : "Save"
                    : busy ? "Deleting…" : "Delete project"}
                </button>
              </footer>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
