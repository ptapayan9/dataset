package main

import (
	"testing"
	"time"
)

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := loadConfig(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8080" || cfg.DatabaseURL != "postgres://mes:mes@localhost:5432/mes?sslmode=disable" ||
		cfg.DBMaxConns != 20 || cfg.MaxBodyBytes != 10485760 ||
		cfg.CycleMin != 5*time.Minute || cfg.CycleMax != 15*time.Minute || cfg.TraceKeep != 200000 ||
		cfg.IngestToken != "" || cfg.WebDir != "" {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadConfigInvalid(t *testing.T) {
	for _, env := range []map[string]string{
		{"MES_CYCLE_MIN": "five"},
		{"MES_DB_MAX_CONNS": "0"},
		{"MES_TRACE_KEEP": "-1"},
		{"MES_CYCLE_MIN": "20m"}, // min > max
	} {
		if _, err := loadConfig(func(k string) string { return env[k] }); err == nil {
			t.Errorf("env %v: expected error", env)
		}
	}
}

func TestLoadConfigDeployVars(t *testing.T) {
	env := map[string]string{"MES_INGEST_TOKEN": "tok", "MES_WEB_DIR": "/app/web"}
	cfg, err := loadConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IngestToken != "tok" || cfg.WebDir != "/app/web" {
		t.Fatalf("cfg = %+v", cfg)
	}
}
