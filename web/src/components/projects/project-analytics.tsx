"use client";

import { useState, type ReactNode } from "react";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import { faChartSimple, faCircleExclamation, faTable } from "@fortawesome/free-solid-svg-icons";
import { PriorityIcon, priorities } from "@/components/tasks/priority";
import type { ProjectAnalytics } from "@/components/projects/types";

// Charts use one hue: magnitude, not identity, is what they show. Colors
// live in CSS (.viz-*); see globals.css.

type Tooltip = { text: string; x: number; y: number } | null;

// useTooltip places one tooltip inside a chart card, next to the mark
// under the pointer or with keyboard focus.
function useTooltip() {
  const [tooltip, setTooltip] = useState<Tooltip>(null);

  function show(element: HTMLElement, text: string) {
    const container = element.closest(".viz-card-body");
    if (!container) return;
    const box = container.getBoundingClientRect();
    const mark = element.getBoundingClientRect();
    setTooltip({
      text,
      x: mark.left - box.left + mark.width / 2,
      y: mark.top - box.top,
    });
  }

  function handlers(text: string) {
    return {
      tabIndex: 0,
      "aria-label": text,
      onMouseEnter: (event: React.MouseEvent<HTMLElement>) => show(event.currentTarget, text),
      onFocus: (event: React.FocusEvent<HTMLElement>) => show(event.currentTarget, text),
      onMouseLeave: () => setTooltip(null),
      onBlur: () => setTooltip(null),
    };
  }

  const node = tooltip && (
    <div
      className="viz-tooltip"
      role="presentation"
      style={{ left: tooltip.x, top: tooltip.y }}
    >
      {tooltip.text}
    </div>
  );

  return { handlers, node };
}

type TooltipHandlers = ReturnType<typeof useTooltip>["handlers"];

// ChartCard frames one chart and switches it to a table of the same data.
function ChartCard({
  title,
  caption,
  table,
  children,
  wide = false,
}: {
  title: string;
  caption?: string;
  table: ReactNode;
  children: (tooltip: { handlers: TooltipHandlers }) => ReactNode;
  wide?: boolean;
}) {
  const [asTable, setAsTable] = useState(false);
  const { handlers, node } = useTooltip();

  return (
    <section className={`viz-card${wide ? " viz-card-wide" : ""}`}>
      <header className="viz-card-header">
        <div>
          <h3>{title}</h3>
          {caption && <p>{caption}</p>}
        </div>
        <button
          type="button"
          className="viz-view-toggle"
          onClick={() => setAsTable((value) => !value)}
          aria-pressed={asTable}
          title={asTable ? "Show chart" : "Show table"}
        >
          <FontAwesomeIcon icon={asTable ? faChartSimple : faTable} />
          {asTable ? "Chart" : "Table"}
        </button>
      </header>
      <div className="viz-card-body">
        {asTable ? <div className="viz-table-wrap">{table}</div> : children({ handlers })}
        {!asTable && node}
      </div>
    </section>
  );
}

function plural(count: number, one: string, many = `${one}s`) {
  return `${count} ${count === 1 ? one : many}`;
}

function percent(part: number, whole: number) {
  return whole === 0 ? 0 : Math.round((part / whole) * 100);
}

const weekFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  timeZone: "UTC",
});

function formatWeek(weekStart: string) {
  return weekFormat.format(new Date(`${weekStart}T00:00:00Z`));
}

function StatTile({
  label,
  value,
  detail,
  tone,
}: {
  label: string;
  value: number;
  detail?: string;
  tone?: "critical" | "warning";
}) {
  return (
    <div className={`viz-stat${tone ? ` viz-stat-${tone}` : ""}`}>
      <span className="viz-stat-label">
        {tone && <FontAwesomeIcon icon={faCircleExclamation} aria-hidden="true" />}
        {label}
      </span>
      <strong>{value}</strong>
      {detail && <span className="viz-stat-detail">{detail}</span>}
    </div>
  );
}

// BarList draws horizontal bars on one baseline, scaled to the largest value.
function BarList({
  rows,
  handlers,
}: {
  rows: { key: string; label: ReactNode; value: number; tip: string }[];
  handlers: TooltipHandlers;
}) {
  const max = Math.max(1, ...rows.map((row) => row.value));
  return (
    <ul className="viz-bars">
      {rows.map((row) => (
        <li key={row.key} {...handlers(row.tip)}>
          <span className="viz-bar-label">{row.label}</span>
          <span className="viz-bar-track">
            {row.value > 0 && (
              <span className="viz-bar" style={{ width: `${(row.value / max) * 100}%` }} />
            )}
          </span>
          <span className="viz-bar-value">{row.value}</span>
        </li>
      ))}
    </ul>
  );
}

/**
 * ProjectAnalyticsView summarises the tasks on the project's boards that the
 * viewer can open. A task is done in its board's last column; overdue and due
 * soon count open tasks only.
 */
export default function ProjectAnalyticsView({ analytics }: { analytics: ProjectAnalytics }) {
  const {
    task_count: total,
    open_count: open,
    done_count: done,
  } = analytics;

  const priorityRows = priorities.map((priority) => {
    const value = analytics.open_by_priority[priority.value] ?? 0;
    return {
      key: priority.value,
      label: <PriorityIcon priority={priority.value} withLabel />,
      value,
      tip: `${priority.label}: ${plural(value, "open task")} (${percent(value, open)}% of open)`,
    };
  });

  const assigneeRows = analytics.by_assignee.map((item) => ({
    key: item.assignee.id,
    label: <span className="viz-text-label" title={item.assignee.email}>{item.assignee.name}</span>,
    value: item.open_count,
    tip: `${item.assignee.name}: ${plural(item.open_count, "open task")}`,
  }));

  const weeks = analytics.created_by_week;
  const weekMax = Math.max(1, ...weeks.map((week) => week.count));
  const busiest = weeks.reduce(
    (best, week, index) => (week.count > (weeks[best]?.count ?? -1) ? index : best),
    0,
  );

  if (total === 0) {
    return (
      <section className="viz-empty">
        <FontAwesomeIcon icon={faChartSimple} />
        <p>No tasks on this project&apos;s boards yet. Analytics appear once there are tasks.</p>
      </section>
    );
  }

  return (
    <section className="viz-root" aria-label="Project analytics">
      <div className="viz-kpis">
        <StatTile label="Total tasks" value={total} />
        <StatTile label="Open" value={open} />
        <StatTile label="Done" value={done} detail={`${percent(done, total)}% of all tasks`} />
        <StatTile
          label="Overdue"
          value={analytics.overdue_count}
          detail="Open, past the due date"
          tone={analytics.overdue_count > 0 ? "critical" : undefined}
        />
        <StatTile
          label="Due in 7 days"
          value={analytics.due_soon_count}
          detail="Open, due today to a week ahead"
          tone={analytics.due_soon_count > 0 ? "warning" : undefined}
        />
        <StatTile label="Unassigned" value={analytics.unassigned_count} detail="Open tasks without an assignee" />
      </div>

      <div className="viz-grid">
        <ChartCard
          title="Open tasks by priority"
          caption={plural(open, "open task")}
          table={
            <table className="viz-table">
              <thead>
                <tr><th>Priority</th><th>Open tasks</th><th>Share</th></tr>
              </thead>
              <tbody>
                {priorities.map((priority) => {
                  const value = analytics.open_by_priority[priority.value] ?? 0;
                  return (
                    <tr key={priority.value}>
                      <td>{priority.label}</td>
                      <td>{value}</td>
                      <td>{percent(value, open)}%</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          }
        >
          {({ handlers }) => <BarList rows={priorityRows} handlers={handlers} />}
        </ChartCard>

        <ChartCard
          title="Open tasks by assignee"
          caption={
            analytics.by_assignee.length === 10 ? "Top 10 assignees" : "Assigned open tasks"
          }
          table={
            <table className="viz-table">
              <thead>
                <tr><th>Assignee</th><th>Email</th><th>Open tasks</th></tr>
              </thead>
              <tbody>
                {analytics.by_assignee.map((item) => (
                  <tr key={item.assignee.id}>
                    <td>{item.assignee.name}</td>
                    <td>{item.assignee.email}</td>
                    <td>{item.open_count}</td>
                  </tr>
                ))}
                <tr>
                  <td>Unassigned</td>
                  <td />
                  <td>{analytics.unassigned_count}</td>
                </tr>
              </tbody>
            </table>
          }
        >
          {({ handlers }) =>
            assigneeRows.length > 0 ? (
              <BarList rows={assigneeRows} handlers={handlers} />
            ) : (
              <p className="viz-note">No open task has an assignee.</p>
            )
          }
        </ChartCard>

        <ChartCard
          title="Progress by board"
          caption="Done tasks out of all tasks on each board"
          table={
            <table className="viz-table">
              <thead>
                <tr><th>Board</th><th>Done</th><th>Total</th><th>Overdue</th></tr>
              </thead>
              <tbody>
                {analytics.by_board.map((board) => (
                  <tr key={board.board_id}>
                    <td>{board.name}</td>
                    <td>{board.done_count}</td>
                    <td>{board.task_count}</td>
                    <td>{board.overdue_count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          }
        >
          {({ handlers }) => (
            <ul className="viz-meters">
              {analytics.by_board.map((board) => {
                const share = percent(board.done_count, board.task_count);
                return (
                  <li
                    key={board.board_id}
                    {...handlers(
                      `${board.name}: ${board.done_count} of ${plural(board.task_count, "task")} done (${share}%)` +
                        (board.overdue_count > 0 ? `, ${board.overdue_count} overdue` : ""),
                    )}
                  >
                    <span className="viz-meter-name">{board.name}</span>
                    <span className="viz-meter-track">
                      {board.done_count > 0 && (
                        <span className="viz-meter-fill" style={{ width: `${share}%` }} />
                      )}
                    </span>
                    <span className="viz-meter-figure">
                      {board.done_count}/{board.task_count}
                      {board.overdue_count > 0 && (
                        <span className="viz-meter-overdue">
                          <FontAwesomeIcon icon={faCircleExclamation} aria-hidden="true" />
                          {board.overdue_count} overdue
                        </span>
                      )}
                    </span>
                  </li>
                );
              })}
            </ul>
          )}
        </ChartCard>

        <ChartCard
          title="Tasks created per week"
          caption="Last 8 weeks, weeks start on Monday"
          table={
            <table className="viz-table">
              <thead>
                <tr><th>Week of</th><th>Tasks created</th></tr>
              </thead>
              <tbody>
                {weeks.map((week) => (
                  <tr key={week.week_start}>
                    <td>{formatWeek(week.week_start)}</td>
                    <td>{week.count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          }
        >
          {({ handlers }) => (
            <div className="viz-columns">
              <span className="viz-columns-max" aria-hidden="true">{weekMax}</span>
              <ol className="viz-columns-plot">
                {weeks.map((week, index) => (
                  <li
                    key={week.week_start}
                    {...handlers(
                      `Week of ${formatWeek(week.week_start)}: ${plural(week.count, "task")} created`,
                    )}
                  >
                    <span className="viz-column-slot">
                      {week.count > 0 && (
                        <span
                          className="viz-column"
                          style={{ height: `${(week.count / weekMax) * 100}%` }}
                        >
                          {/* Only the busiest and the current week are labelled. */}
                          {(index === busiest || index === weeks.length - 1) && (
                            <span className="viz-column-value">{week.count}</span>
                          )}
                        </span>
                      )}
                    </span>
                    <span className="viz-column-label">{formatWeek(week.week_start)}</span>
                  </li>
                ))}
              </ol>
            </div>
          )}
        </ChartCard>
      </div>
    </section>
  );
}
