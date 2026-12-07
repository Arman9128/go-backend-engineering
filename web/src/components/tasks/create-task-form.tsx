"use client";

import { useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";

type CreateTaskResponse = {
  error?: string;
};

export default function CreateTaskForm({ boardId }: { boardId: number }) {
  const router = useRouter();
  const [isOpen, setIsOpen] = useState(false);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [tags, setTags] = useState("");
  const [error, setError] = useState("");
  const [isSubmitting, setIsSubmitting] = useState(false);

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");

    if (!name.trim()) {
      setError("Task name is required.");
      return;
    }

    setIsSubmitting(true);

    try {
      const response = await fetch("/api/tasks", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          board_id: boardId,
          name: name.trim(),
          description: description.trim(),
          tags: tags
            .split(",")
            .map((tag) => tag.trim())
            .filter(Boolean),
        }),
      });

      if (response.status === 401) {
        router.push("/login");
        return;
      }

      if (!response.ok) {
        const result = (await response.json().catch(() => ({}))) as CreateTaskResponse;
        setError(result.error ?? "Unable to create task. Please try again.");
        return;
      }

      setName("");
      setDescription("");
      setTags("");
      setIsOpen(false);
      window.dispatchEvent(new Event("tasks:refresh"));
    } catch {
      setError("Unable to connect. Please try again.");
    } finally {
      setIsSubmitting(false);
    }
  }

  return (
    <div className="task-create">
      <button
        className="primary-button"
        type="button"
        onClick={() => {
          setIsOpen((current) => !current);
          setError("");
        }}
        aria-expanded={isOpen}
      >
        <span aria-hidden="true">+</span>
        {isOpen ? "Cancel" : "Create task"}
      </button>

      {isOpen && (
        <form className="task-create-form" onSubmit={handleSubmit}>
          <label>
            Task name
            <input
              type="text"
              required
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="e.g. send-email"
              autoFocus
            />
          </label>

          <label>
            Description <span className="task-create-hint">(optional)</span>
            <textarea
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder="Describe what this task should do..."
              rows={3}
            />
          </label>

          <label>
            Tags <span className="task-create-hint">(optional, comma-separated)</span>
            <input
              type="text"
              value={tags}
              onChange={(event) => setTags(event.target.value)}
              placeholder="e.g. backend, notification"
            />
          </label>

          {error && <p className="task-create-error" role="alert">{error}</p>}

          <button
            className="primary-button"
            type="submit"
            disabled={isSubmitting}
          >
            {isSubmitting ? "Creating..." : "Submit task"}
          </button>
        </form>
      )}
    </div>
  );
}
