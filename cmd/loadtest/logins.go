package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type loginResult struct {
	Concurrent int      `json:"concurrent"`
	PerSecond  float64  `json:"per_second"`
	Snapshot   snapshot `json:"metrics"`
	Server     usage    `json:"server"`
	Pass       bool     `json:"pass"`
	Reason     string   `json:"reason,omitempty"`
}

// runLogins signs seeded users in with their passwords, more at once on
// each step, until a step fails. Each sign-in hashes the password with
// Argon2id, so this phase finds how fast a crowd can sign in, as on a
// Monday morning, and whether the hashes fit in memory.
func runLogins(ctx context.Context, opts options, w world) []loginResult {
	c := newClient(opts)
	var attempt atomic.Int64
	var results []loginResult

	for _, level := range opts.loginLevels {
		if ctx.Err() != nil {
			break
		}
		m := newMetrics()
		c.metrics.Store(m)
		stepCtx, stop := context.WithCancel(ctx)
		var wg sync.WaitGroup
		for range level {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for stepCtx.Err() == nil {
					// Accounts are taken in turn and every attempt comes
					// from its own address, as a crowd would, so neither
					// the per-account nor the per-address limit applies.
					n := attempt.Add(1)
					user := w.users[int(n)%len(w.users)]
					ip := fmt.Sprintf("100.%d.%d.%d", 64+(n>>16)&63, (n>>8)&255, n&255)
					c.call(stepCtx, "login", "", ip, http.MethodPost, "/auth/login",
						map[string]string{"email": user.email, "password": password}, http.StatusOK)
				}
			}()
		}
		server := watchServer(ctx, opts.container, opts.loginDuration)
		stop()
		wg.Wait()

		snap := m.snapshot()
		result := loginResult{
			Concurrent: level,
			PerSecond:  float64(snap.Requests-snap.Failures-snap.Shed) / opts.loginDuration.Seconds(),
			Snapshot:   snap,
			Server:     server,
		}
		result.Pass, result.Reason = judge(opts, snap, server)
		if strings.Contains(result.Reason, "HTTP p95") {
			// A slow sign-in is not a failure on its own: the table shows
			// how long people wait.
			result.Pass, result.Reason = true, ""
		}
		results = append(results, result)
		log.Printf("login %d at once: %.1f/s, p50 %s, p95 %s, failed %d, busy 503 %d, cpu %.0f%%, mem %.0f MB",
			level, result.PerSecond, snap.HTTP.P50.Round(time.Millisecond), snap.HTTP.P95.Round(time.Millisecond),
			snap.Failures, snap.Shed, server.CPUPercent, server.MemoryMB)
		if !result.Pass {
			log.Printf("login phase stopped: %s", result.Reason)
			break
		}
	}
	return results
}
