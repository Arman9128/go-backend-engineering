"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faArrowRight,
  faCircleCheck,
  faCircleExclamation,
  faPause,
  faPlay,
  faRotateRight,
  faTrashCan,
  faTriangleExclamation,
} from "@fortawesome/free-solid-svg-icons";
import {
  BarList,
  ChartCard,
  ColumnChart,
  StatTile,
  plural,
} from "@/components/charts/chart-kit";
import type { JobSnapshot } from "@/components/jobs/types";

const REFRESH_MS = 5000;

// A consumer blocks on XREADGROUP for 2 seconds at a time, so one idle for
// longer than this has stopped reading.
const CONSUMER_ACTIVE_MS = 10_000;

// The workers claim messages left pending this long by another consumer.
const CLAIM_IDLE_MS = 30_000;

// Pending outbox events older than this mean the publisher is behind.
const PUBLISH_DELAY_WARNING_MS = 60_000;

const LAG_WARNING = 100;

type Health = "good" | "warning" | "critical";

const healthIcon = {
  good: faCircleCheck,
  warning: faTriangleExclamation,
  critical: faCircleExclamation,
};

function formatDuration(ms: number | null): string {
  if (ms === null) return "—";
  if (ms < 1000) return `${Math.round(ms)} ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`;
  if (ms < 3_600_000) return `${Math.round(ms / 60_000)} min`;
  return `${(ms / 3_600_000).toFixed(1)} h`;
}

const timeFormat = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
});

const dateTimeFormat = new Intl.DateTimeFormat("en-GB", {
  day: "numeric",
  month: "short",
  hour: "2-digit",
  minute: "2-digit",
});

const hourFormat = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
});

function formatDateTime(value: string | null): string {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : dateTimeFormat.format(date);
}

// Stage is one step of the pipeline with its health and key figures.
function Stage({
  title,
  subtitle,
  health,
  status,
  figures,
}: {
  title: string;
  subtitle: string;
  health: Health;
  status: string;
  figures: { label: string; value: string }[];
}) {
  return (
    <section className={`jobs-stage jobs-stage-${health}`}>
      <header>
        <div>
          <h3>{title}</h3>
          <code>{subtitle}</code>
        </div>
        <span className={`jobs-health jobs-health-${health}`}>
          <FontAwesomeIcon icon={healthIcon[health]} aria-hidden="true" />
          {status}
        </span>
      </header>
      <dl>
        {figures.map((figure) => (
          <div key={figure.label}>
            <dt>{figure.label}</dt>
            <dd>{figure.value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

/**
 * JobsDashboard shows the background job pipeline: the outbox in
 * PostgreSQL, the Redis stream, the worker pool and the dead-letter stream.
 * It reloads the snapshot every few seconds while the tab is visible.
 */
export default function JobsDashboard({ initialSnapshot }: { initialSnapshot: JobSnapshot }) {
  const router = useRouter();
  const [snapshot, setSnapshot] = useState(initialSnapshot);
  const [paused, setPaused] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const loading = useRef(false);
  // The action running now, as "<kind>:<id>", and its outcome.
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  // The dead letter whose discard waits for a second click.
  const [confirmDiscard, setConfirmDiscard] = useState<string | null>(null);

  const refresh = useCallback(async (force = false) => {
    if (loading.current || (!force && document.hidden)) return;
    loading.current = true;
    try {
      const response = await fetch("/api/admin/jobs", { cache: "no-store" });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        throw new Error(`Unable to load the job status (HTTP ${response.status})`);
      }
      setSnapshot((await response.json()) as JobSnapshot);
      setError(null);
    } catch (refreshError) {
      setError(refreshError instanceof Error ? refreshError.message : "Unable to load the job status");
    } finally {
      loading.current = false;
    }
  }, [router]);

  useEffect(() => {
    if (paused) return;
    const timer = window.setInterval(() => void refresh(), REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [paused, refresh]);

  // runAction sends one job action, reports the outcome and reloads the
  // snapshot so the tables show the result.
  async function runAction(
    key: string,
    url: string,
    method: "POST" | "DELETE",
    success: (response: Response) => Promise<string>,
  ) {
    if (busyAction) return;
    setBusyAction(key);
    setNotice(null);
    try {
      const response = await fetch(url, { method });
      if (response.status === 401) {
        router.replace("/login");
        return;
      }
      if (!response.ok) {
        const data = (await response.json().catch(() => null)) as { error?: string } | null;
        throw new Error(data?.error || `Request failed (HTTP ${response.status})`);
      }
      setNotice({ ok: true, text: await success(response) });
    } catch (actionError) {
      setNotice({
        ok: false,
        text: actionError instanceof Error ? actionError.message : "Request failed",
      });
    } finally {
      setBusyAction(null);
      setConfirmDiscard(null);
      await refresh(true);
    }
  }

  const { outbox, processing, stream, dead_letters: deadLetters } = snapshot;
  const generatedAt = new Date(snapshot.generated_at).getTime();

  const oldestPendingMs = outbox.oldest_pending_at
    ? Math.max(0, generatedAt - new Date(outbox.oldest_pending_at).getTime())
    : null;
  const outboxHealth: Health =
    outbox.failed > 0
      ? "critical"
      : outbox.retrying > 0 || (oldestPendingMs ?? 0) > PUBLISH_DELAY_WARNING_MS
        ? "warning"
        : "good";
  const outboxStatus =
    outbox.failed > 0
      ? `${outbox.failed} failed`
      : outbox.retrying > 0
        ? `${outbox.retrying} retrying`
        : outboxHealth === "warning"
          ? "Behind"
          : "Healthy";

  const streamHealth: Health =
    stream.error || !stream.group_exists
      ? "critical"
      : (stream.lag ?? 0) > LAG_WARNING || stream.oldest_pending_idle_ms > CLAIM_IDLE_MS
        ? "warning"
        : "good";
  const streamStatus = stream.error
    ? "Unreachable"
    : !stream.group_exists
      ? "No consumer group"
      : streamHealth === "warning"
        ? "Backlog"
        : "Healthy";

  const activeConsumers = stream.consumers.filter((consumer) => consumer.idle_ms < CONSUMER_ACTIVE_MS);
  const workerHealth: Health =
    activeConsumers.length === 0
      ? "critical"
      : activeConsumers.length < snapshot.workers.configured || processing.stale > 0
        ? "warning"
        : "good";
  const workerStatus =
    activeConsumers.length === 0
      ? "No active workers"
      : processing.stale > 0
        ? `${processing.stale} stale`
        : `${activeConsumers.length} of ${snapshot.workers.configured} active`;

  const deadHealth: Health = deadLetters.count > 0 ? "warning" : "good";

  const hours = snapshot.hourly;
  const busiestHour = hours.reduce(
    (best, hour, index) => (hour.created > (hours[best]?.created ?? -1) ? index : best),
    0,
  );
  const createdToday = hours.reduce((sum, hour) => sum + hour.created, 0);

  return (
    <div className="boards-page jobs-page">
      <section className="boards-heading">
        <div>
          <div className="eyebrow">ADMINISTRATION</div>
          <h1>Background jobs</h1>
          <p className="page-subtitle">
            Task events travel from the outbox through a Redis stream to the worker pool.
          </p>
        </div>

        <div className="jobs-refresh">
          <span>
            {paused ? "Paused" : `Every ${REFRESH_MS / 1000} s`} · updated{" "}
            {timeFormat.format(new Date(snapshot.generated_at))}
          </span>
          <button type="button" onClick={() => setPaused((value) => !value)} aria-pressed={paused}>
            <FontAwesomeIcon icon={paused ? faPlay : faPause} />
            {paused ? "Resume" : "Pause"}
          </button>
        </div>
      </section>

      {error && (
        <p className="boards-error" role="alert">
          {error}. Showing the last loaded status.
        </p>
      )}

      {notice && (
        <p className={notice.ok ? "jobs-notice" : "boards-error"} role="status">
          {notice.ok && <FontAwesomeIcon icon={faCircleCheck} aria-hidden="true" />}
          {notice.text}
        </p>
      )}

      <div className="jobs-pipeline">
        <Stage
          title="Outbox"
          subtitle="outbox_events"
          health={outboxHealth}
          status={outboxStatus}
          figures={[
            { label: "Pending", value: String(outbox.pending) },
            { label: "Oldest pending", value: formatDuration(oldestPendingMs) },
            { label: "Failed", value: String(outbox.failed) },
          ]}
        />
        <FontAwesomeIcon className="jobs-pipeline-arrow" icon={faArrowRight} aria-hidden="true" />
        <Stage
          title="Redis stream"
          subtitle={stream.name}
          health={streamHealth}
          status={streamStatus}
          figures={[
            { label: "Length", value: String(stream.length) },
            { label: "Undelivered", value: stream.lag === null ? "—" : String(stream.lag) },
            { label: "Unacknowledged", value: String(stream.pending) },
          ]}
        />
        <FontAwesomeIcon className="jobs-pipeline-arrow" icon={faArrowRight} aria-hidden="true" />
        <Stage
          title="Workers"
          subtitle={stream.group}
          health={workerHealth}
          status={workerStatus}
          figures={[
            { label: "Active", value: `${activeConsumers.length} / ${snapshot.workers.configured}` },
            { label: "Processing", value: String(processing.in_progress) },
            { label: "Done last hour", value: String(processing.processed_last_hour) },
          ]}
        />
        <FontAwesomeIcon className="jobs-pipeline-arrow" icon={faArrowRight} aria-hidden="true" />
        <Stage
          title="Dead letters"
          subtitle={deadLetters.stream}
          health={deadHealth}
          status={deadLetters.count > 0 ? `${deadLetters.count} messages` : "Empty"}
          figures={[
            { label: "Messages", value: String(deadLetters.count) },
            {
              label: "Latest",
              value: deadLetters.recent[0] ? formatDateTime(deadLetters.recent[0].failed_at) : "—",
            },
          ]}
        />
      </div>

      {stream.error && (
        <p className="boards-error" role="alert">
          Redis could not be read: {stream.error}
        </p>
      )}

      <section className="viz-root" aria-label="Job metrics">
        <div className="viz-kpis">
          <StatTile label="Published, last hour" value={outbox.published_last_hour} />
          <StatTile
            label="Time to publish"
            value={formatDuration(outbox.publish_latency_p50_ms)}
            detail={`Median; 95th percentile ${formatDuration(outbox.publish_latency_p95_ms)}`}
          />
          <StatTile label="Processed, last hour" value={processing.processed_last_hour} />
          <StatTile
            label="Time to process"
            value={formatDuration(processing.end_to_end_p50_ms)}
            detail={`Median from creation; 95th percentile ${formatDuration(processing.end_to_end_p95_ms)}`}
          />
        </div>

        <div className="viz-grid">
          <ChartCard
            title="Events created per hour"
            caption={`Last 24 hours, ${plural(createdToday, "event")}`}
            table={
              <table className="viz-table">
                <thead>
                  <tr><th>Hour</th><th>Created</th><th>Published</th></tr>
                </thead>
                <tbody>
                  {hours.map((hour) => (
                    <tr key={hour.hour}>
                      <td>{formatDateTime(hour.hour)}</td>
                      <td>{hour.created}</td>
                      <td>{hour.published}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            }
          >
            {({ handlers }) => (
              <ColumnChart
                columns={hours.map((hour, index) => {
                  const start = new Date(hour.hour);
                  return {
                    key: hour.hour,
                    // Every sixth hour is named; the rest only in tooltips.
                    label: index % 6 === 0 ? hourFormat.format(start) : "",
                    value: hour.created,
                    tip: `${formatDateTime(hour.hour)}: ${plural(hour.created, "event")} created, ${hour.published} published`,
                  };
                })}
                labelled={(index) => index === busiestHour || index === hours.length - 1}
                handlers={handlers}
              />
            )}
          </ChartCard>

          <ChartCard
            title="Events by type"
            caption="Last 24 hours"
            table={
              <table className="viz-table">
                <thead>
                  <tr><th>Event type</th><th>Events</th></tr>
                </thead>
                <tbody>
                  {snapshot.by_type.map((item) => (
                    <tr key={item.event_type}>
                      <td>{item.event_type}</td>
                      <td>{item.count}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            }
          >
            {({ handlers }) =>
              snapshot.by_type.length > 0 ? (
                <BarList
                  rows={snapshot.by_type.map((item) => ({
                    key: item.event_type,
                    label: <code className="jobs-code">{item.event_type}</code>,
                    value: item.count,
                    tip: `${item.event_type}: ${plural(item.count, "event")}`,
                  }))}
                  handlers={handlers}
                />
              ) : (
                <p className="viz-note">No events in the last 24 hours.</p>
              )
            }
          </ChartCard>
        </div>
      </section>

      <section className="jobs-panel">
        <header>
          <h2>Consumers</h2>
          <p>
            Group <code>{stream.group}</code>; idle is the time since a consumer last asked for messages.
          </p>
        </header>
        {stream.consumers.length > 0 ? (
          <div className="viz-table-wrap">
            <table className="viz-table jobs-table">
              <thead>
                <tr><th>Consumer</th><th>State</th><th>Unacknowledged</th><th>Idle</th></tr>
              </thead>
              <tbody>
                {stream.consumers.map((consumer) => {
                  const active = consumer.idle_ms < CONSUMER_ACTIVE_MS;
                  return (
                    <tr key={consumer.name}>
                      <td><code className="jobs-code">{consumer.name}</code></td>
                      <td>
                        <span className={`jobs-health jobs-health-${active ? "good" : "warning"}`}>
                          <FontAwesomeIcon icon={active ? faCircleCheck : faTriangleExclamation} aria-hidden="true" />
                          {active ? "Active" : "Idle"}
                        </span>
                      </td>
                      <td>{consumer.pending}</td>
                      <td>{formatDuration(consumer.idle_ms)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="viz-note">No consumer has joined the group yet.</p>
        )}
      </section>

      <section className="jobs-panel">
        <header className="jobs-panel-header">
          <div>
            <h2>Outbox failures</h2>
            <p>
              Newest events that failed to publish: retried with a growing delay, then given up.
              Retrying starts the attempts over and publishes the event at once.
            </p>
          </div>
          {outbox.failed > 0 && (
            <button
              type="button"
              className="jobs-action"
              disabled={busyAction !== null}
              onClick={() =>
                void runAction("retry-all", "/api/admin/jobs/outbox/retry-failed", "POST", async (response) => {
                  const { retried } = (await response.json()) as { retried: number };
                  return `${plural(retried, "failed event")} queued again.`;
                })
              }
            >
              <FontAwesomeIcon icon={faRotateRight} />
              Retry all failed ({outbox.failed})
            </button>
          )}
        </header>
        {snapshot.failures.length > 0 ? (
          <div className="viz-table-wrap">
            <table className="viz-table jobs-table">
              <thead>
                <tr><th>Event</th><th>Type</th><th>State</th><th>Attempts</th><th>Last error</th><th>Created</th><th><span className="sr-only">Actions</span></th></tr>
              </thead>
              <tbody>
                {snapshot.failures.map((failure) => (
                  <tr key={failure.id}>
                    <td>#{failure.id}</td>
                    <td><code className="jobs-code">{failure.event_type}</code></td>
                    <td>
                      {failure.failed_at ? (
                        <span className="jobs-health jobs-health-critical">
                          <FontAwesomeIcon icon={faCircleExclamation} aria-hidden="true" />
                          Gave up {formatDateTime(failure.failed_at)}
                        </span>
                      ) : (
                        <span className="jobs-health jobs-health-warning">
                          <FontAwesomeIcon icon={faTriangleExclamation} aria-hidden="true" />
                          Retry {formatDateTime(failure.next_attempt_at)}
                        </span>
                      )}
                    </td>
                    <td>{failure.attempts}</td>
                    <td className="jobs-error-cell" title={failure.last_error}>{failure.last_error || "—"}</td>
                    <td>{formatDateTime(failure.created_at)}</td>
                    <td className="jobs-actions-cell">
                      <button
                        type="button"
                        className="jobs-action"
                        disabled={busyAction !== null}
                        onClick={() =>
                          void runAction(
                            `retry:${failure.id}`,
                            `/api/admin/jobs/outbox/${failure.id}/retry`,
                            "POST",
                            async () => `Event #${failure.id} queued for publication.`,
                          )
                        }
                      >
                        <FontAwesomeIcon icon={faRotateRight} />
                        {busyAction === `retry:${failure.id}` ? "Retrying…" : failure.failed_at ? "Retry" : "Retry now"}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="viz-note">No failed publications.</p>
        )}
      </section>

      <section className="jobs-panel">
        <header>
          <h2>Dead letters</h2>
          <p>
            Messages the workers gave up on after repeated failures, newest first. Replaying sends
            one back to the workers; one already processed is skipped
            {deadLetters.count > deadLetters.recent.length
              ? ` (${deadLetters.recent.length} of ${deadLetters.count})`
              : ""}
            .
          </p>
        </header>
        {deadLetters.recent.length > 0 ? (
          <div className="viz-table-wrap">
            <table className="viz-table jobs-table">
              <thead>
                <tr><th>Event</th><th>Type</th><th>Deliveries</th><th>Reason</th><th>Failed</th><th><span className="sr-only">Actions</span></th></tr>
              </thead>
              <tbody>
                {deadLetters.recent.map((letter) => (
                  <tr key={letter.id}>
                    <td>#{letter.event_id}</td>
                    <td><code className="jobs-code">{letter.event_type}</code></td>
                    <td>{letter.attempts}</td>
                    <td className="jobs-error-cell" title={letter.reason}>{letter.reason || "—"}</td>
                    <td>{formatDateTime(letter.failed_at)}</td>
                    <td className="jobs-actions-cell">
                      <button
                        type="button"
                        className="jobs-action"
                        disabled={busyAction !== null}
                        onClick={() =>
                          void runAction(
                            `replay:${letter.id}`,
                            `/api/admin/jobs/dead-letters/${letter.id}/replay`,
                            "POST",
                            async () => `Event #${letter.event_id} sent back to the workers.`,
                          )
                        }
                      >
                        <FontAwesomeIcon icon={faRotateRight} />
                        {busyAction === `replay:${letter.id}` ? "Replaying…" : "Replay"}
                      </button>
                      <button
                        type="button"
                        className="jobs-action danger"
                        disabled={busyAction !== null}
                        onClick={() => {
                          // The first click asks; the second deletes.
                          if (confirmDiscard !== letter.id) {
                            setConfirmDiscard(letter.id);
                            return;
                          }
                          void runAction(
                            `discard:${letter.id}`,
                            `/api/admin/jobs/dead-letters/${letter.id}`,
                            "DELETE",
                            async () => `Dead letter for event #${letter.event_id} deleted.`,
                          );
                        }}
                        onBlur={() => setConfirmDiscard((current) => (current === letter.id ? null : current))}
                      >
                        <FontAwesomeIcon icon={faTrashCan} />
                        {busyAction === `discard:${letter.id}`
                          ? "Deleting…"
                          : confirmDiscard === letter.id
                            ? "Delete for good?"
                            : "Discard"}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="viz-note">The dead-letter stream is empty.</p>
        )}
      </section>
    </div>
  );
}
