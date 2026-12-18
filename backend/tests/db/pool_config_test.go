package db_test

import (
	"testing"
	"time"

	"github.com/Dhruv1249/Job-cruiser/backend/db"
)

/*
TestBuildPoolConfigDefaults verifies sensible PostgreSQL pool defaults so multi-query handlers do not starve small VMs.
*/
func TestBuildPoolConfigDefaults(t *testing.T) {
	t.Setenv("DB_MAX_CONNS", "")
	t.Setenv("DB_MIN_CONNS", "")
	t.Setenv("DB_MAX_CONN_LIFETIME_MINUTES", "")
	t.Setenv("DB_MAX_CONN_IDLE_MINUTES", "")

	poolConfig, err := db.BuildPoolConfig("postgres://user:pass@localhost:6432/jobcruiser?sslmode=disable")
	if err != nil {
		t.Fatalf("expected valid pool config, got error: %v", err)
	}
	if poolConfig.MaxConns != 20 {
		t.Errorf("expected default MaxConns 20, got %d", poolConfig.MaxConns)
	}
	if poolConfig.MinConns != 4 {
		t.Errorf("expected default MinConns 4, got %d", poolConfig.MinConns)
	}
	if poolConfig.MaxConnLifetime != 30*time.Minute {
		t.Errorf("expected default MaxConnLifetime 30m, got %v", poolConfig.MaxConnLifetime)
	}
	if poolConfig.MaxConnIdleTime != 5*time.Minute {
		t.Errorf("expected default MaxConnIdleTime 5m, got %v", poolConfig.MaxConnIdleTime)
	}
}

/*
TestBuildPoolConfigEnvOverrides verifies environment variable overrides and MinConns clamping against MaxConns.
*/
func TestBuildPoolConfigEnvOverrides(t *testing.T) {
	t.Setenv("DB_MAX_CONNS", "12")
	t.Setenv("DB_MIN_CONNS", "18")
	t.Setenv("DB_MAX_CONN_LIFETIME_MINUTES", "45")
	t.Setenv("DB_MAX_CONN_IDLE_MINUTES", "10")

	poolConfig, err := db.BuildPoolConfig("postgres://user:pass@localhost:6432/jobcruiser?sslmode=disable")
	if err != nil {
		t.Fatalf("expected valid pool config, got error: %v", err)
	}
	if poolConfig.MaxConns != 12 {
		t.Errorf("expected MaxConns 12, got %d", poolConfig.MaxConns)
	}
	if poolConfig.MinConns != 12 {
		t.Errorf("expected MinConns clamped to MaxConns 12, got %d", poolConfig.MinConns)
	}
	if poolConfig.MaxConnLifetime != 45*time.Minute {
		t.Errorf("expected MaxConnLifetime 45m, got %v", poolConfig.MaxConnLifetime)
	}
	if poolConfig.MaxConnIdleTime != 10*time.Minute {
		t.Errorf("expected MaxConnIdleTime 10m, got %v", poolConfig.MaxConnIdleTime)
	}
}

/*
TestBuildPoolConfigInvalidURLReturnsError verifies malformed database URLs fail fast instead of silently configuring invalid pools.
*/
func TestBuildPoolConfigInvalidURLReturnsError(t *testing.T) {
	if _, err := db.BuildPoolConfig("://not-a-valid-dsn"); err == nil {
		t.Fatal("expected error for invalid database DSN, got nil")
	}
}
