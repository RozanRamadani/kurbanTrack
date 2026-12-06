package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"kurbantrack-backend/app/model"
	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/helper"

	"github.com/gofiber/fiber/v2"
)

// DistributionService mendefinisikan interface untuk endpoint fitur distribusi.
type DistributionService interface {
	Create(c *fiber.Ctx) error
	FindAll(c *fiber.Ctx) error
	Redeem(c *fiber.Ctx) error
	Cancel(c *fiber.Ctx) error
	GetLogs(c *fiber.Ctx) error
}

type distributionService struct {
	repo       repository.DistributionRepository
	animalRepo repository.AnimalRepository
	logRepo    repository.DistributionLogRepository
}

// NewDistributionService menginisialisasi DistributionService dengan dependency injection
// DistributionRepository, AnimalRepository, dan DistributionLogRepository.
func NewDistributionService(
	repo repository.DistributionRepository,
	animalRepo repository.AnimalRepository,
	logRepo repository.DistributionLogRepository,
) DistributionService {
	return &distributionService{
		repo:       repo,
		animalRepo: animalRepo,
		logRepo:    logRepo,
	}
}

func extractActorID(c *fiber.Ctx) (int, bool) {
	val := c.Locals("user_id")
	var actorID int

	switch v := val.(type) {
	case int:
		actorID = v
	case int64:
		actorID = int(v)
	case float64:
		actorID = int(v)
	default:
		return 0, false
	}

	if actorID <= 0 {
		return 0, false
	}

	return actorID, true
}

func mapDistributionServiceError(err error) (int, helper.Response) {
	var valErr *ValidationError
	if errors.As(err, &valErr) {
		return fiber.StatusBadRequest, helper.ErrorResponse(valErr.Message, fiber.Map{
			"field": valErr.Field,
		})
	}

	switch {
	case errors.Is(err, repository.ErrNotFound):
		return fiber.StatusNotFound, helper.ErrorResponse("Data tidak ditemukan", nil)
	case errors.Is(err, repository.ErrConflict):
		return fiber.StatusConflict, helper.ErrorResponse("Data duplikat / konflik dengan data yang sudah ada", nil)
	case errors.Is(err, repository.ErrQuotaExceeded):
		return fiber.StatusConflict, helper.ErrorResponse("Kuota paket daging hewan sudah habis", nil)
	case errors.Is(err, repository.ErrInvalidStatusTransition):
		return fiber.StatusConflict, helper.ErrorResponse("Transisi status kupon tidak valid", nil)
	case errors.Is(err, repository.ErrForeignKeyViolation), errors.Is(err, repository.ErrConstraintViolation):
		return fiber.StatusBadRequest, helper.ErrorResponse("Data referensi atau batasan integritas tidak valid", nil)
	default:
		return fiber.StatusInternalServerError, helper.ErrorResponse("Terjadi kesalahan internal pada server", nil)
	}
}

// Create menangani endpoint POST /api/v1/distributions.
func (s *distributionService) Create(c *fiber.Ctx) error {
	actorID, ok := extractActorID(c)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(
			helper.ErrorResponse("Identitas pengguna pada token tidak valid", nil),
		)
	}

	var req model.DistributionCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse("Format JSON request tidak valid", nil),
		)
	}

	// Pastikan actor/coordinator berasal dari JWT claims, bukan request body
	req.CoordinatorID = actorID

	if err := ValidateDistributionCreate(&req); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	animal, err := s.animalRepo.FindByID(c.Context(), req.AnimalID)
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	if err := ValidateAnimalForDistribution(animal); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	couponCode := fmt.Sprintf("CPN-%d-%d", req.AnimalID, time.Now().UTC().UnixNano())
	dist := &model.Distribution{
		CouponCode:    couponCode,
		AnimalID:      req.AnimalID,
		CoordinatorID: actorID,
		RecipientNIK:  strings.TrimSpace(req.RecipientNIK),
		RecipientName: strings.TrimSpace(req.RecipientName),
		RecipientRT:   strings.TrimSpace(req.RecipientRT),
		Status:        model.DistributionStatusAllocated,
	}

	note := fmt.Sprintf("Alokasi kupon %s untuk %s (RT %s)", dist.CouponCode, dist.RecipientName, dist.RecipientRT)
	if err := s.repo.AllocateCouponTx(c.Context(), dist, actorID, note); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	return c.Status(fiber.StatusCreated).JSON(helper.Response{
		Success: true,
		Message: "Alokasi distribusi kupon berhasil dibuat",
		Data: fiber.Map{
			"distribution": dist,
			"actor_id":     actorID,
		},
	})
}

// FindAll menangani endpoint GET /api/v1/distributions.
func (s *distributionService) FindAll(c *fiber.Ctx) error {
	dists, err := s.repo.FindAll(c.Context())
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(
			helper.ErrorResponse("Terjadi kesalahan internal pada server", nil),
		)
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Daftar distribusi berhasil diambil",
		Data: fiber.Map{
			"distributions": dists,
		},
	})
}

// Redeem menangani endpoint PATCH /api/v1/distributions/:code/redeem.
func (s *distributionService) Redeem(c *fiber.Ctx) error {
	actorID, ok := extractActorID(c)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(
			helper.ErrorResponse("Identitas pengguna pada token tidak valid", nil),
		)
	}

	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	dist, err := s.repo.RedeemCouponTx(c.Context(), code, actorID, "Penebusan kupon distribusi")
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Kupon distribusi berhasil ditebus",
		Data: fiber.Map{
			"distribution": dist,
			"actor_id":     actorID,
		},
	})
}

// Cancel menangani endpoint PATCH /api/v1/distributions/:code/cancel.
func (s *distributionService) Cancel(c *fiber.Ctx) error {
	actorID, ok := extractActorID(c)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(
			helper.ErrorResponse("Identitas pengguna pada token tidak valid", nil),
		)
	}

	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	dist, err := s.repo.CancelCouponTx(c.Context(), code, actorID, "Pembatalan kupon distribusi")
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Kupon distribusi berhasil dibatalkan",
		Data: fiber.Map{
			"distribution": dist,
			"actor_id":     actorID,
		},
	})
}

// GetLogs menangani endpoint GET /api/v1/distributions/:code/logs.
func (s *distributionService) GetLogs(c *fiber.Ctx) error {
	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	dist, err := s.repo.FindByCouponCode(c.Context(), code)
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	logs, err := s.logRepo.FindByDistributionID(c.Context(), dist.ID)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(
			helper.ErrorResponse("Gagal mengambil riwayat log distribusi", nil),
		)
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Riwayat log distribusi berhasil diambil",
		Data: fiber.Map{
			"coupon_code":     dist.CouponCode,
			"distribution_id": dist.ID,
			"logs":            logs,
		},
	})
}
