// The Go API's GET /admin/jobs response. Durations are milliseconds.

export type JobSnapshot = {
  generated_at: string;
  outbox: {
    pending: number;
    retrying: number;
    failed: number;
    oldest_pending_at: string | null;
    published_last_hour: number;
    publish_latency_p50_ms: number | null;
    publish_latency_p95_ms: number | null;
  };
  processing: {
    in_progress: number;
    stale: number;
    processed_last_hour: number;
    end_to_end_p50_ms: number | null;
    end_to_end_p95_ms: number | null;
  };
  hourly: { hour: string; created: number; published: number }[];
  by_type: { event_type: string; count: number }[];
  failures: {
    id: number;
    aggregate_type: string;
    aggregate_id: number;
    event_type: string;
    attempts: number;
    last_error: string;
    created_at: string;
    next_attempt_at: string | null;
    failed_at: string | null;
  }[];
  stream: {
    name: string;
    group: string;
    length: number;
    group_exists: boolean;
    pending: number;
    lag: number | null;
    last_delivered_id: string;
    oldest_pending_idle_ms: number;
    consumers: { name: string; pending: number; idle_ms: number; inactive_ms: number }[];
    error?: string;
  };
  dead_letters: {
    stream: string;
    count: number;
    recent: {
      id: string;
      original_message_id: string;
      event_id: number;
      event_type: string;
      attempts: number;
      reason: string;
      failed_at: string | null;
    }[];
  };
  workers: { configured: number };
};
