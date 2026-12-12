package config

import (
	"os"
	"testing"
)

func setTestEnv(t *testing.T) {
	t.Helper()

	t.Setenv("APP_ORIGIN", "http://localhost:8080")
	t.Setenv("COOKIE_SECURE", "")
	t.Setenv("DB_HOST", "localhost")
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_USER", "task_user")
	t.Setenv("DB_PASSWORD", "test_password")
	t.Setenv("DB_NAME", "task_platform")
	t.Setenv("DB_SSLMODE", "disable")
	t.Setenv("WORKER_COUNT", "")
	t.Setenv("ACTIVITY_RETENTION_DAYS", "")
	for _, name := range []string{"SMTP_HOST", "SMTP_PORT", "SMTP_USER", "SMTP_PASS", "SMTP_SECURE", "SMTP_FROM", "SMTP_FROM_NAME"} {
		t.Setenv(name, "")
	}
}

func TestLoadSMTP(t *testing.T) {
	t.Run("unset disables invitations", func(t *testing.T) {
		setTestEnv(t)
		cfg, err := Load()
		if err != nil || cfg.SMTP != nil {
			t.Fatalf("SMTP = %+v, %v; want nil", cfg.SMTP, err)
		}
	})

	t.Run("starttls with credentials", func(t *testing.T) {
		setTestEnv(t)
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_PORT", "587")
		t.Setenv("SMTP_SECURE", "tls")
		t.Setenv("SMTP_USER", "bot@example.com")
		t.Setenv("SMTP_PASS", "secret")
		t.Setenv("SMTP_FROM", "bot@example.com")
		t.Setenv("SMTP_FROM_NAME", "Task Platform")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		want := SMTPConfig{Host: "smtp.example.com", Port: 587, Username: "bot@example.com", Password: "secret",
			Security: "tls", From: "bot@example.com", FromName: "Task Platform"}
		if cfg.SMTP == nil || *cfg.SMTP != want {
			t.Fatalf("SMTP = %+v, want %+v", cfg.SMTP, want)
		}
	})

	t.Run("ssl defaults to port 465", func(t *testing.T) {
		setTestEnv(t)
		t.Setenv("SMTP_HOST", "smtp.example.com")
		t.Setenv("SMTP_SECURE", "ssl")
		t.Setenv("SMTP_FROM", "bot@example.com")
		cfg, err := Load()
		if err != nil || cfg.SMTP.Port != 465 || cfg.SMTP.Security != "ssl" {
			t.Fatalf("SMTP = %+v, %v", cfg.SMTP, err)
		}
	})

	for name, env := range map[string]map[string]string{
		"missing from":          {"SMTP_FROM": ""},
		"bad security":          {"SMTP_SECURE": "maybe"},
		"bad port":              {"SMTP_PORT": "70000"},
		"user without password": {"SMTP_USER": "bot", "SMTP_PASS": ""},
		"password in clear":     {"SMTP_SECURE": "none", "SMTP_USER": "bot", "SMTP_PASS": "secret"},
	} {
		t.Run(name, func(t *testing.T) {
			setTestEnv(t)
			t.Setenv("SMTP_HOST", "smtp.example.com")
			t.Setenv("SMTP_FROM", "bot@example.com")
			for key, value := range env {
				t.Setenv(key, value)
			}
			if _, err := Load(); err == nil {
				t.Fatal("Load() error = nil, want an error")
			}
		})
	}
}

func TestLoad(t *testing.T) {
	setTestEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.DBHost != "localhost" {
		t.Errorf("expected localhost, got %s", cfg.DBHost)
	}

	if cfg.DBPort != 5432 {
		t.Errorf("expected port 5432, got %d", cfg.DBPort)
	}

	if cfg.DBUser != "task_user" {
		t.Errorf("expected task_user, got %s", cfg.DBUser)
	}

	if cfg.DBName != "task_platform" {
		t.Errorf("expected task_platform, got %s", cfg.DBName)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	setTestEnv(t)
	t.Setenv("DB_PORT", "invalid")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for invalid DB_PORT")
	}
}

func TestLoadMissingHost(t *testing.T) {
	setTestEnv(t)
	t.Setenv("DB_HOST", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing DB_HOST")
	}
}

func TestLoadMissingPassword(t *testing.T) {
	setTestEnv(t)
	t.Setenv("DB_PASSWORD", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for missing DB_PASSWORD")
	}
}

func TestLoadDefaultHTTPAddr(t *testing.T) {
	setTestEnv(t)
	t.Setenv("HTTP_ADDR", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HTTPAddr != ":8080" {
		t.Errorf("expected :8080, got %s", cfg.HTTPAddr)
	}
}

func TestLoadCustomHTTPAddr(t *testing.T) {
	setTestEnv(t)
	t.Setenv("HTTP_ADDR", "127.0.0.1:9090")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Errorf("expected 127.0.0.1:9090, got %s", cfg.HTTPAddr)
	}
}

func TestLoadDefaultRedisAddr(t *testing.T) {
	setTestEnv(t)
	t.Setenv("REDIS_ADDR", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.RedisAddr != "localhost:6379" {
		t.Errorf("expected localhost:6379, got %s", cfg.RedisAddr)
	}
}

func TestLoadCustomRedisAddr(t *testing.T) {
	setTestEnv(t)
	t.Setenv("REDIS_ADDR", "127.0.0.1:6380")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.RedisAddr != "127.0.0.1:6380" {
		t.Errorf("expected 127.0.0.1:6380, got %s", cfg.RedisAddr)
	}
}

func TestLoadDefaultWorkerCount(t *testing.T) {
	setTestEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.WorkerCount != 3 {
		t.Errorf("expected worker count 3, got %d", cfg.WorkerCount)
	}
}

func TestLoadCustomWorkerCount(t *testing.T) {
	setTestEnv(t)
	t.Setenv("WORKER_COUNT", "5")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.WorkerCount != 5 {
		t.Errorf("expected worker count 5, got %d", cfg.WorkerCount)
	}
}

func TestLoadInvalidWorkerCount(t *testing.T) {
	setTestEnv(t)
	t.Setenv("WORKER_COUNT", "invalid")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for invalid WORKER_COUNT")
	}
}

func TestLoadZeroWorkerCount(t *testing.T) {
	setTestEnv(t)
	t.Setenv("WORKER_COUNT", "0")

	_, err := Load()
	if err == nil {
		t.Fatal("expected error for zero WORKER_COUNT")
	}
}

func TestLoadActivityRetentionDays(t *testing.T) {
	for name, tt := range map[string]struct {
		value     string
		want      int
		wantError bool
	}{
		"default keeps forever": {value: "", want: 0},
		"explicit zero":         {value: "0", want: 0},
		"positive":              {value: "90", want: 90},
		"surrounding spaces":    {value: " 30 ", want: 30},
		"maximum":               {value: "36500", want: 36500},
		"above maximum":         {value: "36501", wantError: true},
		"far above maximum":     {value: "999999", wantError: true},
		"negative":              {value: "-1", wantError: true},
		"not a number":          {value: "ninety", wantError: true},
		"fraction":              {value: "1.5", wantError: true},
	} {
		t.Run(name, func(t *testing.T) {
			setTestEnv(t)
			t.Setenv("ACTIVITY_RETENTION_DAYS", tt.value)

			cfg, err := Load()
			if tt.wantError {
				if err == nil {
					t.Fatal("Load() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.ActivityRetentionDays != tt.want {
				t.Fatalf("ActivityRetentionDays = %d, want %d", cfg.ActivityRetentionDays, tt.want)
			}
		})
	}
}

func TestNormalizeOrigin(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "HTTP origin", input: "http://localhost:8080", want: "http://localhost:8080"},
		{name: "uppercase scheme and host", input: "HTTP://LOCALHOST:8080", want: "http://localhost:8080"},
		{name: "trailing slash", input: "https://example.com/", want: "https://example.com"},
		{name: "default HTTP port", input: "http://example.com:80", want: "http://example.com"},
		{name: "default HTTPS port", input: "https://example.com:443", want: "https://example.com"},
		{name: "non-default port", input: "https://example.com:8443", want: "https://example.com:8443"},
		{name: "default port with leading zeros", input: "http://example.com:080", want: "http://example.com"},
		{name: "non-default port with leading zeros", input: "https://example.com:08443", want: "https://example.com:8443"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeOrigin(tt.input)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestNormalizeOriginRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "empty", input: ""},
		{name: "relative URL", input: "/login"},
		{name: "unsupported scheme", input: "ftp://example.com"},
		{name: "missing host", input: "https:///"},
		{name: "credentials", input: "https://user:password@example.com"},
		{name: "path", input: "https://example.com/app"},
		{name: "query", input: "https://example.com?x=1"},
		{name: "fragment", input: "https://example.com#section"},
		{name: "invalid port", input: "https://example.com:abc"},
		{name: "zero port", input: "https://example.com:0"},
		{name: "port above maximum", input: "https://example.com:65536"},
		{name: "port far above maximum", input: "https://example.com:99999"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := normalizeOrigin(tt.input); err == nil {
				t.Fatalf("expected error for %q", tt.input)
			}
		})
	}
}

func TestLoadMissingAppOrigin(t *testing.T) {
	setTestEnv(t)
	t.Setenv("APP_ORIGIN", "")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for missing APP_ORIGIN")
	}
}

func TestLoadCookieSecure(t *testing.T) {
	tests := []struct {
		name        string
		origin      string
		cookieValue string
		wantSecure  bool
		wantError   bool
	}{
		{name: "default false", origin: "http://localhost:8080", cookieValue: "", wantSecure: false},
		{name: "explicit false", origin: "http://localhost:8080", cookieValue: "false", wantSecure: false},
		{name: "explicit true", origin: "http://localhost:8080", cookieValue: "true", wantSecure: true},
		{name: "case and whitespace", origin: "http://localhost:8080", cookieValue: " TRUE ", wantSecure: true},
		{name: "invalid value", origin: "http://localhost:8080", cookieValue: "yes", wantError: true},
		{name: "HTTPS requires secure cookie", origin: "https://example.com", cookieValue: "false", wantError: true},
		{name: "HTTPS with secure cookie", origin: "https://example.com", cookieValue: "true", wantSecure: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTestEnv(t)
			t.Setenv("APP_ORIGIN", tt.origin)
			t.Setenv("COOKIE_SECURE", tt.cookieValue)

			cfg, err := Load()
			if tt.wantError {
				if err == nil {
					t.Fatal("expected configuration error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.CookieSecure != tt.wantSecure {
				t.Errorf("expected CookieSecure=%t, got %t", tt.wantSecure, cfg.CookieSecure)
			}
		})
	}
}

func TestLoadTrustedProxies(t *testing.T) {
	t.Run("defaults to loopback when unset", func(t *testing.T) {
		setTestEnv(t)
		t.Setenv("TRUSTED_PROXIES", "")
		os.Unsetenv("TRUSTED_PROXIES")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.TrustedProxies != "127.0.0.0/8,::1" {
			t.Fatalf("TrustedProxies = %q, want loopback default", cfg.TrustedProxies)
		}
	})

	t.Run("empty value trusts no one", func(t *testing.T) {
		setTestEnv(t)
		t.Setenv("TRUSTED_PROXIES", "")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.TrustedProxies != "" {
			t.Fatalf("TrustedProxies = %q, want empty", cfg.TrustedProxies)
		}
	})

	t.Run("custom value", func(t *testing.T) {
		setTestEnv(t)
		t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.TrustedProxies != "10.0.0.0/8" {
			t.Fatalf("TrustedProxies = %q, want %q", cfg.TrustedProxies, "10.0.0.0/8")
		}
	})
}
