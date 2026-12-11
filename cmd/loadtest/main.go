// Command loadtest finds how many concurrent users one server running the
// whole application can serve. It seeds teams of users straight into the
// server's database, then adds active users step by step: each keeps a
// WebSocket open and works on the team's board like a person would. A step
// passes while latency and errors stay within the limits; the last passing
// step is the capacity. A separate phase measures how many sign-ins per
// second the server can hash.
//
// loadtest/run.sh starts one container per VPS size and runs this command
// against it.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type options struct {
	api       string
	dsn       string
	origin    string
	container string
	label     string

	steps     []int
	teamSize  int
	think     time.Duration
	rampUp    time.Duration
	warmup    time.Duration
	measure   time.Duration
	maxP95    time.Duration
	maxWSP95  time.Duration
	maxErrors float64

	loginLevels   []int
	seedUsers     int
	loginDuration time.Duration
	jsonOut       string
}

func main() {
	opts := parseFlags()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx, opts); err != nil {
		log.Fatal(err)
	}
}

func parseFlags() options {
	var o options
	var steps, logins string
	flag.StringVar(&o.api, "api", "http://127.0.0.1:18080", "API base URL")
	flag.StringVar(&o.dsn, "db", "postgres://postgres:loadtest@127.0.0.1:15432/postgres?sslmode=disable", "database of the server under test, for seeding")
	flag.StringVar(&o.origin, "origin", "http://loadtest.local", "APP_ORIGIN of the server")
	flag.StringVar(&o.container, "container", "", "Docker container of the server, for CPU and memory readings")
	flag.StringVar(&o.label, "label", "", "name of the server profile in the report")
	flag.StringVar(&steps, "steps", "25,50,100,200,300,400,600,800,1200,1600,2400,3200,4800,6400", "active users per step")
	flag.IntVar(&o.teamSize, "team", 10, "users per board")
	flag.DurationVar(&o.think, "think", 5*time.Second, "average pause between a user's actions")
	flag.DurationVar(&o.rampUp, "ramp", 10*time.Second, "time to bring a step's new users in")
	flag.DurationVar(&o.warmup, "warmup", 10*time.Second, "time before measuring a step")
	flag.DurationVar(&o.measure, "measure", 40*time.Second, "measured time of a step")
	flag.DurationVar(&o.maxP95, "max-p95", 500*time.Millisecond, "highest passing p95 of HTTP requests")
	flag.DurationVar(&o.maxWSP95, "max-ws-p95", 2*time.Second, "highest passing p95 of WebSocket delivery")
	flag.Float64Var(&o.maxErrors, "max-errors", 0.01, "highest passing share of failed requests")
	flag.StringVar(&logins, "logins", "1,2,4,8,16,32,64,128", "concurrent sign-ins per login step; empty skips the phase")
	flag.IntVar(&o.seedUsers, "seed", 5000, "users to seed at least; sign-ins take each account in turn, under its per-account limit")
	flag.DurationVar(&o.loginDuration, "login-duration", 15*time.Second, "duration of a login step")
	flag.StringVar(&o.jsonOut, "json", "", "file for the results as JSON")
	flag.Parse()

	var err error
	if o.steps, err = parseInts(steps); err != nil || len(o.steps) == 0 {
		log.Fatalf("invalid -steps %q", steps)
	}
	if o.loginLevels, err = parseInts(logins); err != nil {
		log.Fatalf("invalid -logins %q", logins)
	}
	if o.teamSize < 2 {
		log.Fatal("-team must be at least 2")
	}
	return o
}

func parseInts(text string) ([]int, error) {
	var values []int
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		value, err := strconv.Atoi(part)
		if err != nil || value <= 0 {
			return nil, fmt.Errorf("invalid number %q", part)
		}
		values = append(values, value)
	}
	return values, nil
}

// report is everything one run measured.
type report struct {
	Label     string        `json:"label"`
	Steps     []stepResult  `json:"steps"`
	Capacity  int           `json:"capacity"`
	StoppedBy string        `json:"stopped_by"`
	Logins    []loginResult `json:"logins"`
}

func run(ctx context.Context, opts options) error {
	db, err := sql.Open("pgx", opts.dsn)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	maxUsers := max(opts.steps[len(opts.steps)-1], opts.seedUsers)
	log.Printf("seeding %d users in teams of %d", maxUsers, opts.teamSize)
	world, err := seed(ctx, db, maxUsers, opts.teamSize)
	if err != nil {
		return err
	}

	result := report{Label: opts.label}
	result.Steps, result.Capacity, result.StoppedBy = runSteps(ctx, opts, world)
	if ctx.Err() == nil && len(opts.loginLevels) > 0 {
		result.Logins = runLogins(ctx, opts, world)
	}

	printReport(result, opts)
	if opts.jsonOut != "" {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(opts.jsonOut, data, 0o644); err != nil {
			return fmt.Errorf("write results: %w", err)
		}
	}
	if ctx.Err() != nil {
		return errors.New("interrupted")
	}
	return nil
}
