package database

import (
	"net/url"
	"testing"

	"hotel-management-backend/internal/config"
)

func TestDatabaseDSN(t *testing.T) {
	cfg := &config.Config{DBHost: "localhost", DBPort: "5432", DBUser: "user", DBPassword: "p@ss:/#%", DBName: "hotel", DBSSLMode: "disable"}
	u, err := url.Parse(databaseDSN(cfg))
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	if password != cfg.DBPassword || u.Path != "/hotel" {
		t.Fatal("connection components were not preserved")
	}
	cfg.DatabaseURL = "postgres://example.test/hotel"
	if databaseDSN(cfg) != cfg.DatabaseURL {
		t.Fatal("DATABASE_URL should take precedence")
	}
}
