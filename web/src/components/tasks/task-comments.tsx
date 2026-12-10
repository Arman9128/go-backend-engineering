"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import RichTextEditor from "@/components/tasks/rich-text-editor";
import { AssigneeAvatar, assigneeLabel } from "@/components/tasks/assignee";
import { descriptionText } from "@/components/tasks/priority";
import {
  TASK_COMMENTS_CHANGED,
  type TaskAssignee,
  type TaskCommentsChangedDetail,
} from "@/components/boards/use-board-live-updates";

type TaskComment = {
  id: number;
  task_id: number;
  // Null once the author's account is deleted.
  author: TaskAssignee | null;
  // Sanitized HTML.
  body: string;
  created_at: string;
  updated_at: string;
};

type CommentListResponse = {
  items: TaskComment[];
  total: number;
};

const PAGE_SIZE = 20;
// The API returns at most this many comments per request.
const MAX_PAGE_SIZE = 100;

type TaskCommentsProps = {
  taskId: number;
  currentUserId?: string;
  // Owners and editors may comment; viewers only read.
  canComment: boolean;
  // Board owners and admins may delete any comment.
  canModerate: boolean;
};

async function readError(response: Response, fallback: string): Promise<string> {
  const data = (await response.json().catch(() => null)) as
    | { error?: string }
    | null;
  return data?.error || `${fallback} (HTTP ${response.status})`;
}

function formatTime(value: string): string {
  return new Date(value).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
}

/**
 * TaskComments lists a task's comments, oldest first, and lets members add
 * comments, edit their own and delete those they may. It reloads when a
 * live update reports that the task's comments changed.
 */
export default function TaskComments({
  taskId,
  currentUserId,
  canComment,
  canModerate,
}: TaskCommentsProps) {
  const router = useRouter();
  const [comments, setComments] = useState<TaskComment[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const [draft, setDraft] = useState("");
  // Changing the key remounts the composer, clearing it.
  const [composerKey, setComposerKey] = useState(0);
  const [posting, setPosting] = useState(false);

  const [editingId, setEditingId] = useState<number | null>(null);
  const [editDraft, setEditDraft] = useState("");
  const [busyId, setBusyId] = useState<number | null>(null);

  // How many comments are shown, so a reload keeps "Load more" pages.
  const shownRef = useRef(PAGE_SIZE);
  const requestRef = useRef(0);

  const load = useCallback(
    async (offset: number, limit: number) => {
      const request = ++requestRef.current;
      const response = await fetch(
        `/api/tasks/${taskId}/comments?limit=${limit}&offset=${offset}`,
        { cache: "no-store" },
      );
      if (response.status === 401) {
        router.replace("/login");
        return null;
      }
      if (!response.ok) {
        throw new Error(await readError(response, "Unable to load comments"));
      }
      const data = (await response.json()) as CommentListResponse;
      // A newer request supersedes this one.
      return request === requestRef.current ? data : null;
    },
    [taskId, router],
  );

  const reload = useCallback(async () => {
    try {
      const limit = Math.min(Math.max(shownRef.current, PAGE_SIZE), MAX_PAGE_SIZE);
      const data = await load(0, limit);
      if (!data) return;
      setComments(data.items);
      setTotal(data.total);
      shownRef.current = data.items.length;
      setError(null);
    } catch (loadError) {
      setError(loadError instanceof Error ? loadError.message : "Request failed");
    } finally {
      setLoading(false);
    }
  }, [load]);

  useEffect(() => {
    // Comments are not part of the task the board has: load them here.
    void reload();
  }, [reload]);

  useEffect(() => {
    function onChanged(event: Event) {
      const { detail } = event as CustomEvent<TaskCommentsChangedDetail>;
      if (detail?.taskId === taskId) void reload();
    }
    window.addEventListener(TASK_COMMENTS_CHANGED, onChanged);
    return () => window.removeEventListener(TASK_COMMENTS_CHANGED, onChanged);
  }, [taskId, reload]);

  async function loadMore() {
    setLoading(true);
    try {
      const data = await load(comments.length, PAGE_SIZE);
      if (!data) return;
      setComments((current) => {
        const known = new Set(current.map((comment) => comment.id));
        const next = [...current, ...data.items.filter((item) => !known.has(item.id))];
        shownRef.current = next.length;
        return next;
      });
      setTotal(data.total);
    } catch (loadError) {
      setError(loadError instanceof Error ? loadError.message : "Request failed");
    } finally {
      setLoading(false);
    }
  }

  async function send(
    url: string,
    method: string,
    fallback: string,
    body?: string,
  ): Promise<boolean> {
    const response = await fetch(url, {
      method,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify({ body }),
    });
    if (response.status === 401) {
      router.replace("/login");
      return false;
    }
    if (!response.ok) {
      throw new Error(await readError(response, fallback));
    }
    return true;
  }

  async function post() {
    if (descriptionText(draft) === "") return;
    setPosting(true);
    setError(null);
    try {
      if (await send(`/api/tasks/${taskId}/comments`, "POST", "Unable to add comment", draft)) {
        setDraft("");
        setComposerKey((key) => key + 1);
        // Show the new comment, which is the last one.
        shownRef.current = Math.max(shownRef.current, total + 1);
        await reload();
      }
    } catch (postError) {
      setError(postError instanceof Error ? postError.message : "Request failed");
    } finally {
      setPosting(false);
    }
  }

  async function saveEdit(comment: TaskComment) {
    if (descriptionText(editDraft) === "") return;
    setBusyId(comment.id);
    setError(null);
    try {
      const url = `/api/tasks/${taskId}/comments/${comment.id}`;
      if (await send(url, "PATCH", "Unable to save comment", editDraft)) {
        setEditingId(null);
        await reload();
      }
    } catch (saveError) {
      setError(saveError instanceof Error ? saveError.message : "Request failed");
    } finally {
      setBusyId(null);
    }
  }

  async function remove(comment: TaskComment) {
    if (!window.confirm("Delete this comment?")) return;
    setBusyId(comment.id);
    setError(null);
    try {
      const url = `/api/tasks/${taskId}/comments/${comment.id}`;
      if (await send(url, "DELETE", "Unable to delete comment")) {
        await reload();
      }
    } catch (deleteError) {
      setError(deleteError instanceof Error ? deleteError.message : "Request failed");
    } finally {
      setBusyId(null);
    }
  }

  return (
    <section className="task-comments" aria-label="Comments">
      <h3>
        Comments <span className="task-comments-count">{total}</span>
      </h3>

      {canComment && (
        <div className="task-comment-composer">
          <RichTextEditor
            key={composerKey}
            initialValue=""
            onChange={setDraft}
            placeholder="Add a comment…"
          />
          <div className="task-comment-actions">
            <button
              type="button"
              className="task-modal-primary"
              onClick={() => void post()}
              disabled={posting || descriptionText(draft) === ""}
            >
              {posting ? "Posting…" : "Comment"}
            </button>
          </div>
        </div>
      )}

      {error && (
        <div className="kanban-error" role="alert">
          {error}
        </div>
      )}

      {!loading && comments.length === 0 && !error && (
        <p className="muted-text task-comments-empty">No comments yet.</p>
      )}

      <ol className="task-comment-list">
        {comments.map((comment) => {
          const own = currentUserId !== undefined && comment.author?.id === currentUserId;
          const editing = editingId === comment.id;
          const busy = busyId === comment.id;
          return (
            <li key={comment.id} className="task-comment">
              {comment.author ? (
                <AssigneeAvatar assignee={comment.author} size={28} role="Author" />
              ) : (
                <span className="assignee-avatar task-comment-ghost" aria-hidden="true">
                  ?
                </span>
              )}
              <div className="task-comment-main">
                <div className="task-comment-meta">
                  <strong>
                    {comment.author ? assigneeLabel(comment.author) : "Deleted user"}
                  </strong>
                  <time dateTime={comment.created_at}>{formatTime(comment.created_at)}</time>
                  {comment.updated_at !== comment.created_at && (
                    <span className="muted-text" title={formatTime(comment.updated_at)}>
                      (edited)
                    </span>
                  )}
                </div>

                {editing ? (
                  <>
                    <RichTextEditor
                      initialValue={comment.body}
                      onChange={setEditDraft}
                      placeholder="Edit the comment…"
                    />
                    <div className="task-comment-actions">
                      <button
                        type="button"
                        className="task-modal-secondary"
                        onClick={() => setEditingId(null)}
                        disabled={busy}
                      >
                        Cancel
                      </button>
                      <button
                        type="button"
                        className="task-modal-primary"
                        onClick={() => void saveEdit(comment)}
                        disabled={busy || descriptionText(editDraft) === ""}
                      >
                        {busy ? "Saving…" : "Save"}
                      </button>
                    </div>
                  </>
                ) : (
                  <>
                    <div className="task-comment-body">
                      <RichTextEditor
                        key={comment.updated_at}
                        initialValue={comment.body}
                        onChange={() => {}}
                        editable={false}
                      />
                    </div>
                    {(own || canModerate) && (
                      <div className="task-comment-links">
                        {own && canComment && (
                          <button
                            type="button"
                            className="task-modal-link"
                            onClick={() => {
                              setEditingId(comment.id);
                              setEditDraft(comment.body);
                            }}
                            disabled={busy}
                          >
                            Edit
                          </button>
                        )}
                        <button
                          type="button"
                          className="task-modal-link task-comment-delete"
                          onClick={() => void remove(comment)}
                          disabled={busy}
                        >
                          Delete
                        </button>
                      </div>
                    )}
                  </>
                )}
              </div>
            </li>
          );
        })}
      </ol>

      {comments.length < total && (
        <button
          type="button"
          className="task-modal-link"
          onClick={() => void loadMore()}
          disabled={loading}
        >
          {loading ? "Loading…" : `Show more comments (${total - comments.length})`}
        </button>
      )}
    </section>
  );
}
