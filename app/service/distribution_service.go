package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"kurbantrack-backend/app/model"
	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/helper"

	"github.com/gofiber/fiber/v2"
)

type DistributionService interface {
	Create(c *fiber.Ctx) error
	FindAll(c *fiber.Ctx) error
	Redeem(c *fiber.Ctx) error
	Cancel(c *fiber.Ctx) error
}

type distributionService struct {
	repo       repository.DistributionRepository
	animalRepo repository.AnimalRepository
	logRepo    repository.DistributionLogRepository
}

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

func actorIDFromContext(c *fiber.Ctx) (int, error) {
	actorID, ok := c.Locals("user_id").(int)
	if !ok || ValidateActorID(actorID) != nil {
		return 0, ErrUnauthorized
	}
	return actorID, nil
}

func generateCouponCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "KBN-" + strings.ToUpper(hex.EncodeToString(b)), nil
}

func handleDistributionError(c *fiber.Ctx, err error, notFoundMsg string) error {
	var valErr *ValidationError
	if errors.As(err, &valErr) {
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse(valErr.Message, fiber.Map{
				"field":  valErr.Field,
				"detail": valErr.Message,
			}),
		)
	}

	switch {
	case errors.Is(err, ErrUnauthorized):
		return c.Status(fiber.StatusUnauthorized).JSON(
			helper.ErrorResponse("Identitas pengguna belum terautentikasi", nil),
		)
	case errors.Is(err, ErrNotFound), errors.Is(err, repository.ErrNotFound):
		return c.Status(fiber.StatusNotFound).JSON(
			helper.ErrorResponse(notFoundMsg, nil),
		)
	case errors.Is(err, ErrQuotaExceeded), errors.Is(err, repository.ErrQuotaExceeded):
		return c.Status(fiber.StatusConflict).JSON(
			helper.ErrorResponse(ErrQuotaExceeded.Error(), nil),
		)
	case errors.Is(err, ErrInvalidCouponStatus), errors.Is(err, repository.ErrInvalidStatusTransition):
		return c.Status(fiber.StatusConflict).JSON(
			helper.ErrorResponse(ErrInvalidCouponStatus.Error(), nil),
		)
	case errors.Is(err, ErrConflict), errors.Is(err, repository.ErrConflict):
		return c.Status(fiber.StatusConflict).JSON(
			helper.ErrorResponse("NIK penerima atau kode kupon sudah terdaftar", nil),
		)
	case errors.Is(err, ErrForeignKeyViolation), errors.Is(err, repository.ErrForeignKeyViolation):
		return c.Status(fiber.StatusConflict).JSON(
			helper.ErrorResponse("Referensi data hewan atau koordinator tidak valid", nil),
		)
	case errors.Is(err, repository.ErrConstraintViolation):
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse("Data distribusi tidak memenuhi aturan integritas database", nil),
		)
	default:
		return c.Status(fiber.StatusInternalServerError).JSON(
			helper.ErrorResponse("Terjadi kesalahan internal pada server", nil),
		)
	}
}

func (s *distributionService) Create(c *fiber.Ctx) error {
	var req model.DistributionCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse("Format request body tidak valid", err.Error()),
		)
	}

	actorID, err := actorIDFromContext(c)
	if err != nil {
		return handleDistributionError(c, err, "")
	}

	// CoordinatorID selalu berasal dari JWT claims agar tidak dapat dimanipulasi via request body.
	req.CoordinatorID = actorID

	if err := ValidateDistributionCreate(&req); err != nil {
		return handleDistributionError(c, err, "")
	}

	ctx := c.Context()
	animal, err := s.animalRepo.FindByID(ctx, req.AnimalID)
	if err != nil {
		return handleDistributionError(c, err, "Data hewan qurban tidak ditemukan")
	}

	if err := ValidateAnimalForDistribution(animal); err != nil {
		if animal != nil && animal.Status == model.AnimalStatusSlaughtered && animal.EstimatedPackages-animal.AllocatedPackages <= 0 {
			return handleDistributionError(c, ErrQuotaExceeded, "")
		}
		return handleDistributionError(c, err, "")
	}

	couponCode, err := generateCouponCode()
	if err != nil {
		return handleDistributionError(c, err, "")
	}

	dist := &model.Distribution{
		CouponCode:    couponCode,
		AnimalID:      req.AnimalID,
		CoordinatorID: actorID,
		RecipientNIK:  strings.TrimSpace(req.RecipientNIK),
		RecipientName: strings.TrimSpace(req.RecipientName),
		RecipientRT:   strings.TrimSpace(req.RecipientRT),
		Status:        model.DistributionStatusAllocated,
	}

	if err := s.repo.AllocateCouponTx(ctx, dist, actorID, "Alokasi kupon distribusi"); err != nil {
		return handleDistributionError(c, err, "Data hewan qurban tidak ditemukan")
	}

	return c.Status(fiber.StatusCreated).JSON(
		helper.SuccessResponse("Alokasi kupon distribusi berhasil dibuat", dist),
	)
}

func (s *distributionService) FindAll(c *fiber.Ctx) error {
	dists, err := s.repo.FindAll(c.Context())
	if err != nil {
		return handleDistributionError(c, err, "")
	}
	if dists == nil {
		dists = make([]model.Distribution, 0)
	}

	return c.Status(fiber.StatusOK).JSON(
		helper.SuccessResponse("Daftar distribusi berhasil diambil", dists),
	)
}

func (s *distributionService) Redeem(c *fiber.Ctx) error {
	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		return handleDistributionError(c, err, "")
	}

	actorID, err := actorIDFromContext(c)
	if err != nil {
		return handleDistributionError(c, err, "")
	}

	ctx := c.Context()
	existing, err := s.repo.FindByCouponCode(ctx, code)
	if err != nil {
		return handleDistributionError(c, err, "Data kupon distribusi tidak ditemukan")
	}

	if err := ValidateDistributionRedeem(existing); err != nil {
		return c.Status(fiber.StatusConflict).JSON(
			helper.ErrorResponse(err.Error(), nil),
		)
	}

	updated, err := s.repo.RedeemCouponTx(ctx, code, actorID, "Penebusan kupon distribusi")
	if err != nil {
		return handleDistributionError(c, err, "Data kupon distribusi tidak ditemukan")
	}

	return c.Status(fiber.StatusOK).JSON(
		helper.SuccessResponse("Kupon distribusi berhasil ditebus", updated),
	)
}

func (s *distributionService) Cancel(c *fiber.Ctx) error {
	code := strings.TrimSpace(c.Params("code"))
	if err := ValidateCouponCode(code); err != nil {
		return handleDistributionError(c, err, "")
	}

	if _, err := actorIDFromContext(c); err != nil {
		return handleDistributionError(c, err, "")
	}

	existing, err := s.repo.FindByCouponCode(c.Context(), code)
	if err != nil {
		return handleDistributionError(c, err, "Data kupon distribusi tidak ditemukan")
	}

	if err := ValidateDistributionCancel(existing); err != nil {
		return c.Status(fiber.StatusConflict).JSON(
			helper.ErrorResponse(err.Error(), nil),
		)
	}

	return c.Status(fiber.StatusNotImplemented).JSON(helper.Response{
		Success: false,
		Message: "Endpoint scaffold: Pembatalan kupon distribusi belum diimplementasikan secara penuh",
		Data: fiber.Map{
			"coupon_code": code,
			"endpoint":    "PATCH /api/v1/distributions/:code/cancel",
			"status":      "scaffold_only",
		},
	})
}
