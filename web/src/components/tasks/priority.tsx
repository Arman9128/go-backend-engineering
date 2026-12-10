import { FontAwesomeIcon } from "@fortawesome/react-fontawesome";
import {
  faAngleDown,
  faAngleUp,
  faAnglesDown,
  faAnglesUp,
  faEquals,
  type IconDefinition,
} from "@fortawesome/free-solid-svg-icons";

export type TaskPriority = "highest" | "high" | "medium" | "low" | "lowest";

export const DEFAULT_PRIORITY: TaskPriority = "medium";

// Ordered from most to least urgent, with Jira's icons and colors.
export const priorities: {
  value: TaskPriority;
  label: string;
  icon: IconDefinition;
  color: string;
}[] = [
  { value: "highest", label: "Highest", icon: faAnglesUp, color: "#cd1317" },
  { value: "high", label: "High", icon: faAngleUp, color: "#e9494a" },
  { value: "medium", label: "Medium", icon: faEquals, color: "#e97f33" },
  { value: "low", label: "Low", icon: faAngleDown, color: "#2d8738" },
  { value: "lowest", label: "Lowest", icon: faAnglesDown, color: "#57a55a" },
];

export function isPriority(value: unknown): value is TaskPriority {
  return priorities.some((priority) => priority.value === value);
}

function priorityInfo(value: TaskPriority) {
  return (
    priorities.find((priority) => priority.value === value) ??
    priorities.find((priority) => priority.value === DEFAULT_PRIORITY)!
  );
}

export function PriorityIcon({
  priority,
  withLabel = false,
}: {
  priority: TaskPriority;
  withLabel?: boolean;
}) {
  const info = priorityInfo(priority);

  return (
    <span
      className="priority-indicator"
      style={{ color: info.color }}
      title={`Priority: ${info.label}`}
    >
      <FontAwesomeIcon icon={info.icon} />
      {withLabel ? (
        <span className="priority-label">{info.label}</span>
      ) : (
        <span className="sr-only">Priority: {info.label}</span>
      )}
    </span>
  );
}

export function PrioritySelect({
  value,
  onChange,
  disabled,
}: {
  value: TaskPriority;
  onChange: (priority: TaskPriority) => void;
  disabled?: boolean;
}) {
  return (
    <div className="priority-select">
      <PriorityIcon priority={value} />
      <select
        value={value}
        onChange={(event) => onChange(event.target.value as TaskPriority)}
        disabled={disabled}
        aria-label="Priority"
      >
        {priorities.map((priority) => (
          <option key={priority.value} value={priority.value}>
            {priority.label}
          </option>
        ))}
      </select>
    </div>
  );
}

// descriptionText turns a description's HTML into plain text for previews.
// The result is rendered as text, never as HTML.
export function descriptionText(html: string): string {
  return html
    .replace(/<(br|\/p|\/li|\/h[1-6]|\/blockquote|\/pre)\s*\/?>/gi, " ")
    .replace(/<[^>]*>/g, "")
    .replace(/&nbsp;/g, " ")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&amp;/g, "&")
    .replace(/\s+/g, " ")
    .trim();
}
