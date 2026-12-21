package database

import (
	"context"
	"fmt"
	"hotel-management-backend/internal/config"
	"net"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Connect(cfg *config.Config) (*pgxpool.Pool, error) {
	dsn := databaseDSN(cfg)
	if cfg.DatabaseURL == "" && cfg.DBName == "" {
		return nil, fmt.Errorf("set DATABASE_URL or DB_NAME and the PostgreSQL connection settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	dbPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf(
			"unable to create connection pool: %w",
			err,
		)
	}

	if err := dbPool.Ping(ctx); err != nil {
		dbPool.Close()

		return nil, fmt.Errorf(
			"database ping failed: %w",
			err,
		)
	}
	fmt.Println("Successfully connected to PostgreSQl with pgx1 ✅")
	return dbPool, err
}

func databaseDSN(cfg *config.Config) string {
	if cfg.DatabaseURL != "" {
		return cfg.DatabaseURL
	}
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(cfg.DBUser, cfg.DBPassword),
		Host:   net.JoinHostPort(cfg.DBHost, cfg.DBPort),
		Path:   "/" + cfg.DBName,
	}
	q := url.Values{}
	q.Set("sslmode", cfg.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}
func NewQueries(pool *pgxpool.Pool) *Queries {
	return New(pool) // New() is auto-provided by sqlc inside db.go
}
