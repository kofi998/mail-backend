package db

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Pool is the global connection pool shared throughout the mail server pods
var Pool *pgxpool.Pool

// Connect establishes a connection to PostgreSQL and applies migrations.
func Connect(ctx context.Context) (*pgxpool.Pool, error) {
	host := os.Getenv("DB_HOST")
	port := os.Getenv("DB_PORT")
	user := os.Getenv("DB_USER")
	pass := os.Getenv("DB_PASSWORD")
	name := os.Getenv("DB_NAME")

	if host == "" { host = "localhost" }
	if port == "" { port = "5432" }
	if user == "" { user = "mail_admin" }
	if pass == "" { pass = "mail_secret" }
	if name == "" { name = "mail_backend" }

	connStr := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", user, pass, host, port, name)
	slog.Info("Connecting to PostgreSQL pool", "host", host, "port", port, "db", name)

	var pool *pgxpool.Pool
	var err error

	// 5-attempt retry loop to survive postgres container boot delays
	for i := 0; i < 5; i++ {
		pool, err = pgxpool.New(ctx, connStr)
		if err == nil {
			err = pool.Ping(ctx)
			if err == nil {
				break
			}
		}
		slog.Warn("PostgreSQL not ready, retrying in 2 seconds...", "attempt", i+1, "error", err)
		time.Sleep(2 * time.Second)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to connect to postgres: %w", err)
	}

	Pool = pool
	slog.Info("Successfully established connection to PostgreSQL")

	// Apply migrations automatically on startup
	if err := RunMigrations(ctx); err != nil {
		return nil, fmt.Errorf("failed to apply migrations: %w", err)
	}

	return pool, nil
}

// RunMigrations applies embedded migrations in lexicographical order.
func RunMigrations(ctx context.Context) error {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("failed to read migrations directory: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		filePath := "migrations/" + entry.Name()
		slog.Info("Applying migration", "file", entry.Name())

		content, err := migrationsFS.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("failed to read migration file %s: %w", filePath, err)
		}

		// Execute migration inside a safe database transaction
		tx, err := Pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("failed to start migration transaction: %w", err)
		}
		defer tx.Rollback(ctx)

		_, err = tx.Exec(ctx, string(content))
		if err != nil {
			return fmt.Errorf("failed to execute migration %s: %w", entry.Name(), err)
		}

		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("failed to commit migration transaction: %w", err)
		}
		slog.Info("Successfully applied database migration", "file", entry.Name())
	}

	return nil
}
