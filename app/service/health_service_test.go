package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"kurbantrack-backend/app/service"

	"github.com/gofiber/fiber/v2"
)

// mockDBPinger adalah implementasi tiruan DBPinger untuk keperluan pengujian unit.
type mockDBPinger struct {
	pingFunc func(ctx context.Context) error
}

func (m *mockDBPinger) Ping(ctx context.Context) error {
	if m.pingFunc != nil {
		return m.pingFunc(ctx)
	}
	return nil
}

type healthResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Server        string `json:"server"`
		Database      string `json:"database"`
		DatabaseError string `json:"database_error,omitempty"`
	} `json:"data"`
	Error string `json:"error,omitempty"`
}

func TestHealthService_CheckHealth_Success(t *testing.T) {
	// Kondisi 1: Database berhasil di-ping (Ping() mengembalikan nil) -> HTTP 200
	mockDB := &mockDBPinger{
		pingFunc: func(ctx context.Context) error {
			return nil
		},
	}

	svc := service.NewHealthService(mockDB)
	app := fiber.New()
	app.Get("/health", svc.CheckHealth)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal melakukan request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status code %d, didapat %d", http.StatusOK, resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	var res healthResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("Gagal unmarshal response JSON: %v", err)
	}

	if !res.Success {
		t.Errorf("Ekspektasi success true, didapat false")
	}
	if res.Data.Server != "healthy" {
		t.Errorf("Ekspektasi server 'healthy', didapat '%s'", res.Data.Server)
	}
	if res.Data.Database != "connected" {
		t.Errorf("Ekspektasi database 'connected', didapat '%s'", res.Data.Database)
	}
}

func TestHealthService_CheckHealth_DatabaseError(t *testing.T) {
	// Kondisi 2: Database gagal di-ping -> HTTP 503 dengan error tersanitasi dan detail tercatat di logger internal
	mockDB := &mockDBPinger{
		pingFunc: func(ctx context.Context) error {
			return errors.New("failed to connect to host=10.0.0.5 port=5432 user=postgres: connection refused")
		},
	}

	var logBuf bytes.Buffer
	errLogger := log.New(&logBuf, "[ERROR] ", 0)
	svc := service.NewHealthServiceWithLogger(mockDB, errLogger)
	app := fiber.New()
	app.Get("/health", svc.CheckHealth)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal melakukan request: %v", err)
	}

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("Ekspektasi status code %d, didapat %d", http.StatusServiceUnavailable, resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	rawBody := string(body)
	for _, sensitive := range []string{"10.0.0.5", "5432", "user=postgres", "connection refused"} {
		if strings.Contains(rawBody, sensitive) {
			t.Errorf("Response /health tidak boleh membocorkan detail koneksi (%q): %s", sensitive, rawBody)
		}
	}

	var res healthResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("Gagal unmarshal response JSON: %v", err)
	}

	if res.Success {
		t.Errorf("Ekspektasi success false, didapat true")
	}
	if res.Data.Database != "disconnected" {
		t.Errorf("Ekspektasi database 'disconnected', didapat '%s'", res.Data.Database)
	}
	if res.Data.DatabaseError != "Database connection unavailable" {
		t.Errorf("Ekspektasi database_error tersanitasi, didapat '%s'", res.Data.DatabaseError)
	}
	if res.Error != "Database connection unavailable" {
		t.Errorf("Ekspektasi error tersanitasi, didapat '%s'", res.Error)
	}

	logged := logBuf.String()
	if !strings.Contains(logged, "10.0.0.5") || !strings.Contains(logged, "connection refused") {
		t.Errorf("Logger internal harus mencatat detail error ping database, didapat: %s", logged)
	}
}

func TestHealthService_CheckHealth_Timeout(t *testing.T) {
	// Kondisi 3: Database mengalami timeout -> respons 503 tersanitasi, timeout dicatat di logger internal
	mockDB := &mockDBPinger{
		pingFunc: func(ctx context.Context) error {
			return context.DeadlineExceeded
		},
	}

	var logBuf bytes.Buffer
	errLogger := log.New(&logBuf, "[ERROR] ", 0)
	svc := service.NewHealthServiceWithLogger(mockDB, errLogger)
	app := fiber.New()
	app.Get("/health", svc.CheckHealth)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal melakukan request: %v", err)
	}

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("Ekspektasi status code %d, didapat %d", http.StatusServiceUnavailable, resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), context.DeadlineExceeded.Error()) {
		t.Errorf("Response timeout tidak boleh membocorkan raw error: %s", string(body))
	}

	var res healthResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("Gagal unmarshal response JSON: %v", err)
	}

	if res.Success {
		t.Errorf("Ekspektasi success false, didapat true")
	}
	if res.Data.Database != "disconnected" {
		t.Errorf("Ekspektasi database 'disconnected', didapat '%s'", res.Data.Database)
	}
	if res.Data.DatabaseError != "Database connection unavailable" || res.Error != "Database connection unavailable" {
		t.Errorf("Ekspektasi error tersanitasi, didapat database_error='%s' error='%s'", res.Data.DatabaseError, res.Error)
	}
	if !strings.Contains(logBuf.String(), context.DeadlineExceeded.Error()) {
		t.Errorf("Logger internal harus mencatat detail timeout, didapat: %s", logBuf.String())
	}
}

func TestHealthService_CheckHealth_UninitializedDB(t *testing.T) {
	var logBuf bytes.Buffer
	errLogger := log.New(&logBuf, "[ERROR] ", 0)
	svc := service.NewHealthServiceWithLogger(nil, errLogger)
	app := fiber.New()
	app.Get("/health", svc.CheckHealth)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal melakukan request: %v", err)
	}

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("Ekspektasi status code %d, didapat %d", http.StatusServiceUnavailable, resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "PostgreSQL pool is not initialized") {
		t.Errorf("Response tidak boleh membocorkan pesan internal uninitialized pool: %s", string(body))
	}

	var res healthResponse
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("Gagal unmarshal response JSON: %v", err)
	}

	if res.Success {
		t.Errorf("Ekspektasi success false, didapat true")
	}
	if res.Data.Database != "uninitialized" {
		t.Errorf("Ekspektasi database 'uninitialized', didapat '%s'", res.Data.Database)
	}
	if res.Data.DatabaseError != "Database connection unavailable" || res.Error != "Database connection unavailable" {
		t.Errorf("Ekspektasi error tersanitasi, didapat database_error='%s' error='%s'", res.Data.DatabaseError, res.Error)
	}
	if !strings.Contains(logBuf.String(), "PostgreSQL pool is not initialized") {
		t.Errorf("Logger internal harus mencatat uninitialized DB pool, didapat: %s", logBuf.String())
	}
}
