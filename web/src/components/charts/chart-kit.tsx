"use client";

import { useState, type ReactNode } from "react";
import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faChartSimple,
  faCircleCheck,
  faCircleExclamation,
  faTable,
} from "@fortawesome/free-solid-svg-icons";

// Charts use one hue: magnitude, not identity, is what they show. Colors
// live in CSS (.viz-*); see web/src/app/styles/27-analytics.css and
// 28-jobs.css.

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

export type TooltipHandlers = ReturnType<typeof useTooltip>["handlers"];

// ChartCard frames one chart and switches it to a table of the same data.
export function ChartCard({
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

export function plural(count: number, one: string, many = `${one}s`) {
  return `${count} ${count === 1 ? one : many}`;
}

export function percent(part: number, whole: number) {
  return whole === 0 ? 0 : Math.round((part / whole) * 100);
}

export function StatTile({
  label,
  value,
  detail,
  tone,
}: {
  label: string;
  value: ReactNode;
  detail?: string;
  tone?: "critical" | "warning" | "good";
}) {
  return (
    <div className={`viz-stat${tone ? ` viz-stat-${tone}` : ""}`}>
      <span className="viz-stat-label">
        {tone && (
          <FontAwesomeIcon
            icon={tone === "good" ? faCircleCheck : faCircleExclamation}
            aria-hidden="true"
          />
        )}
        {label}
      </span>
      <strong>{value}</strong>
      {detail && <span className="viz-stat-detail">{detail}</span>}
    </div>
  );
}

// BarList draws horizontal bars on one baseline, scaled to the largest value.
export function BarList({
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

// ColumnChart draws vertical columns on one baseline, scaled to the largest
// value, with the scale's top marked. Only the columns in labelled carry
// their value; every column has a tooltip.
export function ColumnChart({
  columns,
  labelled,
  handlers,
}: {
  columns: { key: string; label: string; value: number; tip: string }[];
  labelled: (index: number) => boolean;
  handlers: TooltipHandlers;
}) {
  const max = Math.max(1, ...columns.map((column) => column.value));
  return (
    <div className="viz-columns">
      <span className="viz-columns-max" aria-hidden="true">{max}</span>
      <ol className="viz-columns-plot">
        {columns.map((column, index) => (
          <li key={column.key} {...handlers(column.tip)}>
            <span className="viz-column-slot">
              {column.value > 0 && (
                <span
                  className="viz-column"
                  style={{ height: `${(column.value / max) * 100}%` }}
                >
                  {labelled(index) && (
                    <span className="viz-column-value">{column.value}</span>
                  )}
                </span>
              )}
            </span>
            <span className="viz-column-label">{column.label}</span>
          </li>
        ))}
      </ol>
    </div>
  );
}
