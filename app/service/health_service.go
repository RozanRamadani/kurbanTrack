package service

import (
	"context"
	"log"
	"os"
	"time"

	"kurbantrack-backend/helper"

	"github.com/gofiber/fiber/v2"
)

const sanitizedHealthDBError = "Database connection unavailable"

// DBPinger mendefinisikan interface sederhana untuk pengecekan koneksi database.
type DBPinger interface {
	Ping(ctx context.Context) error
}

type HealthService struct {
	db        DBPinger
	errLogger *log.Logger
}

// NewHealthService membuat instance HealthService dengan dependency injection DBPinger.
func NewHealthService(db DBPinger) *HealthService {
	return NewHealthServiceWithLogger(db, nil)
}

// NewHealthServiceWithLogger membuat instance HealthService dengan logger error internal opsional.
func NewHealthServiceWithLogger(db DBPinger, errLogger *log.Logger) *HealthService {
	if errLogger == nil {
		errLogger = log.New(os.Stderr, "[ERROR] ", log.Ldate|log.Ltime|log.Lshortfile)
	}
	return &HealthService{
		db:        db,
		errLogger: errLogger,
	}
}

func (s *HealthService) logError(format string, args ...any) {
	if s.errLogger != nil {
		s.errLogger.Printf(format, args...)
	}
}

// CheckHealth menangani endpoint healthcheck HTTP untuk memeriksa status server dan database.
func (s *HealthService) CheckHealth(c *fiber.Ctx) error {
	dbStatus := "connected"
	dbHealthy := true

	if s.db == nil {
		dbStatus = "uninitialized"
		dbHealthy = false
		s.logError("healthcheck database error: PostgreSQL pool is not initialized")
	} else {
		ctx, cancel := context.WithTimeout(c.Context(), 2*time.Second)
		defer cancel()

		if err := s.db.Ping(ctx); err != nil {
			dbStatus = "disconnected"
			dbHealthy = false
			s.logError("healthcheck database ping failed: %v", err)
		}
	}

	healthData := fiber.Map{
		"server":   "healthy",
		"database": dbStatus,
	}

	if !dbHealthy {
		healthData["database_error"] = sanitizedHealthDBError
		return c.Status(fiber.StatusServiceUnavailable).JSON(helper.Response{
			Success: false,
			Message: "Service partially unavailable",
			Data:    healthData,
			Error:   sanitizedHealthDBError,
		})
	}

	return c.Status(fiber.StatusOK).JSON(
		helper.SuccessResponse("Service is healthy", healthData),
	)
}
