package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	"kurbantrack-backend/app/model"
	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/helper"

	"github.com/gofiber/fiber/v2"
)

const (
	maxUserNameLength     = 100
	maxUserEmailLength    = 100
	maxUserRegionRTLength = 10
)

// AuthService mendefinisikan interface bisnis dan HTTP-facing untuk autentikasi pengguna.
type AuthService interface {
	RegisterUser(ctx context.Context, req *model.UserCreateRequest) (*model.UserResponse, error)
	LoginUser(ctx context.Context, req *model.UserLoginRequest) (*model.AuthResponse, error)

	Register(c *fiber.Ctx) error
	Login(c *fiber.Ctx) error
}

type authService struct {
	userRepo repository.UserRepository
}

// NewAuthService menginisialisasi AuthService dengan dependency injection UserRepository.
func NewAuthService(userRepo repository.UserRepository) AuthService {
	return &authService{userRepo: userRepo}
}

const maxDomainLabelLength = 63

// isValidDomainLabel memvalidasi satu label hostname DNS (RFC 1035/1123):
// panjang 1..63, hanya berisi huruf ASCII (a-z, A-Z), angka (0-9), atau hyphen (-),
// serta tidak diawali atau diakhiri hyphen.
func isValidDomainLabel(label string) bool {
	if len(label) == 0 || len(label) > maxDomainLabelLength {
		return false
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for _, r := range label {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		isDigit := r >= '0' && r <= '9'
		if !isLetter && !isDigit && r != '-' {
			return false
		}
	}
	return true
}

// isValidEmail memvalidasi sintaks alamat email biasa (tanpa display name, komentar, atau whitespace).
func isValidEmail(email string) bool {
	if email == "" {
		return false
	}
	for _, r := range email {
		if unicode.IsSpace(r) {
			return false
		}
	}

	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Name != "" || addr.Address != email {
		return false
	}

	if strings.Count(email, "@") != 1 {
		return false
	}

	parts := strings.SplitN(email, "@", 2)
	local, domain := parts[0], parts[1]
	if local == "" || domain == "" {
		return false
	}
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}

	labels := strings.Split(domain, ".")
	for _, label := range labels {
		if !isValidDomainLabel(label) {
			return false
		}
	}
	if len(labels[len(labels)-1]) < 2 {
		return false
	}

	return true
}

// ----------------------------------------------------------------------------
// BUSINESS METHODS
// ----------------------------------------------------------------------------

func (s *authService) RegisterUser(ctx context.Context, req *model.UserCreateRequest) (*model.UserResponse, error) {
	if req == nil {
		return nil, &ValidationError{
			Field:   "request",
			Message: "Data request registrasi tidak boleh kosong",
		}
	}

	name := strings.TrimSpace(req.Name)
	email := strings.TrimSpace(strings.ToLower(req.Email))

	if name == "" || email == "" || len(req.Password) < 6 {
		return nil, &ValidationError{
			Field:   "credentials",
			Message: "Nama, email wajib diisi dan password minimal 6 karakter",
		}
	}

	if utf8.RuneCountInString(name) > maxUserNameLength {
		return nil, &ValidationError{
			Field:   "name",
			Message: "Nama maksimal 100 karakter",
		}
	}

	if utf8.RuneCountInString(email) > maxUserEmailLength {
		return nil, &ValidationError{
			Field:   "email",
			Message: "Email maksimal 100 karakter",
		}
	}

	if !isValidEmail(email) {
		return nil, &ValidationError{
			Field:   "email",
			Message: "Format email tidak valid",
		}
	}

	if len(req.Password) > helper.MaxPasswordBytes {
		return nil, &ValidationError{
			Field:   "password",
			Message: "Password maksimal 72 byte",
		}
	}

	var regionRT *string
	if req.RegionRT != nil {
		trimmedRegion := strings.TrimSpace(*req.RegionRT)
		if utf8.RuneCountInString(trimmedRegion) > maxUserRegionRTLength {
			return nil, &ValidationError{
				Field:   "region_rt",
				Message: "Wilayah RT maksimal 10 karakter",
			}
		}
		if trimmedRegion != "" {
			regionRT = &trimmedRegion
		}
	}

	role := strings.TrimSpace(req.Role)
	if role == "" {
		role = model.RolePanitiaDistribusi
	}

	if !model.IsValidRole(role) {
		return nil, &ValidationError{
			Field:   "role",
			Message: "Role pengguna tidak valid",
		}
	}

	hashed, err := helper.HashPassword(req.Password)
	if err != nil {
		if errors.Is(err, helper.ErrPasswordTooLong) {
			return nil, &ValidationError{
				Field:   "password",
				Message: "Password maksimal 72 byte",
			}
		}
		return nil, err
	}

	user := &model.User{
		Name:         name,
		Email:        email,
		PasswordHash: hashed,
		Role:         role,
		RegionRT:     regionRT,
	}

	if err := s.userRepo.Create(ctx, user); err != nil {
		if errors.Is(err, repository.ErrConflict) {
			return nil, ErrConflict
		}
		return nil, err
	}

	return &model.UserResponse{
		ID:        user.ID,
		Name:      user.Name,
		Email:     user.Email,
		Role:      user.Role,
		RegionRT:  user.RegionRT,
		CreatedAt: user.CreatedAt,
	}, nil
}

func (s *authService) LoginUser(ctx context.Context, req *model.UserLoginRequest) (*model.AuthResponse, error) {
	if req == nil {
		return nil, &ValidationError{
			Field:   "request",
			Message: "Data request login tidak boleh kosong",
		}
	}

	email := strings.TrimSpace(strings.ToLower(req.Email))
	if email == "" || req.Password == "" {
		return nil, &ValidationError{
			Field:   "credentials",
			Message: "Email dan password wajib diisi",
		}
	}

	user, err := s.userRepo.FindByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}

	if !helper.CheckPasswordHash(req.Password, user.PasswordHash) {
		return nil, ErrUnauthorized
	}

	token, err := helper.GenerateToken(user.ID, user.Email, user.Role, user.RegionRT)
	if err != nil {
		return nil, err
	}

	return &model.AuthResponse{
		Token: token,
		User: model.UserResponse{
			ID:        user.ID,
			Name:      user.Name,
			Email:     user.Email,
			Role:      user.Role,
			RegionRT:  user.RegionRT,
			CreatedAt: user.CreatedAt,
		},
	}, nil
}

// ----------------------------------------------------------------------------
// FIBER HTTP-FACING METHODS
// ----------------------------------------------------------------------------

func (s *authService) Register(c *fiber.Ctx) error {
	var req model.UserCreateRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse("Format request body tidak valid", err.Error()),
		)
	}

	// Pencegahan Privilege Escalation & Self-Assigned Region:
	// Registrasi publik mandiri selalu diberikan role default paling terbatas (Panitia Distribusi)
	// dan tidak diperbolehkan menetapkan wilayah akses (region_rt) sendiri.
	req.Role = model.RolePanitiaDistribusi
	req.RegionRT = nil

	res, err := s.RegisterUser(c.Context(), &req)
	if err != nil {
		var valErr *ValidationError
		if errors.As(err, &valErr) {
			return c.Status(fiber.StatusBadRequest).JSON(
				helper.ErrorResponse(valErr.Message, fiber.Map{
					"field":  valErr.Field,
					"detail": valErr.Message,
				}),
			)
		}
		if errors.Is(err, ErrConflict) {
			return c.Status(fiber.StatusConflict).JSON(
				helper.ErrorResponse("Email sudah terdaftar", nil),
			)
		}
		return c.Status(fiber.StatusInternalServerError).JSON(
			helper.ErrorResponse("Terjadi kesalahan internal pada server", nil),
		)
	}

	return c.Status(fiber.StatusCreated).JSON(
		helper.SuccessResponse("Registrasi pengguna berhasil", res),
	)
}

func (s *authService) Login(c *fiber.Ctx) error {
	var req model.UserLoginRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(
			helper.ErrorResponse("Format request body tidak valid", err.Error()),
		)
	}

	res, err := s.LoginUser(c.Context(), &req)
	if err != nil {
		var valErr *ValidationError
		if errors.As(err, &valErr) {
			return c.Status(fiber.StatusBadRequest).JSON(
				helper.ErrorResponse(valErr.Message, fiber.Map{
					"field":  valErr.Field,
					"detail": valErr.Message,
				}),
			)
		}
		if errors.Is(err, ErrUnauthorized) {
			return c.Status(fiber.StatusUnauthorized).JSON(
				helper.ErrorResponse("Email atau password salah", nil),
			)
		}
		return c.Status(fiber.StatusInternalServerError).JSON(
			helper.ErrorResponse("Terjadi kesalahan internal pada server", nil),
		)
	}

	return c.Status(fiber.StatusOK).JSON(
		helper.SuccessResponse("Login berhasil", res),
	)
}
