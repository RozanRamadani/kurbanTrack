package database_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"kurbantrack-backend/database"
)

func TestPostgresConnection_Live(t *testing.T) {
	testDBURL := os.Getenv("TEST_DATABASE_URL")
	if testDBURL == "" {
		t.Skip("Melewati live database test: environment variable TEST_DATABASE_URL tidak disetel")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	pool, err := database.NewPostgresPool(ctx, testDBURL)
	if err != nil {
		t.Fatalf("Gagal membuat connection pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("Gagal melakukan ping ke PostgreSQL pada TEST_DATABASE_URL: %v", err)
	}
}

func TestNewPostgresPool_InvalidDSN_DoesNotLeakCredentials(t *testing.T) {
	secret := "DummySecretPass987!"
	testCases := []struct {
		name string
		dsn  string
	}{
		{
			name: "malformed_url_dsn",
			dsn:  "postgres://postgres:" + secret + "@127.0.0.1:invalidport/kurbantrack_db?sslmode=disable",
		},
		{
			name: "malformed_libpq_dsn",
			dsn:  "host=localhost port=invalidport user=postgres password=" + secret + " dbname=kurbantrack_db",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pool, err := database.NewPostgresPool(context.Background(), tc.dsn)
			if err == nil {
				if pool != nil {
					pool.Close()
				}
				t.Fatalf("ekspektasi error untuk DSN tidak valid (%s), didapat nil", tc.name)
			}
			if pool != nil {
				pool.Close()
				t.Errorf("ekspektasi pool nil saat parse DSN gagal (%s)", tc.name)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error NewPostgresPool membocorkan password pada kasus %s: %s", tc.name, err.Error())
			}
		})
	}
}

func TestConnectPostgres_InvalidDSN_FailsFastWithoutCredentialLeak(t *testing.T) {
	secret := "DummySecretConnect654!"
	testCases := []struct {
		name string
		dsn  string
	}{
		{
			name: "malformed_url_dsn",
			dsn:  "postgres://postgres:" + secret + "@127.0.0.1:invalidport/kurbantrack_db?sslmode=disable",
		},
		{
			name: "malformed_libpq_dsn",
			dsn:  "host=localhost port=invalidport user=postgres password=" + secret + " dbname=kurbantrack_db",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			pool, err := database.ConnectPostgres(ctx, tc.dsn)
			if err == nil {
				if pool != nil {
					pool.Close()
				}
				t.Fatalf("ekspektasi error fail-fast untuk DSN tidak valid (%s), didapat nil", tc.name)
			}
			if pool != nil {
				pool.Close()
				t.Errorf("ekspektasi pool nil saat ConnectPostgres gagal (%s)", tc.name)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error ConnectPostgres membocorkan password pada kasus %s: %s", tc.name, err.Error())
			}
		})
	}
}
