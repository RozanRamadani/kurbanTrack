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

type authScope struct {
	ActorID  int
	Role     string
	RegionRT string
	IsAdmin  bool
}

func extractAuthScope(c *fiber.Ctx) (authScope, error) {
	var scope authScope

	val := c.Locals("user_id")
	switch v := val.(type) {
	case int:
		scope.ActorID = v
	case int64:
		scope.ActorID = int(v)
	case float64:
		scope.ActorID = int(v)
	}
	if scope.ActorID <= 0 {
		return scope, c.Status(fiber.StatusUnauthorized).JSON(
			helper.ErrorResponse("Identitas pengguna pada token tidak valid", nil),
		)
	}

	roleVal, ok := c.Locals("role").(string)
	if !ok || !model.IsValidRole(roleVal) {
		return scope, c.Status(fiber.StatusUnauthorized).JSON(
			helper.ErrorResponse("Role pengguna pada token tidak valid", nil),
		)
	}
	scope.Role = roleVal
	scope.IsAdmin = roleVal == model.RoleAdmin

	if !scope.IsAdmin {
		var rt string
		switch r := c.Locals("region_rt").(type) {
		case string:
			rt = strings.TrimSpace(r)
		case *string:
			if r != nil {
				rt = strings.TrimSpace(*r)
			}
		}

		if rt == "" {
			return scope, c.Status(fiber.StatusForbidden).JSON(
				helper.ErrorResponse("Akses ditolak: region_rt wajib ada pada token untuk role non-admin", nil),
			)
		}
		scope.RegionRT = rt
	}

	return scope, nil
}

func (s *distributionService) ensureRegionAccess(c *fiber.Ctx, scope authScope, targetRT string) error {
	if scope.IsAdmin {
		return nil
	}
	if strings.TrimSpace(targetRT) != scope.RegionRT {
		return c.Status(fiber.StatusForbidden).JSON(
			helper.ErrorResponse("Akses ditolak: data berada di luar wilayah RT Anda", nil),
		)
	}
	return nil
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
	scope, err := extractAuthScope(c)
	if err != nil {
		return err
	}

	var req model.DistributionCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse("Format JSON request tidak valid", nil),
		)
	}

	// Pastikan actor/coordinator berasal dari JWT claims, bukan request body
	req.CoordinatorID = scope.ActorID

	if err := ValidateDistributionCreate(&req); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	if err := s.ensureRegionAccess(c, scope, req.RecipientRT); err != nil {
		return err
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
		CoordinatorID: scope.ActorID,
		RecipientNIK:  strings.TrimSpace(req.RecipientNIK),
		RecipientName: strings.TrimSpace(req.RecipientName),
		RecipientRT:   strings.TrimSpace(req.RecipientRT),
		Status:        model.DistributionStatusAllocated,
	}

	note := fmt.Sprintf("Alokasi kupon %s untuk %s (RT %s)", dist.CouponCode, dist.RecipientName, dist.RecipientRT)
	if err := s.repo.AllocateCouponTx(c.Context(), dist, scope.ActorID, note); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	return c.Status(fiber.StatusCreated).JSON(helper.Response{
		Success: true,
		Message: "Alokasi distribusi kupon berhasil dibuat",
		Data: fiber.Map{
			"distribution": sanitizeDistributionForScope(dist, scope),
			"actor_id":     scope.ActorID,
		},
	})
}

// FindAll menangani endpoint GET /api/v1/distributions.
func (s *distributionService) FindAll(c *fiber.Ctx) error {
	scope, err := extractAuthScope(c)
	if err != nil {
		return err
	}

	dists, err := s.repo.FindAll(c.Context())
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(
			helper.ErrorResponse("Terjadi kesalahan internal pada server", nil),
		)
	}

	if !scope.IsAdmin {
		filtered := make([]model.Distribution, 0, len(dists))
		for _, d := range dists {
			if strings.TrimSpace(d.RecipientRT) == scope.RegionRT {
				filtered = append(filtered, d)
			}
		}
		dists = filtered
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Daftar distribusi berhasil diambil",
		Data: fiber.Map{
			"distributions": sanitizeDistributionsForScope(dists, scope),
		},
	})
}

// Redeem menangani endpoint PATCH /api/v1/distributions/:code/redeem.
func (s *distributionService) Redeem(c *fiber.Ctx) error {
	scope, err := extractAuthScope(c)
	if err != nil {
		return err
	}

	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	existing, err := s.repo.FindByCouponCode(c.Context(), code)
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	if err := s.ensureRegionAccess(c, scope, existing.RecipientRT); err != nil {
		return err
	}

	dist, err := s.repo.RedeemCouponTx(c.Context(), code, scope.ActorID, "Penebusan kupon distribusi")
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Kupon distribusi berhasil ditebus",
		Data: fiber.Map{
			"distribution": sanitizeDistributionForScope(dist, scope),
			"actor_id":     scope.ActorID,
		},
	})
}

// Cancel menangani endpoint PATCH /api/v1/distributions/:code/cancel.
func (s *distributionService) Cancel(c *fiber.Ctx) error {
	scope, err := extractAuthScope(c)
	if err != nil {
		return err
	}

	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	existing, err := s.repo.FindByCouponCode(c.Context(), code)
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	if err := s.ensureRegionAccess(c, scope, existing.RecipientRT); err != nil {
		return err
	}

	dist, err := s.repo.CancelCouponTx(c.Context(), code, scope.ActorID, "Pembatalan kupon distribusi")
	if err != nil {
		status, resp := mapDistributionServiceError(err)
		return c.Status(status).JSON(resp)
	}

	return c.Status(fiber.StatusOK).JSON(helper.Response{
		Success: true,
		Message: "Kupon distribusi berhasil dibatalkan",
		Data: fiber.Map{
			"distribution": sanitizeDistributionForScope(dist, scope),
			"actor_id":     scope.ActorID,
		},
	})
}

// GetLogs menangani endpoint GET /api/v1/distributions/:code/logs.
func (s *distributionService) GetLogs(c *fiber.Ctx) error {
	scope, err := extractAuthScope(c)
	if err != nil {
		return err
	}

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

	if err := s.ensureRegionAccess(c, scope, dist.RecipientRT); err != nil {
		return err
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

func maskNIK(nik string) string {
	trimmed := strings.TrimSpace(nik)
	if trimmed == "" {
		return trimmed
	}

	runes := []rune(trimmed)
	n := len(runes)
	if n <= 8 {
		return strings.Repeat("*", n)
	}

	// Tampilkan 4 karakter awal dan 4 karakter akhir, sisanya '*'
	masked := make([]rune, n)
	for i := 0; i < n; i++ {
		if i < 4 || i >= n-4 {
			masked[i] = runes[i]
		} else {
			masked[i] = '*'
		}
	}
	return string(masked)
}

func sanitizeDistributionForScope(dist *model.Distribution, scope authScope) *model.Distribution {
	if dist == nil {
		return nil
	}
	copied := *dist
	if !scope.IsAdmin {
		copied.RecipientNIK = maskNIK(copied.RecipientNIK)
	}
	return &copied
}

func sanitizeDistributionsForScope(dists []model.Distribution, scope authScope) []model.Distribution {
	result := make([]model.Distribution, 0, len(dists))
	for _, d := range dists {
		if !scope.IsAdmin {
			d.RecipientNIK = maskNIK(d.RecipientNIK)
		}
		result = append(result, d)
	}
	return result
}
