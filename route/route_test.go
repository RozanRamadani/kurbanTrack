package route_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"kurbantrack-backend/app/model"
	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/app/service"
	"kurbantrack-backend/config"
	"kurbantrack-backend/helper"

	"github.com/gofiber/fiber/v2"
)

// ----------------------------------------------------------------------------
// MOCK REPOSITORIES
// ----------------------------------------------------------------------------

type mockUserRepoForHTTP struct {
	users  map[int]*model.User
	nextID int
}

func newMockUserRepoForHTTP() *mockUserRepoForHTTP {
	return &mockUserRepoForHTTP{
		users:  make(map[int]*model.User),
		nextID: 1,
	}
}

func (m *mockUserRepoForHTTP) Create(ctx context.Context, user *model.User) error {
	for _, u := range m.users {
		if u.Email == user.Email {
			return repository.ErrConflict
		}
	}
	user.ID = m.nextID
	m.nextID++
	user.CreatedAt = time.Now()
	m.users[user.ID] = user
	return nil
}

func (m *mockUserRepoForHTTP) FindByID(ctx context.Context, id int) (*model.User, error) {
	u, ok := m.users[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

func (m *mockUserRepoForHTTP) FindByEmail(ctx context.Context, email string) (*model.User, error) {
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockUserRepoForHTTP) FindAll(ctx context.Context) ([]model.User, error) {
	list := make([]model.User, 0, len(m.users))
	for _, u := range m.users {
		list = append(list, *u)
	}
	return list, nil
}

type mockAnimalRepoForHTTP struct {
	animals           map[int]*model.Animal
	activeAllocations map[int]int
	nextID            int
	createErr         error
	findErr           error
	updateErr         error
	deleteErr         error
}

func newMockAnimalRepoForHTTP() *mockAnimalRepoForHTTP {
	return &mockAnimalRepoForHTTP{
		animals:           make(map[int]*model.Animal),
		activeAllocations: make(map[int]int),
		nextID:            1,
	}
}

func (m *mockAnimalRepoForHTTP) Create(ctx context.Context, animal *model.Animal) error {
	if m.createErr != nil {
		return m.createErr
	}
	for _, a := range m.animals {
		if a.Code == animal.Code {
			return repository.ErrConflict
		}
	}
	animal.ID = m.nextID
	m.nextID++
	animal.CreatedAt = time.Now()
	m.animals[animal.ID] = animal
	return nil
}

func (m *mockAnimalRepoForHTTP) FindByID(ctx context.Context, id int) (*model.Animal, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	animal, ok := m.animals[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	copied := *animal
	return &copied, nil
}

func (m *mockAnimalRepoForHTTP) FindAll(ctx context.Context) ([]model.Animal, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	list := make([]model.Animal, 0, len(m.animals))
	for _, a := range m.animals {
		list = append(list, *a)
	}
	return list, nil
}

func (m *mockAnimalRepoForHTTP) Update(ctx context.Context, animal *model.Animal) error {
	if m.updateErr != nil {
		return m.updateErr
	}
	if _, ok := m.animals[animal.ID]; !ok {
		return repository.ErrNotFound
	}
	for id, a := range m.animals {
		if a.Code == animal.Code && id != animal.ID {
			return repository.ErrConflict
		}
	}
	m.animals[animal.ID] = animal
	return nil
}

func (m *mockAnimalRepoForHTTP) Delete(ctx context.Context, id int) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	if _, ok := m.animals[id]; !ok {
		return repository.ErrNotFound
	}
	delete(m.animals, id)
	return nil
}

func (m *mockAnimalRepoForHTTP) CountAllocationsByAnimalID(ctx context.Context, animalID int) (int, error) {
	return m.activeAllocations[animalID], nil
}

type mockDistributionRepoForHTTP struct {
	distributions map[int]*model.Distribution
	nextID        int
}

func newMockDistributionRepoForHTTP() *mockDistributionRepoForHTTP {
	return &mockDistributionRepoForHTTP{
		distributions: make(map[int]*model.Distribution),
		nextID:        1,
	}
}

func (m *mockDistributionRepoForHTTP) Create(ctx context.Context, dist *model.Distribution) error {
	dist.ID = m.nextID
	m.nextID++
	m.distributions[dist.ID] = dist
	return nil
}

func (m *mockDistributionRepoForHTTP) FindByID(ctx context.Context, id int) (*model.Distribution, error) {
	d, ok := m.distributions[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return d, nil
}

func (m *mockDistributionRepoForHTTP) FindByCouponCode(ctx context.Context, code string) (*model.Distribution, error) {
	for _, d := range m.distributions {
		if d.CouponCode == code {
			return d, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockDistributionRepoForHTTP) FindAll(ctx context.Context) ([]model.Distribution, error) {
	list := make([]model.Distribution, 0, len(m.distributions))
	for _, d := range m.distributions {
		list = append(list, *d)
	}
	return list, nil
}

func (m *mockDistributionRepoForHTTP) FindAllByRegionRT(ctx context.Context, regionRT string) ([]model.Distribution, error) {
	list := make([]model.Distribution, 0)
	for _, d := range m.distributions {
		if strings.TrimSpace(d.RecipientRT) == strings.TrimSpace(regionRT) {
			list = append(list, *d)
		}
	}
	return list, nil
}

func (m *mockDistributionRepoForHTTP) UpdateStatus(ctx context.Context, id int, status string, redeemedAt *time.Time) error {
	d, ok := m.distributions[id]
	if !ok {
		return repository.ErrNotFound
	}
	d.Status = status
	d.RedeemedAt = redeemedAt
	return nil
}

func (m *mockDistributionRepoForHTTP) FindByRecipientNIK(ctx context.Context, nik string) (*model.Distribution, error) {
	for _, d := range m.distributions {
		if d.RecipientNIK == nik {
			return d, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockDistributionRepoForHTTP) AllocateCouponTx(ctx context.Context, dist *model.Distribution, actorID int, note string) error {
	dist.ID = m.nextID
	m.nextID++
	if dist.Status == "" {
		dist.Status = model.DistributionStatusAllocated
	}
	dist.CreatedAt = time.Now()
	m.distributions[dist.ID] = dist
	return nil
}

func (m *mockDistributionRepoForHTTP) RedeemCouponTx(ctx context.Context, couponCode string, actorID int, regionRT string, note string) (*model.Distribution, error) {
	if strings.TrimSpace(regionRT) == "" {
		return nil, repository.ErrForbiddenRegion
	}
	for _, d := range m.distributions {
		if d.CouponCode == couponCode {
			if strings.TrimSpace(d.RecipientRT) != strings.TrimSpace(regionRT) {
				return nil, repository.ErrForbiddenRegion
			}
			if d.Status != model.DistributionStatusAllocated {
				return nil, repository.ErrInvalidStatusTransition
			}
			now := time.Now().UTC()
			d.Status = model.DistributionStatusRedeemed
			d.RedeemedAt = &now
			return d, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockDistributionRepoForHTTP) CancelCouponTx(ctx context.Context, couponCode string, actorID int, regionRT string, note string) (*model.Distribution, error) {
	if strings.TrimSpace(regionRT) == "" {
		return nil, repository.ErrForbiddenRegion
	}
	for _, d := range m.distributions {
		if d.CouponCode == couponCode {
			if strings.TrimSpace(d.RecipientRT) != strings.TrimSpace(regionRT) {
				return nil, repository.ErrForbiddenRegion
			}
			if d.Status != model.DistributionStatusAllocated {
				return nil, repository.ErrInvalidStatusTransition
			}
			d.Status = model.DistributionStatusCancelled
			return d, nil
		}
	}
	return nil, repository.ErrNotFound
}

// Verifikasi kepatuhan interface saat compile-time
var _ repository.DistributionRepository = (*mockDistributionRepoForHTTP)(nil)

type mockDistributionLogRepoForHTTP struct {
	logs   []model.DistributionLog
	nextID int
}

func newMockDistributionLogRepoForHTTP() *mockDistributionLogRepoForHTTP {
	return &mockDistributionLogRepoForHTTP{
		logs:   make([]model.DistributionLog, 0),
		nextID: 1,
	}
}

func (m *mockDistributionLogRepoForHTTP) Create(ctx context.Context, log *model.DistributionLog) error {
	log.ID = m.nextID
	m.nextID++
	log.CreatedAt = time.Now()
	m.logs = append(m.logs, *log)
	return nil
}

func (m *mockDistributionLogRepoForHTTP) FindByDistributionID(ctx context.Context, distributionID int) ([]model.DistributionLog, error) {
	result := make([]model.DistributionLog, 0)
	for _, entry := range m.logs {
		if entry.DistributionID == distributionID {
			result = append(result, entry)
		}
	}
	return result, nil
}

// Verifikasi kepatuhan interface saat compile-time
var _ repository.DistributionLogRepository = (*mockDistributionLogRepoForHTTP)(nil)

// ----------------------------------------------------------------------------
// SETUP HELPER & TOKEN GENERATOR
// ----------------------------------------------------------------------------

func setupTestApp() (*fiber.App, *mockAnimalRepoForHTTP) {
	_ = os.Setenv("JWT_SECRET", "test-secret-key-for-route-tests")
	app, animalRepo, _ := setupTestAppWithDist()
	return app, animalRepo
}

func setupTestAppWithDist() (*fiber.App, *mockAnimalRepoForHTTP, *mockDistributionRepoForHTTP) {
	app, animalRepo, distRepo, _ := setupTestAppWithAudit()
	return app, animalRepo, distRepo
}

func setupTestAppWithAudit() (*fiber.App, *mockAnimalRepoForHTTP, *mockDistributionRepoForHTTP, *mockDistributionLogRepoForHTTP) {
	_ = os.Setenv("JWT_SECRET", "test-secret-key-for-route-tests")
	userRepo := newMockUserRepoForHTTP()
	repo := newMockAnimalRepoForHTTP()
	distRepo := newMockDistributionRepoForHTTP()
	logRepo := newMockDistributionLogRepoForHTTP()

	authService := service.NewAuthService(userRepo)
	animalService := service.NewAnimalService(repo)
	distributionService := service.NewDistributionService(distRepo, repo, logRepo)
	healthService := service.NewHealthService(nil)

	app := config.NewApp(healthService, authService, animalService, distributionService)
	return app, repo, distRepo, logRepo
}

func generateTestToken(t *testing.T, role string) string {
	t.Helper()
	return generateTestTokenWithRegion(t, role, nil)
}

func generateTestTokenWithRegion(t *testing.T, role string, regionRT *string) string {
	t.Helper()
	_ = os.Setenv("JWT_SECRET", "test-secret-key-for-route-tests")
	token, err := helper.GenerateToken(1, "tester@kurbantrack.local", role, regionRT)
	if err != nil {
		t.Fatalf("Gagal generate test token untuk role %s: %v", role, err)
	}
	return token
}

// ----------------------------------------------------------------------------
// TEST CASES: HEALTH & AUTH ENDPOINTS
// ----------------------------------------------------------------------------

func TestHTTP_HealthEndpoint(t *testing.T) {
	app, _ := setupTestApp()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request /health: %v", err)
	}

	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("Ekspektasi status 503 saat DB uninitialized, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_Auth_RegisterAndLogin_Success(t *testing.T) {
	app, _ := setupTestApp()

	// 1. Register
	regPayload := model.UserCreateRequest{
		Name:     "Panitia Masjid",
		Email:    "panitia@masjid.local",
		Password: "password123",
	}
	regBody, _ := json.Marshal(regPayload)

	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")

	regResp, err := app.Test(regReq, -1)
	if err != nil {
		t.Fatalf("Gagal request register: %v", err)
	}
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("Ekspektasi status 201 Created saat register, didapat %d", regResp.StatusCode)
	}

	var regResponse struct {
		Success bool               `json:"success"`
		Data    model.UserResponse `json:"data"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regResponse)
	if regResponse.Data.Role != model.RolePanitiaDistribusi {
		t.Errorf("Ekspektasi role default panitia_distribusi, didapat: %s", regResponse.Data.Role)
	}

	// 2. Login
	loginPayload := model.UserLoginRequest{
		Email:    "panitia@masjid.local",
		Password: "password123",
	}
	loginBody, _ := json.Marshal(loginPayload)

	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")

	loginResp, err := app.Test(loginReq, -1)
	if err != nil {
		t.Fatalf("Gagal request login: %v", err)
	}
	if loginResp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status 200 OK saat login, didapat %d", loginResp.StatusCode)
	}
}

func TestHTTP_Auth_Register_PreventsPrivilegeEscalation(t *testing.T) {
	app, _ := setupTestApp()

	// Pengguna publik mencoba mendaftar sebagai Admin
	regPayload := model.UserCreateRequest{
		Name:     "Attacker",
		Email:    "attacker@hacker.local",
		Password: "password123",
		Role:     model.RoleAdmin, // Usaha privilege escalation
	}
	regBody, _ := json.Marshal(regPayload)

	regReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(regBody))
	regReq.Header.Set("Content-Type", "application/json")

	regResp, err := app.Test(regReq, -1)
	if err != nil {
		t.Fatalf("Gagal request register: %v", err)
	}
	if regResp.StatusCode != http.StatusCreated {
		t.Fatalf("Ekspektasi status 201 Created, didapat %d", regResp.StatusCode)
	}

	var regResult struct {
		Success bool               `json:"success"`
		Data    model.UserResponse `json:"data"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&regResult)

	// Pastikan role yang diberikan BUKAN Admin, melainkan default terendah (Panitia Distribusi)
	if regResult.Data.Role == model.RoleAdmin {
		t.Fatal("Privilege escalation bocor: Pengguna publik berhasil membuat akun Admin!")
	}
	if regResult.Data.Role != model.RolePanitiaDistribusi {
		t.Errorf("Role harus panitia_distribusi, didapat: %s", regResult.Data.Role)
	}

	// Login dan buktikan token tidak bisa mengakses aksi Admin (POST /animals)
	loginPayload := model.UserLoginRequest{
		Email:    "attacker@hacker.local",
		Password: "password123",
	}
	loginBody, _ := json.Marshal(loginPayload)
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginBody))
	loginReq.Header.Set("Content-Type", "application/json")

	loginResp, _ := app.Test(loginReq, -1)
	var authResult struct {
		Data model.AuthResponse `json:"data"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&authResult)

	// Coba aksi mutasi hewan khusus Admin menggunakan token tersebut
	animalPayload := model.AnimalCreateRequest{
		Code:              "SP-HACK-01",
		Species:           model.SpeciesSapi,
		SohibulName:       "Hacker",
		WeightKg:          300,
		EstimatedPackages: 100,
	}
	animalBody, _ := json.Marshal(animalPayload)
	animalReq := httptest.NewRequest(http.MethodPost, "/api/v1/animals", bytes.NewReader(animalBody))
	animalReq.Header.Set("Content-Type", "application/json")
	animalReq.Header.Set("Authorization", "Bearer "+authResult.Data.Token)

	animalResp, _ := app.Test(animalReq, -1)
	if animalResp.StatusCode != http.StatusForbidden {
		t.Errorf("Ekspektasi 403 Forbidden saat token non-admin mengakses mutasi hewan, didapat %d", animalResp.StatusCode)
	}
}

// ----------------------------------------------------------------------------
// TEST CASES: ANIMALS (DENGAN AUTH & RBAC)
// ----------------------------------------------------------------------------

func TestHTTP_CreateAnimal_Success(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	payload := model.AnimalCreateRequest{
		Code:              "SP-HTTP-01",
		Species:           model.SpeciesSapi,
		SohibulName:       "Haji Salim",
		WeightKg:          350.50,
		EstimatedPackages: 100,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/animals", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal melakukan request: %v", err)
	}

	if resp.StatusCode != http.StatusCreated {
		t.Errorf("Ekspektasi status 201 Created, didapat %d", resp.StatusCode)
	}

	var res helper.Response
	respBytes, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(respBytes, &res)

	if !res.Success {
		t.Errorf("Ekspektasi response success true, didapat false")
	}
}

func TestHTTP_CreateAnimal_InvalidJSON(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/animals", bytes.NewReader([]byte("{invalid-json")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Ekspektasi status 400 Bad Request, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_CreateAnimal_ValidationError(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	payload := model.AnimalCreateRequest{
		Code:              "",
		Species:           "kucing",
		SohibulName:       "",
		WeightKg:          -5,
		EstimatedPackages: 0,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/animals", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Ekspektasi status 400 untuk input tidak valid, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_CreateAnimal_Conflict(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	repo.animals[1] = &model.Animal{
		ID:                1,
		Code:              "SP-EXIST",
		Species:           model.SpeciesSapi,
		SohibulName:       "Ahmad",
		WeightKg:          300.0,
		EstimatedPackages: 80,
		Status:            model.AnimalStatusRegistered,
	}
	repo.nextID = 2

	payload := model.AnimalCreateRequest{
		Code:              "SP-EXIST",
		Species:           model.SpeciesSapi,
		SohibulName:       "Budi",
		WeightKg:          320.0,
		EstimatedPackages: 90,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/animals", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusConflict {
		t.Errorf("Ekspektasi status 409 Conflict, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_CreateAnimal_InternalError(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)
	repo.createErr = errors.New("db disk failure")

	payload := model.AnimalCreateRequest{
		Code:              "SP-ERR",
		Species:           model.SpeciesSapi,
		SohibulName:       "Test",
		WeightKg:          300.0,
		EstimatedPackages: 80,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/animals", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, _ := app.Test(req, -1)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("Ekspektasi status 500 Internal Server Error, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_GetAllAnimals(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RolePanitiaDistribusi)

	repo.animals[1] = &model.Animal{ID: 1, Code: "SP-01", Species: model.SpeciesSapi, SohibulName: "Ahmad", WeightKg: 300, EstimatedPackages: 80, Status: model.AnimalStatusRegistered}
	repo.animals[2] = &model.Animal{ID: 2, Code: "KB-02", Species: model.SpeciesKambing, SohibulName: "Umar", WeightKg: 40, EstimatedPackages: 15, Status: model.AnimalStatusRegistered}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/animals", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status 200 OK, didapat %d", resp.StatusCode)
	}

	var res helper.Response
	respBytes, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(respBytes, &res)

	if !res.Success {
		t.Errorf("Ekspektasi success true, didapat false")
	}
}

func TestHTTP_GetAnimalByID_Success(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleKoordinatorWilayah)

	repo.animals[1] = &model.Animal{ID: 1, Code: "SP-01", Species: model.SpeciesSapi, SohibulName: "Ahmad", WeightKg: 300, EstimatedPackages: 80, Status: model.AnimalStatusRegistered}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/animals/1", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status 200 OK, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_GetAnimalByID_NotFound(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/animals/999", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Ekspektasi status 404 Not Found, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_GetAnimalByID_InvalidID(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/animals/abc", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, _ := app.Test(req, -1)

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Ekspektasi status 400 Bad Request untuk ID non-integer, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_UpdateAnimal_Success(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	repo.animals[1] = &model.Animal{ID: 1, Code: "SP-01", Species: model.SpeciesSapi, SohibulName: "Ahmad", WeightKg: 300, EstimatedPackages: 80, Status: model.AnimalStatusRegistered}

	payload := model.AnimalUpdateRequest{
		Code:              "SP-01-REV",
		Species:           model.SpeciesSapi,
		SohibulName:       "Ahmad Dahlan",
		WeightKg:          310.50,
		EstimatedPackages: 85,
		Status:            model.AnimalStatusSlaughtered,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPut, "/api/v1/animals/1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status 200 OK, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_UpdateAnimal_NotFound(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	payload := model.AnimalUpdateRequest{
		Code:              "SP-01",
		Species:           model.SpeciesSapi,
		SohibulName:       "Ahmad",
		WeightKg:          300,
		EstimatedPackages: 80,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPut, "/api/v1/animals/999", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, _ := app.Test(req, -1)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Ekspektasi status 404 Not Found, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_DeleteAnimal_Success(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	repo.animals[1] = &model.Animal{ID: 1, Code: "SP-01", Species: model.SpeciesSapi, SohibulName: "Ahmad", WeightKg: 300, EstimatedPackages: 80, Status: model.AnimalStatusRegistered}

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/animals/1", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status 200 OK, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_DeleteAnimal_WithActiveAllocations(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	repo.animals[1] = &model.Animal{ID: 1, Code: "SP-01", Species: model.SpeciesSapi, SohibulName: "Ahmad", WeightKg: 300, EstimatedPackages: 80, Status: model.AnimalStatusRegistered}
	repo.activeAllocations[1] = 5

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/animals/1", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusConflict {
		t.Errorf("Ekspektasi status 409 Conflict saat ada alokasi aktif, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_DeleteAnimal_ForeignKeyViolation(t *testing.T) {
	app, repo := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	repo.animals[1] = &model.Animal{ID: 1, Code: "SP-01", Species: model.SpeciesSapi, SohibulName: "Ahmad", WeightKg: 300, EstimatedPackages: 80, Status: model.AnimalStatusRegistered}
	repo.deleteErr = repository.ErrForeignKeyViolation

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/animals/1", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusConflict {
		t.Errorf("Ekspektasi status 409 Conflict saat ada pelanggaran FK, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_DeleteAnimal_NotFound(t *testing.T) {
	app, _ := setupTestApp()
	token := generateTestToken(t, model.RoleAdmin)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/animals/999", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Ekspektasi status 404 Not Found saat ID tidak ditemukan, didapat %d", resp.StatusCode)
	}
}

// ----------------------------------------------------------------------------
// TEST CASES: DISTRIBUTIONS (DENGAN AUTH & RBAC)
// ----------------------------------------------------------------------------

func TestHTTP_Distribution_Create_ValidatesRequest(t *testing.T) {
	app, _ := setupTestApp()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RoleKoordinatorWilayah, &region)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/distributions", bytes.NewReader([]byte("{}")))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("Ekspektasi status 400 Bad Request untuk payload kosong POST distributions, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_Distribution_FindAll_RequiresRegionScopedAccess(t *testing.T) {
	app, _ := setupTestApp()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RolePanitiaDistribusi, &region)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/distributions", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi status 200 OK untuk scaffold GET distributions, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_Distribution_Redeem_NotFound(t *testing.T) {
	app, _ := setupTestApp()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RolePanitiaDistribusi, &region)

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/distributions/CPN-123/redeem", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Ekspektasi status 404 Not Found untuk kupon tidak ditemukan pada PATCH redeem, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_Distribution_Cancel_NotFound(t *testing.T) {
	app, _ := setupTestApp()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RoleKoordinatorWilayah, &region)

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/distributions/CPN-123/cancel", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request: %v", err)
	}

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("Ekspektasi status 404 Not Found untuk kupon tidak ditemukan pada PATCH cancel, didapat %d", resp.StatusCode)
	}
}


// ----------------------------------------------------------------------------
// TEST CASES: DISTRIBUTION AUDIT LOG HTTP ENDPOINT
// ----------------------------------------------------------------------------

func TestHTTP_Distribution_GetLogs_Success(t *testing.T) {
	app, _, distRepo, logRepo := setupTestAppWithAudit()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RolePanitiaDistribusi, &region)

	distRepo.distributions[1] = &model.Distribution{
		ID:            1,
		CouponCode:    "KBN-0123456789ABCDEF",
		AnimalID:      1,
		CoordinatorID: 1,
		RecipientNIK:  "3578123456789012",
		RecipientName: "Penerima Uji",
		RecipientRT:   region,
		Status:        model.DistributionStatusAllocated,
		CreatedAt:     time.Now(),
	}
	logRepo.logs = append(logRepo.logs, model.DistributionLog{
		ID:             1,
		DistributionID: 1,
		ActorID:        1,
		ToStatus:       model.DistributionStatusAllocated,
		CreatedAt:      time.Now(),
	})
	logRepo.nextID = 2

	req := httptest.NewRequest(http.MethodGet, "/api/v1/distributions/KBN-0123456789ABCDEF/logs", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request audit log: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("Ekspektasi status 200 OK, didapat %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Success bool `json:"success"`
		Data    struct {
			CouponCode     string                 `json:"coupon_code"`
			DistributionID int                    `json:"distribution_id"`
			Logs           []model.DistributionLog `json:"logs"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("Gagal decode response audit log: %v", err)
	}
	if !result.Success {
		t.Fatal("Ekspektasi success=true")
	}
	if result.Data.CouponCode != "KBN-0123456789ABCDEF" || result.Data.DistributionID != 1 {
		t.Fatalf("Identitas distribusi tidak sesuai: %+v", result.Data)
	}
	if len(result.Data.Logs) != 1 || result.Data.Logs[0].ToStatus != model.DistributionStatusAllocated {
		t.Fatalf("Riwayat audit log tidak sesuai: %+v", result.Data.Logs)
	}
}

func TestHTTP_Distribution_GetLogs_ForbiddenOutsideRegion(t *testing.T) {
	app, _, distRepo, _ := setupTestAppWithAudit()
	userRegion := "RT02"
	token := generateTestTokenWithRegion(t, model.RoleKoordinatorWilayah, &userRegion)

	distRepo.distributions[1] = &model.Distribution{
		ID:            1,
		CouponCode:    "KBN-0123456789ABCDEF",
		AnimalID:      1,
		CoordinatorID: 1,
		RecipientNIK:  "3578123456789012",
		RecipientName: "Penerima Uji",
		RecipientRT:   "RT01",
		Status:        model.DistributionStatusAllocated,
		CreatedAt:     time.Now(),
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/distributions/KBN-0123456789ABCDEF/logs", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request audit log lintas wilayah: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("Ekspektasi status 403 Forbidden untuk wilayah berbeda, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_Distribution_GetLogs_RequiresAuthentication(t *testing.T) {
	app, _, _, _ := setupTestAppWithAudit()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/distributions/KBN-0123456789ABCDEF/logs", nil)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request tanpa autentikasi: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("Ekspektasi status 401 Unauthorized, didapat %d", resp.StatusCode)
	}
}

func TestHTTP_Distribution_FindAll_IsolatesRegionAndMasksNIK(t *testing.T) {
	app, _, distRepo := setupTestAppWithDist()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RolePanitiaDistribusi, &region)

	distRepo.distributions[1] = &model.Distribution{
		ID: 1, CouponCode: "KBN-0000000000000001", RecipientNIK: "3578123456789012",
		RecipientName: "Penerima RT01", RecipientRT: "RT01", Status: model.DistributionStatusAllocated,
	}
	distRepo.distributions[2] = &model.Distribution{
		ID: 2, CouponCode: "KBN-0000000000000002", RecipientNIK: "3578123456789013",
		RecipientName: "Penerima RT02", RecipientRT: "RT02", Status: model.DistributionStatusAllocated,
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/distributions", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request daftar distribusi: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Ekspektasi 200 OK, didapat %d", resp.StatusCode)
	}

	var envelope helper.Response
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("Gagal decode daftar distribusi: %v", err)
	}
	data, err := json.Marshal(envelope.Data)
	if err != nil {
		t.Fatalf("Gagal encode data response: %v", err)
	}
	var distributions []model.DistributionResponse
	if err := json.Unmarshal(data, &distributions); err != nil {
		t.Fatalf("Gagal decode data distribusi: %v", err)
	}
	if !envelope.Success || len(distributions) != 1 {
		t.Fatalf("Data harus hanya berisi satu distribusi wilayah RT01: %+v", distributions)
	}
	if distributions[0].RecipientRT != "RT01" {
		t.Errorf("Data wilayah lain bocor: %+v", distributions[0])
	}
	if distributions[0].RecipientNIK != "357812******9012" {
		t.Errorf("NIK harus disamarkan, didapat %q", distributions[0].RecipientNIK)
	}
}

func TestHTTP_Distribution_Create_SuccessUsesAuthenticatedCoordinator(t *testing.T) {
	app, animalRepo, distRepo := setupTestAppWithDist()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RoleKoordinatorWilayah, &region)

	animalRepo.animals[1] = &model.Animal{
		ID: 1, Code: "SP-READY", Species: model.SpeciesSapi, SohibulName: "Shohibul Uji",
		WeightKg: 350, EstimatedPackages: 10, AllocatedPackages: 0, Status: model.AnimalStatusSlaughtered,
	}
	payload := model.DistributionCreateRequest{
		AnimalID: 1, CoordinatorID: 999, RecipientNIK: "3578123456789012",
		RecipientName: "Penerima Uji", RecipientRT: region,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("Gagal encode payload alokasi: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/distributions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request alokasi distribusi: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		responseBody, _ := io.ReadAll(resp.Body)
		t.Fatalf("Ekspektasi 201 Created, didapat %d: %s", resp.StatusCode, responseBody)
	}

	var envelope helper.Response
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("Gagal decode response alokasi: %v", err)
	}
	data, err := json.Marshal(envelope.Data)
	if err != nil {
		t.Fatalf("Gagal encode data alokasi: %v", err)
	}
	var distribution model.DistributionResponse
	if err := json.Unmarshal(data, &distribution); err != nil {
		t.Fatalf("Gagal decode data alokasi: %v", err)
	}
	if !envelope.Success {
		t.Fatal("Ekspektasi success=true")
	}
	if distribution.CoordinatorID != 1 {
		t.Errorf("CoordinatorID harus berasal dari JWT (1), didapat %d", distribution.CoordinatorID)
	}
	if distribution.Status != model.DistributionStatusAllocated {
		t.Errorf("Status kupon harus allocated, didapat %q", distribution.Status)
	}
	if distribution.RecipientNIK != "357812******9012" {
		t.Errorf("NIK response harus disamarkan, didapat %q", distribution.RecipientNIK)
	}
	if len(distRepo.distributions) != 1 {
		t.Errorf("Ekspektasi satu alokasi tersimpan di mock repository, didapat %d", len(distRepo.distributions))
	}
}

func TestHTTP_Distribution_Redeem_Success(t *testing.T) {
	app, _, distRepo := setupTestAppWithDist()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RolePanitiaDistribusi, &region)
	distRepo.distributions[1] = &model.Distribution{
		ID: 1, CouponCode: "KBN-0000000000000001", RecipientNIK: "3578123456789012",
		RecipientName: "Penerima Uji", RecipientRT: region, Status: model.DistributionStatusAllocated,
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/distributions/KBN-0000000000000001/redeem", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request redeem: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi 200 OK saat redeem, didapat %d", resp.StatusCode)
	}
	if distRepo.distributions[1].Status != model.DistributionStatusRedeemed {
		t.Errorf("Status kupon harus redeemed, didapat %q", distRepo.distributions[1].Status)
	}
}

func TestHTTP_Distribution_Cancel_Success(t *testing.T) {
	app, _, distRepo := setupTestAppWithDist()
	region := "RT01"
	token := generateTestTokenWithRegion(t, model.RoleKoordinatorWilayah, &region)
	distRepo.distributions[1] = &model.Distribution{
		ID: 1, CouponCode: "KBN-0000000000000001", RecipientNIK: "3578123456789012",
		RecipientName: "Penerima Uji", RecipientRT: region, Status: model.DistributionStatusAllocated,
	}

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/distributions/KBN-0000000000000001/cancel", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("Gagal request cancel: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("Ekspektasi 200 OK saat cancel, didapat %d", resp.StatusCode)
	}
	if distRepo.distributions[1].Status != model.DistributionStatusCancelled {
		t.Errorf("Status kupon harus cancelled, didapat %q", distRepo.distributions[1].Status)
	}
}
