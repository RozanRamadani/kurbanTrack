package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"kurbantrack-backend/app/model"
	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/app/service"
	"kurbantrack-backend/helper"

	"github.com/gofiber/fiber/v2"
)

type mockDistributionRepo struct {
	distributions map[int]*model.Distribution
	animalRepo    *mockAnimalRepo
	nextID        int
	findErr       error
	allocateErr   error
	redeemErr     error
	cancelErr     error
	lastActorID   int
	allocateCalls int
	redeemCalls   int
	cancelCalls   int
}

func newMockDistributionRepo(animalRepo *mockAnimalRepo) *mockDistributionRepo {
	return &mockDistributionRepo{
		distributions: make(map[int]*model.Distribution),
		animalRepo:    animalRepo,
		nextID:        1,
	}
}

func (m *mockDistributionRepo) Create(ctx context.Context, dist *model.Distribution) error {
	dist.ID = m.nextID
	m.nextID++
	dist.CreatedAt = time.Now().UTC()
	copied := *dist
	m.distributions[dist.ID] = &copied
	return nil
}

func (m *mockDistributionRepo) FindByID(ctx context.Context, id int) (*model.Distribution, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	d, ok := m.distributions[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	copied := *d
	return &copied, nil
}

func (m *mockDistributionRepo) FindByCouponCode(ctx context.Context, couponCode string) (*model.Distribution, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	for _, d := range m.distributions {
		if d.CouponCode == couponCode {
			copied := *d
			return &copied, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockDistributionRepo) FindAll(ctx context.Context) ([]model.Distribution, error) {
	if m.findErr != nil {
		return nil, m.findErr
	}
	list := make([]model.Distribution, 0, len(m.distributions))
	for _, d := range m.distributions {
		list = append(list, *d)
	}
	return list, nil
}

func (m *mockDistributionRepo) UpdateStatus(ctx context.Context, id int, status string, redeemedAt *time.Time) error {
	d, ok := m.distributions[id]
	if !ok {
		return repository.ErrNotFound
	}
	d.Status = status
	d.RedeemedAt = redeemedAt
	return nil
}

func (m *mockDistributionRepo) AllocateCouponTx(ctx context.Context, dist *model.Distribution, actorID int, note string) error {
	m.allocateCalls++
	m.lastActorID = actorID
	if m.allocateErr != nil {
		return m.allocateErr
	}

	for _, existing := range m.distributions {
		if existing.CouponCode == dist.CouponCode || existing.RecipientNIK == dist.RecipientNIK {
			return repository.ErrConflict
		}
	}

	animal, ok := m.animalRepo.animals[dist.AnimalID]
	if !ok {
		return repository.ErrNotFound
	}
	if animal.AllocatedPackages >= animal.EstimatedPackages {
		return repository.ErrQuotaExceeded
	}

	animal.AllocatedPackages++
	dist.ID = m.nextID
	m.nextID++
	if dist.Status == "" {
		dist.Status = model.DistributionStatusAllocated
	}
	dist.CreatedAt = time.Now().UTC()
	copied := *dist
	m.distributions[dist.ID] = &copied
	return nil
}

func (m *mockDistributionRepo) RedeemCouponTx(ctx context.Context, couponCode string, actorID int, note string) (*model.Distribution, error) {
	m.redeemCalls++
	m.lastActorID = actorID
	if m.redeemErr != nil {
		return nil, m.redeemErr
	}

	for _, d := range m.distributions {
		if d.CouponCode == couponCode {
			if d.Status != model.DistributionStatusAllocated {
				return nil, repository.ErrInvalidStatusTransition
			}
			now := time.Now().UTC()
			d.Status = model.DistributionStatusRedeemed
			d.RedeemedAt = &now
			copied := *d
			return &copied, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockDistributionRepo) CancelCouponTx(ctx context.Context, couponCode string, actorID int, note string) (*model.Distribution, error) {
	m.cancelCalls++
	m.lastActorID = actorID
	if m.cancelErr != nil {
		return nil, m.cancelErr
	}

	for _, d := range m.distributions {
		if d.CouponCode == couponCode {
			if d.Status != model.DistributionStatusAllocated {
				return nil, repository.ErrInvalidStatusTransition
			}
			d.Status = model.DistributionStatusCancelled
			if animal, ok := m.animalRepo.animals[d.AnimalID]; ok && animal.AllocatedPackages > 0 {
				animal.AllocatedPackages--
			}
			copied := *d
			return &copied, nil
		}
	}
	return nil, repository.ErrNotFound
}

type mockDistributionLogRepo struct {
	createCalls int
}

func (m *mockDistributionLogRepo) Create(ctx context.Context, log *model.DistributionLog) error {
	m.createCalls++
	return nil
}

func (m *mockDistributionLogRepo) FindByDistributionID(ctx context.Context, distributionID int) ([]model.DistributionLog, error) {
	return make([]model.DistributionLog, 0), nil
}

var (
	_ repository.DistributionRepository    = (*mockDistributionRepo)(nil)
	_ repository.DistributionLogRepository = (*mockDistributionLogRepo)(nil)
)

func setupDistributionApp(actorID int) (*fiber.App, *mockDistributionRepo, *mockAnimalRepo, *mockDistributionLogRepo) {
	animalRepo := newMockAnimalRepo()
	distRepo := newMockDistributionRepo(animalRepo)
	logRepo := &mockDistributionLogRepo{}
	svc := service.NewDistributionService(distRepo, animalRepo, logRepo)

	app := fiber.New()
	if actorID != 0 {
		app.Use(func(c *fiber.Ctx) error {
			c.Locals("user_id", actorID)
			return c.Next()
		})
	}

	app.Post("/api/v1/distributions", svc.Create)
	app.Get("/api/v1/distributions", svc.FindAll)
	app.Patch("/api/v1/distributions/:code/redeem", svc.Redeem)
	app.Patch("/api/v1/distributions/redeem-empty", svc.Redeem)
	app.Patch("/api/v1/distributions/:code/cancel", svc.Cancel)
	app.Patch("/api/v1/distributions/cancel-empty", svc.Cancel)

	return app, distRepo, animalRepo, logRepo
}

func seedTestAnimal(animalRepo *mockAnimalRepo, status string, estimated, allocated int) *model.Animal {
	animal := &model.Animal{
		ID:                animalRepo.nextID,
		Code:              "SP-001",
		Species:           model.SpeciesSapi,
		SohibulName:       "Haji Ahmad",
		WeightKg:          350.0,
		EstimatedPackages: estimated,
		AllocatedPackages: allocated,
		Status:            status,
		CreatedAt:         time.Now().UTC(),
	}
	animalRepo.nextID++
	animalRepo.animals[animal.ID] = animal
	return animal
}

func seedTestDistribution(distRepo *mockDistributionRepo, animalID int, code, status string) *model.Distribution {
	dist := &model.Distribution{
		ID:            distRepo.nextID,
		CouponCode:    code,
		AnimalID:      animalID,
		CoordinatorID: 2,
		RecipientNIK:  "3201012345678901",
		RecipientName: "Budi Santoso",
		RecipientRT:   "RT01",
		Status:        status,
		CreatedAt:     time.Now().UTC(),
	}
	distRepo.nextID++
	distRepo.distributions[dist.ID] = dist
	return dist
}

func doJSONRequest(t *testing.T, app *fiber.App, method, target string, body []byte) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request %s %s gagal: %v", method, target, err)
	}
	return resp
}

// ----------------------------------------------------------------------------
// CREATE TESTS
// ----------------------------------------------------------------------------

func TestDistributionService_Create_Success(t *testing.T) {
	app, distRepo, animalRepo, logRepo := setupDistributionApp(7)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 0)

	payload := model.DistributionCreateRequest{
		AnimalID:      animal.ID,
		CoordinatorID: 999, // harus diabaikan dan diganti user_id JWT (7)
		RecipientNIK:  "3201012345678901",
		RecipientName: "Budi Santoso",
		RecipientRT:   "RT01",
	}
	body, _ := json.Marshal(payload)

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("ekspektasi status 201, didapat %d", resp.StatusCode)
	}

	var res struct {
		Success bool               `json:"success"`
		Message string             `json:"message"`
		Data    model.Distribution `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}

	if !res.Success {
		t.Error("ekspektasi success true")
	}
	if res.Data.CoordinatorID != 7 {
		t.Errorf("ekspektasi CoordinatorID 7 dari JWT, didapat %d", res.Data.CoordinatorID)
	}
	if res.Data.Status != model.DistributionStatusAllocated {
		t.Errorf("ekspektasi status allocated, didapat %s", res.Data.Status)
	}
	if !strings.HasPrefix(res.Data.CouponCode, "KBN-") || len(res.Data.CouponCode) > 30 {
		t.Errorf("format coupon_code tidak valid: %s", res.Data.CouponCode)
	}
	if distRepo.allocateCalls != 1 || distRepo.lastActorID != 7 {
		t.Errorf("ekspektasi AllocateCouponTx dipanggil sekali dengan actorID 7, didapat calls=%d actor=%d", distRepo.allocateCalls, distRepo.lastActorID)
	}
	if logRepo.createCalls != 0 {
		t.Errorf("tidak boleh ada duplicate log call dari service, didapat %d", logRepo.createCalls)
	}
}

func TestDistributionService_Create_InvalidJSON(t *testing.T) {
	app, _, _, _ := setupDistributionApp(7)

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", []byte("{invalid"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("ekspektasi status 400, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Create_MissingActorID(t *testing.T) {
	app, _, animalRepo, _ := setupDistributionApp(0)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 0)

	body, _ := json.Marshal(model.DistributionCreateRequest{
		AnimalID:      animal.ID,
		RecipientNIK:  "3201012345678901",
		RecipientName: "Budi",
		RecipientRT:   "RT01",
	})

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("ekspektasi status 401 saat actor ID tidak ada, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Create_ValidationErrors(t *testing.T) {
	app, _, animalRepo, _ := setupDistributionApp(7)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 0)

	cases := []struct {
		name string
		req  model.DistributionCreateRequest
	}{
		{
			name: "invalid animal id",
			req: model.DistributionCreateRequest{
				AnimalID:      0,
				RecipientNIK:  "3201012345678901",
				RecipientName: "Budi",
				RecipientRT:   "RT01",
			},
		},
		{
			name: "invalid nik",
			req: model.DistributionCreateRequest{
				AnimalID:      animal.ID,
				RecipientNIK:  "12345",
				RecipientName: "Budi",
				RecipientRT:   "RT01",
			},
		},
		{
			name: "empty recipient name",
			req: model.DistributionCreateRequest{
				AnimalID:      animal.ID,
				RecipientNIK:  "3201012345678901",
				RecipientName: "   ",
				RecipientRT:   "RT01",
			},
		},
		{
			name: "empty recipient rt",
			req: model.DistributionCreateRequest{
				AnimalID:      animal.ID,
				RecipientNIK:  "3201012345678901",
				RecipientName: "Budi",
				RecipientRT:   "",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(tc.req)
			resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("%s: ekspektasi status 400, didapat %d", tc.name, resp.StatusCode)
			}
		})
	}
}

func TestDistributionService_Create_AnimalNotFound(t *testing.T) {
	app, _, _, _ := setupDistributionApp(7)

	body, _ := json.Marshal(model.DistributionCreateRequest{
		AnimalID:      999,
		RecipientNIK:  "3201012345678901",
		RecipientName: "Budi",
		RecipientRT:   "RT01",
	})

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ekspektasi status 404, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Create_AnimalNotSlaughtered(t *testing.T) {
	for _, status := range []string{model.AnimalStatusRegistered, model.AnimalStatusDistributed} {
		t.Run(status, func(t *testing.T) {
			app, _, animalRepo, _ := setupDistributionApp(7)
			animal := seedTestAnimal(animalRepo, status, 10, 0)

			body, _ := json.Marshal(model.DistributionCreateRequest{
				AnimalID:      animal.ID,
				RecipientNIK:  "3201012345678901",
				RecipientName: "Budi",
				RecipientRT:   "RT01",
			})

			resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status hewan %s: ekspektasi 400, didapat %d", status, resp.StatusCode)
			}
		})
	}
}

func TestDistributionService_Create_QuotaExhausted(t *testing.T) {
	app, _, animalRepo, _ := setupDistributionApp(7)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 5, 5)

	body, _ := json.Marshal(model.DistributionCreateRequest{
		AnimalID:      animal.ID,
		RecipientNIK:  "3201012345678901",
		RecipientName: "Budi",
		RecipientRT:   "RT01",
	})

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("ekspektasi status 409 saat kuota habis, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Create_RepositoryErrors(t *testing.T) {
	cases := []struct {
		name       string
		txErr      error
		wantStatus int
	}{
		{name: "conflict", txErr: repository.ErrConflict, wantStatus: http.StatusConflict},
		{name: "quota exceeded tx", txErr: repository.ErrQuotaExceeded, wantStatus: http.StatusConflict},
		{name: "foreign key violation", txErr: repository.ErrForeignKeyViolation, wantStatus: http.StatusConflict},
		{name: "constraint violation", txErr: repository.ErrConstraintViolation, wantStatus: http.StatusBadRequest},
		{name: "internal error", txErr: errors.New("db failure"), wantStatus: http.StatusInternalServerError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(7)
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 0)
			distRepo.allocateErr = tc.txErr

			body, _ := json.Marshal(model.DistributionCreateRequest{
				AnimalID:      animal.ID,
				RecipientNIK:  "3201012345678901",
				RecipientName: "Budi",
				RecipientRT:   "RT01",
			})

			resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("%s: ekspektasi status %d, didapat %d", tc.name, tc.wantStatus, resp.StatusCode)
			}
		})
	}
}

// ----------------------------------------------------------------------------
// FIND ALL TESTS
// ----------------------------------------------------------------------------

func TestDistributionService_FindAll_Success(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(7)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 2)
	seedTestDistribution(distRepo, animal.ID, "KBN-001", model.DistributionStatusAllocated)
	seedTestDistribution(distRepo, animal.ID, "KBN-002", model.DistributionStatusRedeemed)

	resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	var res struct {
		Success bool                 `json:"success"`
		Data    []model.Distribution `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if !res.Success || len(res.Data) != 2 {
		t.Errorf("ekspektasi 2 data distribusi, didapat success=%v len=%d", res.Success, len(res.Data))
	}
}

func TestDistributionService_FindAll_Empty(t *testing.T) {
	app, _, _, _ := setupDistributionApp(7)

	resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	var res struct {
		Success bool                 `json:"success"`
		Data    []model.Distribution `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if !res.Success || len(res.Data) != 0 {
		t.Errorf("ekspektasi list kosong, didapat success=%v len=%d", res.Success, len(res.Data))
	}
}

func TestDistributionService_FindAll_RepositoryError(t *testing.T) {
	app, distRepo, _, _ := setupDistributionApp(7)
	distRepo.findErr = errors.New("connection lost")

	resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("ekspektasi status 500, didapat %d", resp.StatusCode)
	}
}

// ----------------------------------------------------------------------------
// REDEEM TESTS
// ----------------------------------------------------------------------------

func TestDistributionService_Redeem_Success(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(5)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
	seedTestDistribution(distRepo, animal.ID, "KBN-REDEEM-01", model.DistributionStatusAllocated)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-REDEEM-01/redeem", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	var res struct {
		Success bool               `json:"success"`
		Data    model.Distribution `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if res.Data.Status != model.DistributionStatusRedeemed || res.Data.RedeemedAt == nil {
		t.Errorf("ekspektasi status redeemed dengan redeemed_at terisi, didapat %+v", res.Data)
	}
	if distRepo.redeemCalls != 1 || distRepo.lastActorID != 5 {
		t.Errorf("ekspektasi RedeemCouponTx dipanggil sekali dengan actorID 5, didapat calls=%d actor=%d", distRepo.redeemCalls, distRepo.lastActorID)
	}
}

func TestDistributionService_Redeem_EmptyOrInvalidCouponCode(t *testing.T) {
	app, _, _, _ := setupDistributionApp(5)

	respEmpty := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/redeem-empty", nil)
	if respEmpty.StatusCode != http.StatusBadRequest {
		t.Errorf("ekspektasi status 400 untuk kode kosong, didapat %d", respEmpty.StatusCode)
	}

	tooLong := strings.Repeat("A", 31)
	respLong := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/"+tooLong+"/redeem", nil)
	if respLong.StatusCode != http.StatusBadRequest {
		t.Errorf("ekspektasi status 400 untuk kode > 30 karakter, didapat %d", respLong.StatusCode)
	}
}

func TestDistributionService_Redeem_MissingActorID(t *testing.T) {
	app, _, _, _ := setupDistributionApp(0)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-001/redeem", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("ekspektasi status 401 saat actor ID tidak ada, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Redeem_NotFound(t *testing.T) {
	app, _, _, _ := setupDistributionApp(5)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-MISSING/redeem", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ekspektasi status 404, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Redeem_InvalidStatus(t *testing.T) {
	for _, status := range []string{model.DistributionStatusRedeemed, model.DistributionStatusCancelled} {
		t.Run(status, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(5)
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
			seedTestDistribution(distRepo, animal.ID, "KBN-STAT", status)

			resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-STAT/redeem", nil)
			if resp.StatusCode != http.StatusConflict {
				t.Errorf("status %s: ekspektasi 409, didapat %d", status, resp.StatusCode)
			}
			if distRepo.redeemCalls != 0 {
				t.Errorf("RedeemCouponTx tidak boleh dipanggil untuk status %s", status)
			}
		})
	}
}

func TestDistributionService_Redeem_TransactionError(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(5)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
	seedTestDistribution(distRepo, animal.ID, "KBN-ERR", model.DistributionStatusAllocated)

	distRepo.redeemErr = errors.New("tx failure")
	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-ERR/redeem", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("ekspektasi status 500, didapat %d", resp.StatusCode)
	}

	distRepo.redeemErr = repository.ErrInvalidStatusTransition
	respConflict := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-ERR/redeem", nil)
	if respConflict.StatusCode != http.StatusConflict {
		t.Errorf("ekspektasi status 409 untuk ErrInvalidStatusTransition, didapat %d", respConflict.StatusCode)
	}
}

// ----------------------------------------------------------------------------
// CANCEL TESTS
// ----------------------------------------------------------------------------

func TestDistributionService_Cancel_Success(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(3)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
	seedTestDistribution(distRepo, animal.ID, "KBN-CANCEL-01", model.DistributionStatusAllocated)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CANCEL-01/cancel", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	var res struct {
		Success bool               `json:"success"`
		Data    model.Distribution `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if res.Data.Status != model.DistributionStatusCancelled {
		t.Errorf("ekspektasi status cancelled, didapat %s", res.Data.Status)
	}
	if animalRepo.animals[animal.ID].AllocatedPackages != 0 {
		t.Errorf("ekspektasi kuota kembali menjadi 0, didapat %d", animalRepo.animals[animal.ID].AllocatedPackages)
	}
	if distRepo.cancelCalls != 1 || distRepo.lastActorID != 3 {
		t.Errorf("ekspektasi CancelCouponTx dipanggil sekali dengan actorID 3, didapat calls=%d actor=%d", distRepo.cancelCalls, distRepo.lastActorID)
	}
}

func TestDistributionService_Cancel_EmptyOrInvalidCouponCode(t *testing.T) {
	app, _, _, _ := setupDistributionApp(3)

	respEmpty := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/cancel-empty", nil)
	if respEmpty.StatusCode != http.StatusBadRequest {
		t.Errorf("ekspektasi status 400 untuk kode kosong, didapat %d", respEmpty.StatusCode)
	}

	tooLong := strings.Repeat("B", 31)
	respLong := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/"+tooLong+"/cancel", nil)
	if respLong.StatusCode != http.StatusBadRequest {
		t.Errorf("ekspektasi status 400 untuk kode > 30 karakter, didapat %d", respLong.StatusCode)
	}
}

func TestDistributionService_Cancel_MissingActorID(t *testing.T) {
	app, _, _, _ := setupDistributionApp(0)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-001/cancel", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("ekspektasi status 401 saat actor ID tidak ada, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Cancel_NotFound(t *testing.T) {
	app, _, _, _ := setupDistributionApp(3)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-MISSING/cancel", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("ekspektasi status 404, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Cancel_InvalidStatus(t *testing.T) {
	for _, status := range []string{model.DistributionStatusRedeemed, model.DistributionStatusCancelled} {
		t.Run(status, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(3)
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
			seedTestDistribution(distRepo, animal.ID, "KBN-STAT", status)

			resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-STAT/cancel", nil)
			if resp.StatusCode != http.StatusConflict {
				t.Errorf("status %s: ekspektasi 409, didapat %d", status, resp.StatusCode)
			}
			if distRepo.cancelCalls != 0 {
				t.Errorf("CancelCouponTx tidak boleh dipanggil untuk status %s", status)
			}
		})
	}
}

func TestDistributionService_Cancel_TransactionError(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(3)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
	seedTestDistribution(distRepo, animal.ID, "KBN-ERR", model.DistributionStatusAllocated)

	distRepo.cancelErr = errors.New("tx failure")
	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-ERR/cancel", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("ekspektasi status 500, didapat %d", resp.StatusCode)
	}

	var errResp helper.Response
	_ = json.NewDecoder(resp.Body).Decode(&errResp)
	if errResp.Success {
		t.Error("ekspektasi success false pada error response")
	}

	distRepo.cancelErr = repository.ErrInvalidStatusTransition
	respConflict := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-ERR/cancel", nil)
	if respConflict.StatusCode != http.StatusConflict {
		t.Errorf("ekspektasi status 409 untuk ErrInvalidStatusTransition, didapat %d", respConflict.StatusCode)
	}
}
