package main

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Config is the server's typed configuration, loaded from MES_* env vars.
type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	DBMaxConns   int32
	MaxBodyBytes int64
	CycleMin     time.Duration
	CycleMax     time.Duration
	TraceKeep    int64 // newest traces kept; older ones are pruned
	// IngestToken, when set, is required as "Authorization: Bearer <token>" on
	// every write. Empty (local dev) leaves writes open.
	IngestToken string
	// WebDir, when set, is the built web page served at /.
	WebDir string
}

// Dev defaults match docker-compose.yml, so the server runs with no setup.
const (
	defaultHTTPAddr     = ":8080"
	defaultDatabaseURL  = "postgres://mes:mes@localhost:5432/mes?sslmode=disable"
	defaultDBMaxConns   = 20
	defaultMaxBodyBytes = 10 << 20
	defaultCycleMin     = 5 * time.Minute
	defaultCycleMax     = 15 * time.Minute
	defaultTraceKeep    = 200_000
)

var errInvalidConfig = errors.New("config: invalid")

func loadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:    orDefault(getenv("MES_HTTP_ADDR"), defaultHTTPAddr),
		DatabaseURL: orDefault(getenv("MES_DATABASE_URL"), defaultDatabaseURL),
		IngestToken: getenv("MES_INGEST_TOKEN"),
		WebDir:      getenv("MES_WEB_DIR"),
	}
	maxConns, err := intVar(getenv, "MES_DB_MAX_CONNS", defaultDBMaxConns)
	if err != nil {
		return Config{}, err
	}
	cfg.DBMaxConns = int32(maxConns)
	if cfg.MaxBodyBytes, err = intVar(getenv, "MES_MAX_BODY_BYTES", defaultMaxBodyBytes); err != nil {
		return Config{}, err
	}
	if cfg.TraceKeep, err = intVar(getenv, "MES_TRACE_KEEP", defaultTraceKeep); err != nil {
		return Config{}, err
	}
	if cfg.CycleMin, err = durationVar(getenv, "MES_CYCLE_MIN", defaultCycleMin); err != nil {
		return Config{}, err
	}
	if cfg.CycleMax, err = durationVar(getenv, "MES_CYCLE_MAX", defaultCycleMax); err != nil {
		return Config{}, err
	}
	if cfg.CycleMin > cfg.CycleMax {
		return Config{}, fmt.Errorf("%w: MES_CYCLE_MIN %s > MES_CYCLE_MAX %s", errInvalidConfig, cfg.CycleMin, cfg.CycleMax)
	}
	return cfg, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func intVar(getenv func(string) string, key string, def int64) (int64, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %s=%q must be a positive integer", errInvalidConfig, key, v)
	}
	return n, nil
}

func durationVar(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s=%q must be a positive duration like 5m", errInvalidConfig, key, v)
	}
	return d, nil
}
