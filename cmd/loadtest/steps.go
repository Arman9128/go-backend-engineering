package main

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type stepResult struct {
	Users    int      `json:"users"`
	Snapshot snapshot `json:"metrics"`
	Server   usage    `json:"server"`
	Pass     bool     `json:"pass"`
	Reason   string   `json:"reason,omitempty"`
}

// usage is the server's CPU and memory over a measured period.
type usage struct {
	CPUPercent float64 `json:"cpu_percent"` // of the container's CPU limit
	MemoryMB   float64 `json:"memory_peak_mb"`
	LimitMB    float64 `json:"memory_limit_mb"`
	OOMKills   int     `json:"oom_kills"`
	Down       bool    `json:"down"`
}

// runSteps adds users step by step until a step fails. It returns every
// step, the users of the last passing one and why the run stopped.
func runSteps(ctx context.Context, opts options, w world) ([]stepResult, int, string) {
	c := newClient(opts)
	runCtx, stopUsers := context.WithCancel(ctx)
	defer stopUsers()

	teams := make([]*team, len(w.teams))
	for i := range teams {
		teams[i] = &team{sent: make(map[int64]sentMove)}
	}

	var (
		results  []stepResult
		capacity int
		active   int
		wg       sync.WaitGroup
	)
	defer wg.Wait()
	defer stopUsers()

	for _, target := range opts.steps {
		if ctx.Err() != nil {
			return results, capacity, "interrupted"
		}
		log.Printf("step %d users: starting %d more", target, target-active)
		c.metrics.Store(newMetrics())

		spacing := opts.rampUp / time.Duration(max(1, target-active))
		for i := active; i < target; i++ {
			seeded := w.users[i]
			user := &virtualUser{
				c:       c,
				index:   i,
				token:   seeded.token,
				ip:      fmt.Sprintf("10.%d.%d.%d", (i>>16)&255, (i>>8)&255, i&255),
				boardID: w.teams[seeded.team].boardID,
				team:    teams[seeded.team],
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				user.run(runCtx)
			}()
			if !sleep(ctx, spacing) {
				return results, capacity, "interrupted"
			}
		}
		active = target
		if !sleep(ctx, opts.warmup) {
			return results, capacity, "interrupted"
		}

		m := newMetrics()
		c.metrics.Store(m)
		server := watchServer(ctx, opts.container, opts.measure)
		snap := m.snapshot()

		result := stepResult{Users: target, Snapshot: snap, Server: server}
		result.Pass, result.Reason = judge(opts, snap, server)
		results = append(results, result)
		log.Printf("step %d users: %s", target, describeStep(result, opts.measure))
		if !result.Pass {
			return results, capacity, result.Reason
		}
		capacity = target
	}
	return results, capacity, "all steps passed"
}

func judge(opts options, s snapshot, server usage) (bool, string) {
	switch {
	case server.Down && server.OOMKills > 0:
		return false, "server killed: out of memory"
	case server.Down:
		return false, "server stopped responding"
	case server.OOMKills > 0:
		return false, fmt.Sprintf("out of memory: %d processes killed", server.OOMKills)
	case s.Requests == 0:
		return false, "no requests completed"
	case s.ErrorShare > opts.maxErrors:
		return false, fmt.Sprintf("%.1f%% failed (%s)", s.ErrorShare*100, s.LastError)
	case s.HTTP.P95 > opts.maxP95:
		return false, fmt.Sprintf("HTTP p95 %s over %s", s.HTTP.P95.Round(time.Millisecond), opts.maxP95)
	case s.Delivery.Count > 0 && s.Delivery.P95 > opts.maxWSP95:
		return false, fmt.Sprintf("WebSocket delivery p95 %s over %s", s.Delivery.P95.Round(time.Millisecond), opts.maxWSP95)
	}
	return true, ""
}

func describeStep(r stepResult, measured time.Duration) string {
	s := r.Snapshot
	status := "PASS"
	if !r.Pass {
		status = "FAIL: " + r.Reason
	}
	return fmt.Sprintf("%d req (%.0f/s), p50 %s, p95 %s, p99 %s, ws p95 %s, failed %d, conflicts %d, ws drops %d, cpu %.0f%%, mem %.0f MB — %s",
		s.Requests, float64(s.Requests)/measured.Seconds(), s.HTTP.P50.Round(time.Millisecond), s.HTTP.P95.Round(time.Millisecond),
		s.HTTP.P99.Round(time.Millisecond), s.Delivery.P95.Round(time.Millisecond), s.Failures, s.Conflicts,
		s.Dropped, r.Server.CPUPercent, r.Server.MemoryMB, status)
}

// watchServer waits for d and reports the container's CPU use over it and
// its highest memory use, sampled every two seconds.
func watchServer(ctx context.Context, container string, d time.Duration) usage {
	if container == "" {
		sleep(ctx, d)
		return usage{}
	}
	start, err := readCgroup(container)
	if err != nil {
		return down(container)
	}
	began := time.Now()
	peak := start.memory
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if !sleep(ctx, min(2*time.Second, time.Until(deadline))) {
			break
		}
		sample, err := readCgroup(container)
		if err != nil {
			return down(container)
		}
		peak = max(peak, sample.memory)
	}
	end, err := readCgroup(container)
	if err != nil {
		return down(container)
	}
	peak = max(peak, end.memory)

	elapsed := time.Since(began).Seconds()
	cpu := 0.0
	if end.cpus > 0 && elapsed > 0 {
		cpu = float64(end.cpuMicros-start.cpuMicros) / 1e6 / elapsed / end.cpus * 100
	}
	return usage{
		CPUPercent: cpu,
		MemoryMB:   float64(peak) / (1 << 20),
		LimitMB:    float64(end.memoryLimit) / (1 << 20),
		OOMKills:   end.oomKills - start.oomKills,
	}
}

type cgroupReading struct {
	cpuMicros   int64
	cpus        float64
	memory      int64
	memoryLimit int64
	oomKills    int
}

// down reports a stopped container, noting when the kernel killed it for
// memory.
func down(container string) usage {
	out, err := exec.Command("docker", "inspect", "-f", "{{.State.OOMKilled}}", container).Output()
	if err == nil && strings.TrimSpace(string(out)) == "true" {
		return usage{Down: true, OOMKills: 1}
	}
	return usage{Down: true}
}

// readCgroup reads the container's own cgroup (v2) through docker exec.
func readCgroup(container string) (cgroupReading, error) {
	out, err := exec.Command("docker", "exec", container, "sh", "-c",
		"cat /sys/fs/cgroup/cpu.stat; echo max_cpu $(cat /sys/fs/cgroup/cpu.max); "+
			"echo memory_current $(cat /sys/fs/cgroup/memory.current); "+
			"echo memory_max $(cat /sys/fs/cgroup/memory.max); cat /sys/fs/cgroup/memory.events").Output()
	if err != nil {
		return cgroupReading{}, err
	}
	var r cgroupReading
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		value, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "usage_usec":
			r.cpuMicros = value
		case "max_cpu":
			if len(fields) == 3 && fields[1] != "max" {
				period, _ := strconv.ParseFloat(fields[2], 64)
				if period > 0 {
					r.cpus = float64(value) / period
				}
			}
		case "memory_current":
			r.memory = value
		case "memory_max":
			r.memoryLimit = value
		case "oom_kill":
			r.oomKills = int(value)
		}
	}
	return r, nil
}
