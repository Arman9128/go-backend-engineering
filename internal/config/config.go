package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	HTTPAddr     string
	RedisAddr    string
	WorkerCount  int
	DBHost       string
	DBPort       int
	DBUser       string
	DBPassword   string
	DBName       string
	DBSSLMode    string
	CookieSecure bool
	AppOrigin    string
	// TrustedProxies is a comma-separated list of IP addresses and CIDR
	// prefixes whose X-Forwarded-For header is trusted.
	TrustedProxies string
	// SMTP sends board invitations; nil when SMTP_HOST is unset, and then
	// only registered users can be added to boards.
	SMTP *SMTPConfig
	// ActivityRetentionDays is how long task and board activity is kept.
	// Zero keeps it forever; a positive value enables a daily cleanup.
	ActivityRetentionDays int
}

// SMTPConfig describes the mail server. Security is "tls" (STARTTLS,
// required), "ssl" (TLS from the first byte, usually port 465) or "none"
// (plain text, for a relay on the same host only).
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	Security string
	From     string
	FromName string
}

// defaultTrustedProxies trusts proxies on the same host, such as the
// Next.js server in local development.
const defaultTrustedProxies = "127.0.0.0/8,::1"

// MaxActivityRetentionDays bounds ACTIVITY_RETENTION_DAYS at about 100
// years, so the cleanup cutoff is always a sensible date in the past.
const MaxActivityRetentionDays = 36500

func normalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid APP_ORIGIN: %w", err)
	}

	scheme := strings.ToLower(u.Scheme)

	if (scheme != "http" && scheme != "https") ||
		u.Host == "" ||
		u.User != nil ||
		(u.Path != "" && u.Path != "/") ||
		u.RawQuery != "" ||
		u.Fragment != "" ||
		u.Opaque != "" {
		return "", fmt.Errorf("invalid APP_ORIGIN: expected an absolute HTTP or HTTPS origin")
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("invalid APP_ORIGIN: hostname is required")
	}

	port := u.Port()
	if port != "" {
		portNumber, err := strconv.Atoi(port)
		if err != nil || portNumber < 1 || portNumber > 65535 {
			return "", fmt.Errorf("invalid APP_ORIGIN: port must be between 1 and 65535")
		}
		port = strconv.Itoa(portNumber)
	}

	if (scheme == "http" && port == "80") ||
		(scheme == "https" && port == "443") {
		port = ""
	}

	authority := host
	if port != "" {
		authority = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		authority = "[" + host + "]"
	}

	return scheme + "://" + authority, nil
}

func Load() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("load environment file: %w", err)
		}
	}

	port, err := strconv.Atoi(os.Getenv("DB_PORT"))
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid DB_PORT")
	}

	httpAddr := os.Getenv("HTTP_ADDR")
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	if httpAddr == "" {
		httpAddr = ":8080"
	}

	workerCount := 3
	if value := os.Getenv("WORKER_COUNT"); value != "" {
		workerCount, err = strconv.Atoi(value)
		if err != nil || workerCount <= 0 {
			return nil, fmt.Errorf("invalid WORKER_COUNT: must be a positive integer")
		}
	}

	cookieSecureValue := strings.ToLower(strings.TrimSpace(os.Getenv("COOKIE_SECURE")))
	cookieSecure := false
	switch cookieSecureValue {
	case "":
	case "false":
	case "true":
		cookieSecure = true
	default:
		return nil, fmt.Errorf("invalid COOKIE_SECURE: expected true or false")
	}

	appOrigin, err := normalizeOrigin(os.Getenv("APP_ORIGIN"))
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(appOrigin, "https://") && !cookieSecure {
		return nil, fmt.Errorf("COOKIE_SECURE must be true when APP_ORIGIN uses HTTPS")
	}

	trustedProxies, set := os.LookupEnv("TRUSTED_PROXIES")
	if !set {
		trustedProxies = defaultTrustedProxies
	}

	retentionDays := 0
	if value := strings.TrimSpace(os.Getenv("ACTIVITY_RETENTION_DAYS")); value != "" {
		retentionDays, err = strconv.Atoi(value)
		if err != nil || retentionDays < 0 || retentionDays > MaxActivityRetentionDays {
			return nil, fmt.Errorf("invalid ACTIVITY_RETENTION_DAYS: must be 0 (keep forever) or a number of days from 1 to %d", MaxActivityRetentionDays)
		}
	}

	cfg := &Config{
		ActivityRetentionDays: retentionDays,
		TrustedProxies:        trustedProxies,
		HTTPAddr:              httpAddr,
		CookieSecure:          cookieSecure,
		AppOrigin:             appOrigin,
		RedisAddr:             redisAddr,
		WorkerCount:           workerCount,
		DBHost:                os.Getenv("DB_HOST"),
		DBPort:                port,
		DBUser:                os.Getenv("DB_USER"),
		DBPassword:            os.Getenv("DB_PASSWORD"),
		DBName:                os.Getenv("DB_NAME"),
		DBSSLMode:             os.Getenv("DB_SSLMODE"),
	}

	smtp, err := loadSMTP()
	if err != nil {
		return nil, err
	}
	cfg.SMTP = smtp

	if cfg.DBHost == "" {
		return nil, fmt.Errorf("DB_HOST is required")
	}

	if cfg.DBUser == "" {
		return nil, fmt.Errorf("DB_USER is required")
	}

	if cfg.DBPassword == "" {
		return nil, fmt.Errorf("DB_PASSWORD is required")
	}

	if cfg.DBName == "" {
		return nil, fmt.Errorf("DB_NAME is required")
	}

	if cfg.DBSSLMode == "" {
		return nil, fmt.Errorf("DB_SSLMODE is required")
	}

	return cfg, nil
}

func loadSMTP() (*SMTPConfig, error) {
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	if host == "" {
		return nil, nil
	}

	security := strings.ToLower(strings.TrimSpace(os.Getenv("SMTP_SECURE")))
	switch security {
	case "", "tls", "starttls", "false":
		security = "tls"
	case "ssl", "true":
		security = "ssl"
	case "none":
	default:
		return nil, fmt.Errorf("invalid SMTP_SECURE: expected tls, ssl or none")
	}

	port := 587
	if security == "ssl" {
		port = 465
	}
	if value := strings.TrimSpace(os.Getenv("SMTP_PORT")); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 65535 {
			return nil, fmt.Errorf("invalid SMTP_PORT")
		}
		port = parsed
	}

	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if from == "" {
		return nil, fmt.Errorf("SMTP_FROM is required when SMTP_HOST is set")
	}

	username := os.Getenv("SMTP_USER")
	password := os.Getenv("SMTP_PASS")
	if (username == "") != (password == "") {
		return nil, fmt.Errorf("SMTP_USER and SMTP_PASS must be set together")
	}
	if username != "" && security == "none" {
		return nil, fmt.Errorf("SMTP_SECURE=none cannot send a password: use tls or ssl")
	}

	return &SMTPConfig{
		Host:     host,
		Port:     port,
		Username: username,
		Password: password,
		Security: security,
		From:     from,
		FromName: strings.TrimSpace(os.Getenv("SMTP_FROM_NAME")),
	}, nil
}
