package main

import (
	"fmt"
	"os"
	"time"
)

// printReport writes the results as Markdown tables to standard output.
func printReport(r report, opts options) {
	out := os.Stdout
	fmt.Fprintf(out, "\n## %s\n\n", r.Label)
	fmt.Fprintf(out, "Capacity: **%d concurrent active users** (stopped: %s).\n\n", r.Capacity, r.StoppedBy)
	fmt.Fprintf(out, "Each user keeps a WebSocket open and acts every %s on average, on boards of %d users. "+
		"Limits: HTTP p95 ≤ %s, WebSocket delivery p95 ≤ %s, failures ≤ %.0f%%.\n\n",
		opts.think, opts.teamSize, opts.maxP95, opts.maxWSP95, opts.maxErrors*100)

	fmt.Fprintln(out, "| Users | Req/s | p50 | p95 | p99 | WS p95 | Failed | 409 | CPU | Memory | Result |")
	fmt.Fprintln(out, "|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|")
	for _, s := range r.Steps {
		m := s.Snapshot
		result := "pass"
		if !s.Pass {
			result = s.Reason
		}
		fmt.Fprintf(out, "| %d | %.0f | %s | %s | %s | %s | %d | %d | %.0f%% | %.0f MB | %s |\n",
			s.Users, float64(m.Requests)/opts.measure.Seconds(), ms(m.HTTP.P50), ms(m.HTTP.P95), ms(m.HTTP.P99),
			ms(m.Delivery.P95), m.Failures+m.Dropped, m.Conflicts, s.Server.CPUPercent, s.Server.MemoryMB, result)
	}

	if len(r.Logins) == 0 {
		return
	}
	fmt.Fprintln(out, "\nSign-ins (Argon2id, 64 MiB per hash):")
	fmt.Fprintln(out, "\n| At once | Sign-ins/s | p50 | p95 | Failed | Busy (503) | CPU | Memory | Result |")
	fmt.Fprintln(out, "|---:|---:|---:|---:|---:|---:|---:|---:|---|")
	for _, l := range r.Logins {
		result := "pass"
		if !l.Pass {
			result = l.Reason
		}
		fmt.Fprintf(out, "| %d | %.1f | %s | %s | %d | %d | %.0f%% | %.0f MB | %s |\n",
			l.Concurrent, l.PerSecond, ms(l.Snapshot.HTTP.P50), ms(l.Snapshot.HTTP.P95),
			l.Snapshot.Failures, l.Snapshot.Shed, l.Server.CPUPercent, l.Server.MemoryMB, result)
	}
}

func ms(d time.Duration) string {
	if d == 0 {
		return "–"
	}
	if d < 10*time.Millisecond {
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}
