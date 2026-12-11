"use client";

import { useState, type FormEvent } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faFolderOpen, faLayerGroup, faPlus } from "@fortawesome/free-solid-svg-icons";
import { readError } from "@/lib/api-error";
import type { ProjectItem } from "@/components/projects/types";

/**
 * ProjectsOverview lists the projects the user can see and creates new
 * ones. A project groups boards; it is visible to its owner, administrators
 * and members of any of its boards.
 */
export default function ProjectsOverview({
  initialProjects,
}: {
  initialProjects: ProjectItem[];
}) {
  const router = useRouter();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function createProject(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = name.trim();
    if (!trimmed || creating) return;

    setCreating(true);
    setError(null);
    try {
      const response = await fetch("/api/projects", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: trimmed, description: description.trim() }),
      });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        throw new Error(await readError(response, "Unable to create project"));
      }
      const project = (await response.json()) as ProjectItem;
      router.push(`/projects/${project.id}`);
    } catch (createError) {
      setError(createError instanceof Error ? createError.message : "Unable to create project.");
      setCreating(false);
    }
  }

  const projects = initialProjects;

  return (
    <div className="boards-page">
      <section className="boards-heading">
        <div>
          <div className="eyebrow">YOUR WORKSPACE</div>
          <h1>Projects</h1>
          <p className="page-subtitle">
            Group related boards and follow their progress in one place.
          </p>
        </div>

        <div className="boards-heading-meta">
          <span className="boards-total">{projects.length}</span>
          <span>{projects.length === 1 ? "Project" : "Projects"}</span>
        </div>
      </section>

      <section className="boards-toolbar projects-toolbar">
        <div>
          <h2>New project</h2>
          <p>Create a project, then add your boards to it.</p>
        </div>

        <form className="boards-create-form projects-create-form" onSubmit={createProject}>
          <input
            type="text"
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder="Project name"
            aria-label="Project name"
            maxLength={100}
          />
          <input
            type="text"
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            placeholder="Short description (optional)"
            aria-label="Project description"
            maxLength={1000}
          />
          <button type="submit" disabled={creating || !name.trim()}>
            <FontAwesomeIcon icon={faPlus} />
            {creating ? "Creating..." : "Create project"}
          </button>
        </form>
      </section>

      {error && (
        <p className="boards-error" role="alert">
          {error}
        </p>
      )}

      {projects.length > 0 ? (
        <div className="boards-grid">
          {projects.map((project) => (
            <article className="board-card project-card" key={project.id}>
              <div className="board-card-top">
                <div className="board-card-icon board-card-icon-1">
                  <FontAwesomeIcon icon={faFolderOpen} />
                </div>
                {!project.can_manage && (
                  <span className="board-role-badge board-role-viewer">Shared</span>
                )}
              </div>

              <div className="board-card-title-row">
                <h3>
                  {/* The link covers the whole card; see .board-card-link. */}
                  <Link className="board-card-link" href={`/projects/${project.id}`}>
                    {project.name}
                  </Link>
                </h3>
              </div>
              {project.description && (
                <p className="project-card-description">{project.description}</p>
              )}

              <div className="board-card-bottom">
                <div className="board-task-count">
                  <span className="board-task-count-icon">
                    <FontAwesomeIcon icon={faLayerGroup} />
                  </span>
                  <strong>{project.board_count}</strong>
                  <span>{project.board_count === 1 ? "board" : "boards"}</span>
                </div>
                <span className="board-updated">
                  {project.task_count} {project.task_count === 1 ? "task" : "tasks"}
                </span>
              </div>
            </article>
          ))}
        </div>
      ) : (
        <div className="boards-empty">
          <div className="boards-empty-icon">
            <FontAwesomeIcon icon={faFolderOpen} />
          </div>
          <h2>No projects yet</h2>
          <p>Create a project to group your boards and see their analytics.</p>
        </div>
      )}
    </div>
  );
}
