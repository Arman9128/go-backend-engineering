// Package testdb gives integration tests a PostgreSQL database of their
// own: a fresh schema with every migration applied, dropped when the test
// ends. Tests never touch the tables of the database they connect to, so
// they run the same against a developer's database and an empty one in CI.
package testdb

import (
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
)

// New returns a connection pool whose connections all use a new schema
// with the migrations applied. It skips the test unless
// POSTGRES_INTEGRATION=1.
func New(t testing.TB) *sql.DB {
	t.Helper()
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 to run PostgreSQL integration tests")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	admin, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	schema := "test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		admin.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
		admin.Close()
	})

	// search_path in the DSN puts every pooled connection in the schema.
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DBUser, cfg.DBPassword),
		Host:     net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort)),
		Path:     "/" + cfg.DBName,
		RawQuery: url.Values{"sslmode": {cfg.DBSSLMode}, "search_path": {schema}}.Encode(),
	}
	db, err := sql.Open("pgx", dsn.String())
	if err != nil {
		t.Fatalf("open test schema: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	var current string
	if err := db.QueryRow("SELECT current_schema()").Scan(&current); err != nil || current != schema {
		t.Fatalf("test connection uses schema %q (%v), want %q", current, err, schema)
	}
	if err := applyMigrations(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func applyMigrations(db *sql.DB) error {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return fmt.Errorf("locate the migrations")
	}
	migrations, err := filepath.Glob(filepath.Join(filepath.Dir(file), "..", "..", "migrations", "*.up.sql"))
	if err != nil || len(migrations) == 0 {
		return fmt.Errorf("find migrations: %v (found %d)", err, len(migrations))
	}
	for _, migration := range migrations {
		content, err := os.ReadFile(migration)
		if err != nil {
			return fmt.Errorf("read %s: %w", migration, err)
		}
		if _, err := db.Exec(string(content)); err != nil {
			return fmt.Errorf("apply %s: %w", migration, err)
		}
	}
	return nil
}
