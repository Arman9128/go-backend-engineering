package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// The failure tests break a write while it runs and check that the database
// is left as it was before the request: a change is stored completely, with
// its activity and its outbox event, or not at all, and the API never
// reports success for a change it did not store.
//
// They send every change of the authorization matrix as the board's owner.

// snapshot returns a digest of every table's rows. Sessions are left out:
// authentication touches them on every request.
func (e *authzEnv) snapshot() map[string]string {
	e.t.Helper()
	rows, err := e.db.Query(`
		SELECT table_name FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'
		  AND table_name <> 'user_sessions'
		ORDER BY table_name
	`)
	if err != nil {
		e.t.Fatalf("list tables: %v", err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			e.t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	if len(tables) == 0 {
		e.t.Fatal("no tables to snapshot")
	}

	digests := make(map[string]string, len(tables))
	for _, table := range tables {
		var digest string
		if err := e.db.QueryRow(fmt.Sprintf(
			`SELECT md5(COALESCE(string_agg(r::text, ',' ORDER BY r::text), '')) FROM %q AS r`, table,
		)).Scan(&digest); err != nil {
			e.t.Fatalf("snapshot %s: %v", table, err)
		}
		digests[table] = digest
	}
	return digests
}

func changedTables(before, after map[string]string) []string {
	var changed []string
	for table, digest := range after {
		if before[table] != digest {
			changed = append(changed, table)
		}
	}
	slices.Sort(changed)
	return changed
}

// failure is a fault injected into the database with triggers, and removed
// by dropping its function.
type failure struct {
	name    string
	install func(e *authzEnv)
}

func (e *authzEnv) exec(query string) {
	e.t.Helper()
	if _, err := e.db.Exec(query); err != nil {
		e.t.Fatalf("%s: %v", strings.Fields(query)[0:3], err)
	}
}

func (e *authzEnv) removeFailures() {
	e.t.Helper()
	e.exec(`DROP FUNCTION IF EXISTS test_injected_failure() CASCADE`)
}

func failingFunction(body string) string {
	return `CREATE FUNCTION test_injected_failure() RETURNS trigger AS $$
		BEGIN ` + body + ` RETURN NULL; END;
	$$ LANGUAGE plpgsql`
}

// failAtCommit makes every transaction that wrote anything fail when it
// commits, after all of its statements ran.
var failAtCommit = failure{"commit", func(e *authzEnv) {
	e.exec(failingFunction(`RAISE EXCEPTION 'injected commit failure';`))
	for table := range e.snapshot() {
		e.exec(fmt.Sprintf(`
			CREATE CONSTRAINT TRIGGER test_injected_failure
			AFTER INSERT OR UPDATE OR DELETE ON %q
			DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW EXECUTE FUNCTION test_injected_failure()`, table))
	}
}}

// failOutbox makes writing an outbox event fail.
var failOutbox = failure{"outbox", func(e *authzEnv) {
	e.exec(failingFunction(`RAISE EXCEPTION 'injected outbox failure';`))
	e.exec(`CREATE TRIGGER test_injected_failure BEFORE INSERT ON outbox_events
		FOR EACH ROW EXECUTE FUNCTION test_injected_failure()`)
}}

// mutations are the matrix's changes the owner may make, archiving and
// restoring a task included.
func mutations() []authzCase {
	var result []authzCase
	for _, tc := range authzCases {
		if tc.method != http.MethodGet && tc.want[0] < 300 {
			result = append(result, tc)
		}
	}
	return result
}

func TestMutationsAreAtomicUnderFailures(t *testing.T) {
	env := newAuthzEnv(t)

	var withoutEvents []string
	for _, fault := range []failure{failAtCommit, failOutbox} {
		for _, tc := range mutations() {
			t.Run(fault.name+"/"+tc.name, func(t *testing.T) {
				env.t = t
				f := env.newFixture()
				path := tc.path(f, env)
				var body any
				if tc.body != nil {
					body = tc.body(f, env)
				}

				before := env.snapshot()
				fault.install(env)
				status, data := env.do(roleOwner, tc.method, path, body)
				env.removeFailures()

				switch {
				case status >= 500:
					if changed := changedTables(before, env.snapshot()); len(changed) > 0 {
						t.Errorf("failed %s %s left changes in %v", tc.method, path, changed)
					}
					// Nothing is left half done or locked: the same
					// request now succeeds.
					if status, data := env.do(roleOwner, tc.method, path, body); status != tc.want[0] {
						t.Errorf("retry of %s %s: status %d, want %d: %s", tc.method, path, status, tc.want[0], data)
					}
				case fault.name == "outbox" && status == tc.want[0]:
					// The change writes no outbox event, so nothing failed.
					withoutEvents = append(withoutEvents, tc.name)
				default:
					t.Errorf("%s %s under a %s failure: status %d, want a server error: %s",
						tc.method, path, fault.name, status, strings.TrimSpace(string(data)))
				}
			})
		}
	}
	env.t = t
	t.Logf("changes without an outbox event: %v", withoutEvents)
}

// TestCanceledRequestsLeaveNoPartialState gives up on requests while their
// transaction waits, as a browser that closes the page does, and checks
// that the server rolls them back.
func TestCanceledRequestsLeaveNoPartialState(t *testing.T) {
	env := newAuthzEnv(t)

	slow := []string{
		"create task", "update task", "move task", "delete task", "add comment",
		"delete status", "add member", "remove the viewer", "delete board",
		"archive task", "restore task",
	}
	cases := slices.DeleteFunc(mutations(), func(tc authzCase) bool { return !slices.Contains(slow, tc.name) })
	if len(cases) != len(slow) {
		t.Fatalf("found %d of the cases %v", len(cases), slow)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env.t = t
			f := env.newFixture()
			path := tc.path(f, env)
			var body any
			if tc.body != nil {
				body = tc.body(f, env)
			}

			before := env.snapshot()
			// Every write waits, so the request is inside its transaction
			// when the client goes away.
			env.exec(failingFunction(`PERFORM pg_sleep(5);`))
			for table := range before {
				env.exec(fmt.Sprintf(`CREATE TRIGGER test_injected_failure BEFORE INSERT OR UPDATE OR DELETE ON %q
					FOR EACH ROW EXECUTE FUNCTION test_injected_failure()`, table))
			}

			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() {
				_, _, err := env.tryContext(ctx, roleOwner, tc.method, path, body)
				done <- err
			}()
			// Give up once the request is inside its transaction, waiting
			// in a write.
			env.waitForSleepingWrite()
			cancel()
			if err := <-done; err == nil {
				t.Fatalf("%s %s finished before the client gave up", tc.method, path)
			}
			env.waitIdle()
			env.removeFailures()

			if changed := changedTables(before, env.snapshot()); len(changed) > 0 {
				t.Errorf("canceled %s %s left changes in %v", tc.method, path, changed)
			}
			if busy := env.openTransactions(); busy > 0 {
				t.Errorf("%d transactions are still open", busy)
			}
			if status, data := env.do(roleOwner, tc.method, path, body); status != tc.want[0] {
				t.Errorf("retry of %s %s: status %d, want %d: %s", tc.method, path, status, tc.want[0], data)
			}
		})
	}
}

// waitForSleepingWrite waits until a session of the test database sleeps in
// the injected trigger.
func (e *authzEnv) waitForSleepingWrite() {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var sleeping bool
		if err := e.db.QueryRow(`
			SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			               WHERE datname = current_database() AND wait_event = 'PgSleep'
			                 AND xact_start IS NOT NULL)
		`).Scan(&sleeping); err != nil {
			e.t.Fatalf("watch sessions: %v", err)
		}
		if sleeping {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatal("the request never reached a write")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitIdle waits until the server has finished every request, including
// those whose client is gone.
func (e *authzEnv) waitIdle() {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for e.inFlight.Load() > 0 {
		if time.Now().After(deadline) {
			e.t.Fatalf("%d requests are still running", e.inFlight.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// openTransactions counts the other database sessions that still hold
// locks on the test schema's tables.
func (e *authzEnv) openTransactions() int {
	e.t.Helper()
	var count int
	if err := e.db.QueryRow(`
		SELECT COUNT(DISTINCT l.pid)
		FROM pg_locks AS l
		JOIN pg_class AS c ON c.oid = l.relation
		JOIN pg_namespace AS n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND l.pid <> pg_backend_pid()
	`).Scan(&count); err != nil {
		e.t.Fatalf("count open transactions: %v", err)
	}
	return count
}
