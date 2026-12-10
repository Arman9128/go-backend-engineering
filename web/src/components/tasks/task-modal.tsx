"use client";

import { useEffect, useState, type FormEvent } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faXmark } from "@fortawesome/free-solid-svg-icons";
import RichTextEditor from "@/components/tasks/rich-text-editor";
import TaskComments from "@/components/tasks/task-comments";
import { DueDateBadge } from "@/components/tasks/due-date";
import {
  LabelChip,
  LabelPicker,
  useBoardLabels,
  type TaskLabel,
} from "@/components/tasks/labels";
import {
  AssigneeAvatar,
  assigneeLabel,
  useAssignableMembers,
} from "@/components/tasks/assignee";
import type { TaskAssignee } from "@/components/boards/use-board-live-updates";
import {
  DEFAULT_PRIORITY,
  PriorityIcon,
  PrioritySelect,
  type TaskPriority,
} from "@/components/tasks/priority";

type ModalStatus = {
  id: number;
  name: string;
  color: string;
};

export type ModalTask = {
  id: number;
  name: string;
  description: string;
  priority: TaskPriority;
  assignee: TaskAssignee | null;
  // Calendar day "YYYY-MM-DD", or null.
  due_date: string | null;
  labels: TaskLabel[];
  status: ModalStatus;
};

type TaskModalProps = {
  boardId: number;
  // The task to edit; without it the modal creates a task.
  task?: ModalTask;
  // Columns a new task may start in; without them it starts in the board's
  // initial column.
  statuses?: ModalStatus[];
  initialStatusId?: number;
  // Enables "Assign to me" when the user may be assigned.
  currentUserId?: string;
  readOnly?: boolean;
  // Board owners and admins may delete any comment.
  canModerate?: boolean;
  onSaved: () => void;
  onClose: () => void;
};

async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}

/**
 * TaskModal creates or edits a task: its summary, priority, assignee, due
 * date, labels, rich-text description and, for a new task, its column.
 * An existing task also shows its comments.
 */
export default function TaskModal({
  boardId,
  task,
  statuses,
  initialStatusId,
  readOnly = false,
  canModerate = false,
  currentUserId,
  onSaved,
  onClose,
}: TaskModalProps) {
  const router = useRouter();
  const creating = task === undefined;
  const [name, setName] = useState(task?.name ?? "");
  const [description, setDescription] = useState(task?.description ?? "");
  const [priority, setPriority] = useState<TaskPriority>(
    task?.priority ?? DEFAULT_PRIORITY,
  );
  const [statusId, setStatusId] = useState<number | undefined>(
    initialStatusId ?? statuses?.[0]?.id,
  );
  const [labelIds, setLabelIds] = useState<number[]>(
    task?.labels.map((label) => label.id) ?? [],
  );
  const { labels: boardLabels, error: labelsError } = useBoardLabels(boardId, !readOnly);
  // "" is no due date.
  const [dueDate, setDueDate] = useState(task?.due_date ?? "");
  // "" is unassigned.
  const [assigneeId, setAssigneeId] = useState(task?.assignee?.id ?? "");
  const { members, error: membersError } = useAssignableMembers(boardId, !readOnly);
  // Keep the current assignee selectable while members load, or if they
  // are no longer an owner or editor.
  const assigneeOptions =
    task?.assignee && !members?.some((member) => member.id === task.assignee!.id)
      ? [task.assignee, ...(members ?? [])]
      : (members ?? []);
  const canAssignMe =
    currentUserId !== undefined &&
    assigneeId !== currentUserId &&
    members?.some((member) => member.id === currentUserId);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  // Escape closes the modal, unless a save is running.
  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape" && !saving) onClose();
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [onClose, saving]);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (readOnly) return;
    if (!name.trim()) {
      setError("Summary is required.");
      return;
    }

    setSaving(true);
    setError(null);
    try {
      const response = creating
        ? await fetch("/api/tasks", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              board_id: boardId,
              ...(statusId === undefined ? {} : { status_id: statusId }),
              ...(assigneeId === "" ? {} : { assignee_id: assigneeId }),
              ...(dueDate === "" ? {} : { due_date: dueDate }),
              name: name.trim(),
              description,
              priority,
              ...(labelIds.length === 0 ? {} : { label_ids: labelIds }),
            }),
          })
        : await fetch(`/api/tasks/${task.id}`, {
            method: "PATCH",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              name: name.trim(),
              description,
              priority,
              assignee_id: assigneeId === "" ? null : assigneeId,
              due_date: dueDate === "" ? null : dueDate,
              label_ids: labelIds,
            }),
          });

      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        throw new Error(
          await readError(
            response,
            creating ? "Unable to create task" : "Unable to save task",
          ),
        );
      }

      onSaved();
      onClose();
    } catch (saveError) {
      setError(saveError instanceof Error ? saveError.message : "Request failed");
    } finally {
      setSaving(false);
    }
  }

  const title = creating ? "Create task" : `TASK-${task.id}`;

  return (
    <div
      className="task-modal-backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget && !saving) onClose();
      }}
    >
      <div
        className="task-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="task-modal-title"
      >
        <form onSubmit={submit}>
          <header className="task-modal-header">
            <h2 id="task-modal-title">{title}</h2>
            {!creating && (
              <span
                className="task-modal-status"
                style={{ "--status-color": task.status.color } as React.CSSProperties}
              >
                {task.status.name}
              </span>
            )}
            <button
              type="button"
              className="task-modal-close"
              onClick={onClose}
              disabled={saving}
              aria-label="Close"
            >
              <FontAwesomeIcon icon={faXmark} />
            </button>
          </header>

          <div className="task-modal-body">
            <label className="task-modal-field">
              <span>Summary</span>
              <input
                className="task-modal-summary"
                value={name}
                onChange={(event) => setName(event.target.value)}
                maxLength={200}
                required
                autoFocus={!readOnly}
                readOnly={readOnly}
                placeholder="What needs to be done?"
              />
            </label>

            <div className="task-modal-row">
              {creating && statuses && statuses.length > 0 && (
                <label className="task-modal-field">
                  <span>Status</span>
                  <select
                    value={statusId}
                    onChange={(event) => setStatusId(Number(event.target.value))}
                    disabled={saving}
                  >
                    {statuses.map((status) => (
                      <option key={status.id} value={status.id}>
                        {status.name}
                      </option>
                    ))}
                  </select>
                </label>
              )}

              <div className="task-modal-field">
                <span>Priority</span>
                {readOnly ? (
                  <PriorityIcon priority={priority} withLabel />
                ) : (
                  <PrioritySelect
                    value={priority}
                    onChange={setPriority}
                    disabled={saving}
                  />
                )}
              </div>

              <div className="task-modal-field">
                <span>Assignee</span>
                {readOnly ? (
                  task?.assignee ? (
                    <span className="assignee-readonly">
                      <AssigneeAvatar assignee={task.assignee} />
                      {assigneeLabel(task.assignee)}
                    </span>
                  ) : (
                    <span className="assignee-readonly muted-text">Unassigned</span>
                  )
                ) : (
                  <>
                    <select
                      value={assigneeId}
                      onChange={(event) => setAssigneeId(event.target.value)}
                      disabled={saving}
                      aria-label="Assignee"
                    >
                      <option value="">Unassigned</option>
                      {assigneeOptions.map((member) => (
                        <option key={member.id} value={member.id}>
                          {assigneeLabel(member)}
                        </option>
                      ))}
                    </select>
                    {canAssignMe && (
                      <button
                        type="button"
                        className="task-modal-link"
                        onClick={() => setAssigneeId(currentUserId!)}
                        disabled={saving}
                      >
                        Assign to me
                      </button>
                    )}
                    {membersError && (
                      <small className="task-modal-hint">{membersError}</small>
                    )}
                  </>
                )}
              </div>

              <div className="task-modal-field">
                <span>Due date</span>
                {readOnly ? (
                  task?.due_date ? (
                    <span className="assignee-readonly">
                      <DueDateBadge dueDate={task.due_date} done={false} withYear />
                    </span>
                  ) : (
                    <span className="assignee-readonly muted-text">None</span>
                  )
                ) : (
                  <div className="task-modal-date">
                    <input
                      type="date"
                      value={dueDate}
                      onChange={(event) => setDueDate(event.target.value)}
                      disabled={saving}
                      aria-label="Due date"
                    />
                    {dueDate !== "" && (
                      <button
                        type="button"
                        className="task-modal-link"
                        onClick={() => setDueDate("")}
                        disabled={saving}
                      >
                        Clear
                      </button>
                    )}
                  </div>
                )}
              </div>

              <div className="task-modal-field task-modal-labels">
                <span>Labels</span>
                {readOnly ? (
                  <div className="label-picker-selected">
                    {task?.labels.length ? (
                      task.labels.map((label) => <LabelChip key={label.id} label={label} />)
                    ) : (
                      <span className="muted-text">None</span>
                    )}
                  </div>
                ) : (
                  <>
                    <LabelPicker
                      boardId={boardId}
                      labels={boardLabels}
                      fallback={task?.labels}
                      value={labelIds}
                      onChange={setLabelIds}
                      canCreate
                      disabled={saving}
                    />
                    {labelsError && <small className="task-modal-hint">{labelsError}</small>}
                  </>
                )}
              </div>
            </div>

            <div className="task-modal-field">
              <span>Description</span>
              <RichTextEditor
                initialValue={description}
                onChange={setDescription}
                editable={!readOnly}
              />
            </div>

            {error && (
              <div className="kanban-error" role="alert">
                {error}
              </div>
            )}

            {!creating && (
              <TaskComments
                taskId={task.id}
                currentUserId={currentUserId}
                canComment={!readOnly}
                canModerate={canModerate}
              />
            )}
          </div>

          <footer className="task-modal-footer">
            <button
              type="button"
              className="task-modal-secondary"
              onClick={onClose}
              disabled={saving}
            >
              {readOnly ? "Close" : "Cancel"}
            </button>
            {!readOnly && (
              <button
                type="submit"
                className="task-modal-primary"
                disabled={saving || name.trim() === ""}
              >
                {saving ? "Saving…" : creating ? "Create" : "Save"}
              </button>
            )}
          </footer>
        </form>
      </div>
    </div>
  );
}
