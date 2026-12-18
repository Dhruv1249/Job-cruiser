package db

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultPoolMaxConns        int32 = 20
	defaultPoolMinConns        int32 = 4
	defaultConnLifetimeMinutes       = 30
	defaultConnIdleMinutes           = 5
)

/*
BuildPoolConfig parses the PostgreSQL connection string and applies configurable connection pool sizing from environment variables.
*/
func BuildPoolConfig(databaseURL string) (*pgxpool.Config, error) {
	poolConfig, parseErr := pgxpool.ParseConfig(databaseURL)
	if parseErr != nil {
		return nil, parseErr
	}

	maxConns := readPositiveInt32Env("DB_MAX_CONNS", defaultPoolMaxConns)
	minConns := readPositiveInt32Env("DB_MIN_CONNS", defaultPoolMinConns)
	if minConns > maxConns {
		minConns = maxConns
	}

	lifetimeMinutes := readPositiveIntEnv("DB_MAX_CONN_LIFETIME_MINUTES", defaultConnLifetimeMinutes)
	idleMinutes := readPositiveIntEnv("DB_MAX_CONN_IDLE_MINUTES", defaultConnIdleMinutes)

	poolConfig.MaxConns = maxConns
	poolConfig.MinConns = minConns
	poolConfig.MaxConnLifetime = time.Duration(lifetimeMinutes) * time.Minute
	poolConfig.MaxConnIdleTime = time.Duration(idleMinutes) * time.Minute

	return poolConfig, nil
}

/*
NewPool creates a configured pgxpool.Pool using BuildPoolConfig.
*/
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	poolConfig, configErr := BuildPoolConfig(databaseURL)
	if configErr != nil {
		return nil, configErr
	}
	return pgxpool.NewWithConfig(ctx, poolConfig)
}

func readPositiveInt32Env(envName string, fallback int32) int32 {
	parsed := readPositiveIntEnv(envName, int(fallback))
	return int32(parsed)
}

func readPositiveIntEnv(envName string, fallback int) int {
	rawValue := strings.TrimSpace(os.Getenv(envName))
	if rawValue == "" {
		return fallback
	}
	parsedValue, err := strconv.Atoi(rawValue)
	if err != nil || parsedValue <= 0 {
		return fallback
	}
	return parsedValue
}
