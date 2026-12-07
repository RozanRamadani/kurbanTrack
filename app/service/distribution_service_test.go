package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	distributions     map[int]*model.Distribution
	logs              []model.DistributionLog
	animalRepo        *mockAnimalRepo
	nextID            int
	findErr           error
	allocateErr       error
	redeemErr         error
	cancelErr         error
	lastActorID       int
	lastRegionRT      string
	findAllCalls      int
	findByRegionCalls int
	allocateCalls     int
	redeemCalls       int
	cancelCalls       int
}

func newMockDistributionRepo(animalRepo *mockAnimalRepo) *mockDistributionRepo {
	return &mockDistributionRepo{
		distributions: make(map[int]*model.Distribution),
		logs:          make([]model.DistributionLog, 0),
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
	m.findAllCalls++
	if m.findErr != nil {
		return nil, m.findErr
	}
	list := make([]model.Distribution, 0, len(m.distributions))
	for _, d := range m.distributions {
		list = append(list, *d)
	}
	return list, nil
}

func (m *mockDistributionRepo) FindAllByRegionRT(ctx context.Context, regionRT string) ([]model.Distribution, error) {
	m.findByRegionCalls++
	m.lastRegionRT = regionRT
	if m.findErr != nil {
		return nil, m.findErr
	}
	list := make([]model.Distribution, 0)
	for _, d := range m.distributions {
		if strings.TrimSpace(d.RecipientRT) == strings.TrimSpace(regionRT) {
			list = append(list, *d)
		}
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
	m.logs = append(m.logs, model.DistributionLog{
		DistributionID: dist.ID,
		ActorID:        actorID,
		ToStatus:       dist.Status,
		CreatedAt:      dist.CreatedAt,
	})
	return nil
}

func (m *mockDistributionRepo) RedeemCouponTx(ctx context.Context, couponCode string, actorID int, regionRT string, note string) (*model.Distribution, error) {
	m.redeemCalls++
	m.lastActorID = actorID
	m.lastRegionRT = regionRT
	if m.redeemErr != nil {
		return nil, m.redeemErr
	}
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
			fromStatus := d.Status
			now := time.Now().UTC()
			d.Status = model.DistributionStatusRedeemed
			d.RedeemedAt = &now
			m.logs = append(m.logs, model.DistributionLog{
				DistributionID: d.ID,
				ActorID:        actorID,
				FromStatus:     &fromStatus,
				ToStatus:       d.Status,
				CreatedAt:      now,
			})
			copied := *d
			return &copied, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockDistributionRepo) CancelCouponTx(ctx context.Context, couponCode string, actorID int, regionRT string, note string) (*model.Distribution, error) {
	m.cancelCalls++
	m.lastActorID = actorID
	m.lastRegionRT = regionRT
	if m.cancelErr != nil {
		return nil, m.cancelErr
	}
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
			fromStatus := d.Status
			d.Status = model.DistributionStatusCancelled
			if animal, ok := m.animalRepo.animals[d.AnimalID]; ok && animal.AllocatedPackages > 0 {
				animal.AllocatedPackages--
			}
			m.logs = append(m.logs, model.DistributionLog{
				DistributionID: d.ID,
				ActorID:        actorID,
				FromStatus:     &fromStatus,
				ToStatus:       d.Status,
				CreatedAt:      time.Now().UTC(),
			})
			copied := *d
			return &copied, nil
		}
	}
	return nil, repository.ErrNotFound
}

type mockDistributionLogRepo struct {
	createCalls int
	findCalls   int
	logsByDist  map[int][]model.DistributionLog
	findErr     error
}

func (m *mockDistributionLogRepo) Create(ctx context.Context, log *model.DistributionLog) error {
	m.createCalls++
	return nil
}

func (m *mockDistributionLogRepo) FindByDistributionID(ctx context.Context, distributionID int) ([]model.DistributionLog, error) {
	m.findCalls++
	if m.findErr != nil {
		return nil, m.findErr
	}
	if m.logsByDist == nil {
		return make([]model.DistributionLog, 0), nil
	}
	list, ok := m.logsByDist[distributionID]
	if !ok {
		return make([]model.DistributionLog, 0), nil
	}
	copied := make([]model.DistributionLog, len(list))
	copy(copied, list)
	return copied, nil
}

var (
	_ repository.DistributionRepository    = (*mockDistributionRepo)(nil)
	_ repository.DistributionLogRepository = (*mockDistributionLogRepo)(nil)
)

func strPtr(s string) *string {
	return &s
}

func setupDistributionApp(actorID int, role string, regionRT *string) (*fiber.App, *mockDistributionRepo, *mockAnimalRepo, *mockDistributionLogRepo) {
	animalRepo := newMockAnimalRepo()
	distRepo := newMockDistributionRepo(animalRepo)
	logRepo := &mockDistributionLogRepo{
		logsByDist: make(map[int][]model.DistributionLog),
	}
	svc := service.NewDistributionService(distRepo, animalRepo, logRepo)

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		if actorID != 0 {
			c.Locals("user_id", actorID)
		}
		if role != "" {
			c.Locals("role", role)
		}
		c.Locals("region_rt", regionRT)
		return c.Next()
	})

	app.Post("/api/v1/distributions", svc.Create)
	app.Get("/api/v1/distributions", svc.FindAll)
	app.Patch("/api/v1/distributions/:code/redeem", svc.Redeem)
	app.Patch("/api/v1/distributions/redeem-empty", svc.Redeem)
	app.Patch("/api/v1/distributions/:code/cancel", svc.Cancel)
	app.Patch("/api/v1/distributions/cancel-empty", svc.Cancel)
	app.Get("/api/v1/distributions/:code/logs", svc.GetLogs)
	app.Get("/api/v1/distributions/logs-empty", svc.GetLogs)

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

func seedTestDistribution(distRepo *mockDistributionRepo, animalID int, code, nik, rt, status string) *model.Distribution {
	dist := &model.Distribution{
		ID:            distRepo.nextID,
		CouponCode:    code,
		AnimalID:      animalID,
		CoordinatorID: 2,
		RecipientNIK:  nik,
		RecipientName: "Budi Santoso",
		RecipientRT:   rt,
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
// NIK MASKING TESTS
// ----------------------------------------------------------------------------

func TestMaskNIK_EdgeCases(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{name: "standard 16 digits", in: "1234567890123456", want: "123456******3456"},
		{name: "empty", in: "", want: ""},
		{name: "whitespace only", in: "   ", want: ""},
		{name: "single char", in: "1", want: "*"},
		{name: "4 chars", in: "1234", want: "****"},
		{name: "5 chars", in: "12345", want: "***45"},
		{name: "10 chars", in: "1234567890", want: "********90"},
		{name: "20 chars abnormal", in: "12345678901234567890", want: "123456**********7890"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := service.MaskNIK(tc.in)
			if got != tc.want {
				t.Errorf("MaskNIK(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// ----------------------------------------------------------------------------
// CREATE TESTS
// ----------------------------------------------------------------------------

func TestDistributionService_Create_SuccessAndMaskedResponse(t *testing.T) {
	app, distRepo, animalRepo, logRepo := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 0)

	rawNIK := "1234567890123456"
	payload := model.DistributionCreateRequest{
		AnimalID:      animal.ID,
		CoordinatorID: 999, // harus diabaikan dan diganti user_id JWT (7)
		RecipientNIK:  rawNIK,
		RecipientName: "Budi Santoso",
		RecipientRT:   "RT01",
	}
	body, _ := json.Marshal(payload)

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("ekspektasi status 201, didapat %d", resp.StatusCode)
	}

	rawBody, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(rawBody), rawNIK) {
		t.Fatalf("response Create tidak boleh mengekspos NIK asli: %s", string(rawBody))
	}

	var res struct {
		Success bool                       `json:"success"`
		Data    model.DistributionResponse `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}

	if !res.Success {
		t.Error("ekspektasi success true")
	}
	if res.Data.RecipientNIK != "123456******3456" {
		t.Errorf("ekspektasi NIK tersamarkan '123456******3456', didapat %q", res.Data.RecipientNIK)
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
	if distRepo.distributions[res.Data.ID].RecipientNIK != rawNIK {
		t.Errorf("NIK asli di database tidak boleh berubah, didapat %q", distRepo.distributions[res.Data.ID].RecipientNIK)
	}
	if distRepo.allocateCalls != 1 || distRepo.lastActorID != 7 {
		t.Errorf("ekspektasi AllocateCouponTx dipanggil sekali dengan actorID 7, didapat calls=%d actor=%d", distRepo.allocateCalls, distRepo.lastActorID)
	}
	if logRepo.createCalls != 0 {
		t.Errorf("tidak boleh ada duplicate log call dari service, didapat %d", logRepo.createCalls)
	}
}

func TestDistributionService_Create_RoleAndRegionAuthorization(t *testing.T) {
	validBody, _ := json.Marshal(model.DistributionCreateRequest{
		AnimalID:      1,
		RecipientNIK:  "1234567890123456",
		RecipientName: "Budi",
		RecipientRT:   "RT01",
	})

	cases := []struct {
		name       string
		actorID    int
		role       string
		regionRT   *string
		body       []byte
		wantStatus int
	}{
		{name: "missing actor id", actorID: 0, role: model.RoleKoordinatorWilayah, regionRT: strPtr("RT01"), body: validBody, wantStatus: http.StatusUnauthorized},
		{name: "missing role", actorID: 7, role: "", regionRT: strPtr("RT01"), body: validBody, wantStatus: http.StatusUnauthorized},
		{name: "admin forbidden", actorID: 1, role: model.RoleAdmin, regionRT: nil, body: validBody, wantStatus: http.StatusForbidden},
		{name: "panitia forbidden", actorID: 3, role: model.RolePanitiaDistribusi, regionRT: strPtr("RT01"), body: validBody, wantStatus: http.StatusForbidden},
		{name: "koordinator nil region", actorID: 7, role: model.RoleKoordinatorWilayah, regionRT: nil, body: validBody, wantStatus: http.StatusForbidden},
		{name: "koordinator empty region", actorID: 7, role: model.RoleKoordinatorWilayah, regionRT: strPtr(""), body: validBody, wantStatus: http.StatusForbidden},
		{name: "koordinator whitespace region", actorID: 7, role: model.RoleKoordinatorWilayah, regionRT: strPtr("   "), body: validBody, wantStatus: http.StatusForbidden},
		{name: "koordinator cross region recipient_rt", actorID: 7, role: model.RoleKoordinatorWilayah, regionRT: strPtr("RT02"), body: validBody, wantStatus: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(tc.actorID, tc.role, tc.regionRT)
			seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 0)

			resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", tc.body)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("%s: ekspektasi status %d, didapat %d", tc.name, tc.wantStatus, resp.StatusCode)
			}
			if distRepo.allocateCalls != 0 {
				t.Errorf("%s: AllocateCouponTx tidak boleh dipanggil", tc.name)
			}
		})
	}
}

func TestDistributionService_Create_InvalidJSON(t *testing.T) {
	app, _, _, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))

	resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", []byte("{invalid"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("ekspektasi status 400, didapat %d", resp.StatusCode)
	}
}

func TestDistributionService_Create_ValidationErrors(t *testing.T) {
	app, _, animalRepo, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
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
	app, _, _, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))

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
			app, _, animalRepo, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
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
	app, _, animalRepo, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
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
		{name: "animal not slaughtered tx", txErr: repository.ErrAnimalNotSlaughtered, wantStatus: http.StatusBadRequest},
		{name: "concurrent conflict tx", txErr: repository.ErrConcurrentConflict, wantStatus: http.StatusConflict},
		{name: "foreign key violation", txErr: repository.ErrForeignKeyViolation, wantStatus: http.StatusConflict},
		{name: "constraint violation", txErr: repository.ErrConstraintViolation, wantStatus: http.StatusBadRequest},
		{name: "internal error", txErr: errors.New("db failure"), wantStatus: http.StatusInternalServerError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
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
// FIND ALL TESTS (REGION SCOPING & MASKING)
// ----------------------------------------------------------------------------

func TestDistributionService_FindAll_AdminAllRegionsAndMasked(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(1, model.RoleAdmin, nil)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 2)
	seedTestDistribution(distRepo, animal.ID, "KBN-001", "1234567890123456", "RT01", model.DistributionStatusAllocated)
	seedTestDistribution(distRepo, animal.ID, "KBN-002", "6543210987654321", "RT02", model.DistributionStatusRedeemed)

	resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	rawBody, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(rawBody), "1234567890123456") || strings.Contains(string(rawBody), "6543210987654321") {
		t.Fatalf("admin response FindAll tidak boleh mengekspos NIK asli: %s", string(rawBody))
	}

	var res struct {
		Success bool                         `json:"success"`
		Data    []model.DistributionResponse `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if !res.Success || len(res.Data) != 2 {
		t.Fatalf("ekspektasi 2 data untuk admin, didapat success=%v len=%d", res.Success, len(res.Data))
	}
	if distRepo.findAllCalls != 1 || distRepo.findByRegionCalls != 0 {
		t.Errorf("admin harus memanggil FindAll (bukan FindAllByRegionRT), didapat all=%d byRegion=%d", distRepo.findAllCalls, distRepo.findByRegionCalls)
	}
}

func TestDistributionService_FindAll_NonAdminScopedToOwnRegion(t *testing.T) {
	roles := []string{model.RoleKoordinatorWilayah, model.RolePanitiaDistribusi}
	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(4, role, strPtr("RT01"))
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 2)
			seedTestDistribution(distRepo, animal.ID, "KBN-RT1", "1234567890123456", "RT01", model.DistributionStatusAllocated)
			seedTestDistribution(distRepo, animal.ID, "KBN-RT2", "6543210987654321", "RT02", model.DistributionStatusAllocated)

			// Query param manipulasi wilayah harus diabaikan
			resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions?region_rt=RT02&rt=RT02", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
			}

			rawBody, _ := io.ReadAll(resp.Body)
			if strings.Contains(string(rawBody), "1234567890123456") || strings.Contains(string(rawBody), "KBN-RT2") {
				t.Fatalf("response bocor NIK atau data wilayah lain: %s", string(rawBody))
			}

			var res struct {
				Success bool                         `json:"success"`
				Data    []model.DistributionResponse `json:"data"`
			}
			if err := json.Unmarshal(rawBody, &res); err != nil {
				t.Fatalf("gagal decode response: %v", err)
			}
			if len(res.Data) != 1 || res.Data[0].RecipientRT != "RT01" || res.Data[0].RecipientNIK != "123456******3456" {
				t.Errorf("ekspektasi 1 data RT01 dengan NIK tersamarkan, didapat %+v", res.Data)
			}
			if distRepo.findByRegionCalls != 1 || distRepo.lastRegionRT != "RT01" || distRepo.findAllCalls != 0 {
				t.Errorf("harus memanggil FindAllByRegionRT('RT01'), didapat calls=%d region=%q all=%d", distRepo.findByRegionCalls, distRepo.lastRegionRT, distRepo.findAllCalls)
			}
		})
	}
}

func TestDistributionService_FindAll_NonAdminMissingRegionForbidden(t *testing.T) {
	cases := []struct {
		name     string
		role     string
		regionRT *string
	}{
		{name: "koordinator nil region", role: model.RoleKoordinatorWilayah, regionRT: nil},
		{name: "koordinator empty region", role: model.RoleKoordinatorWilayah, regionRT: strPtr("")},
		{name: "koordinator whitespace region", role: model.RoleKoordinatorWilayah, regionRT: strPtr("   ")},
		{name: "panitia nil region", role: model.RolePanitiaDistribusi, regionRT: nil},
		{name: "panitia empty region", role: model.RolePanitiaDistribusi, regionRT: strPtr("")},
		{name: "panitia whitespace region", role: model.RolePanitiaDistribusi, regionRT: strPtr(" \t ")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, _, _ := setupDistributionApp(4, tc.role, tc.regionRT)

			resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s: ekspektasi 403, didapat %d", tc.name, resp.StatusCode)
			}
			if distRepo.findAllCalls != 0 || distRepo.findByRegionCalls != 0 {
				t.Errorf("%s: repository tidak boleh dipanggil saat region kosong", tc.name)
			}
		})
	}
}

func TestDistributionService_FindAll_EmptyAndRepositoryError(t *testing.T) {
	app, distRepo, _, _ := setupDistributionApp(1, model.RoleAdmin, nil)

	resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}
	var res struct {
		Success bool                         `json:"success"`
		Data    []model.DistributionResponse `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if !res.Success || len(res.Data) != 0 {
		t.Errorf("ekspektasi list kosong, didapat success=%v len=%d", res.Success, len(res.Data))
	}

	distRepo.findErr = errors.New("connection lost")
	respErr := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
	if respErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("ekspektasi status 500, didapat %d", respErr.StatusCode)
	}
}

// ----------------------------------------------------------------------------
// REDEEM TESTS (ROLE, ATOMIC REGION, MASKING)
// ----------------------------------------------------------------------------

func TestDistributionService_Redeem_SuccessAndMasked(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(5, model.RolePanitiaDistribusi, strPtr("RT01"))
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
	rawNIK := "1234567890123456"
	seedTestDistribution(distRepo, animal.ID, "KBN-REDEEM-01", rawNIK, "RT01", model.DistributionStatusAllocated)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-REDEEM-01/redeem", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	rawBody, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(rawBody), rawNIK) {
		t.Fatalf("response Redeem tidak boleh mengekspos NIK asli: %s", string(rawBody))
	}

	var res struct {
		Success bool                       `json:"success"`
		Data    model.DistributionResponse `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if res.Data.Status != model.DistributionStatusRedeemed || res.Data.RedeemedAt == nil {
		t.Errorf("ekspektasi status redeemed dengan redeemed_at terisi, didapat %+v", res.Data)
	}
	if res.Data.RecipientNIK != "123456******3456" {
		t.Errorf("ekspektasi NIK tersamarkan, didapat %q", res.Data.RecipientNIK)
	}
	if distRepo.redeemCalls != 1 || distRepo.lastActorID != 5 || distRepo.lastRegionRT != "RT01" {
		t.Errorf("ekspektasi RedeemCouponTx(actor=5, region='RT01'), didapat calls=%d actor=%d region=%q", distRepo.redeemCalls, distRepo.lastActorID, distRepo.lastRegionRT)
	}
	if len(distRepo.logs) != 1 || distRepo.logs[0].ToStatus != model.DistributionStatusRedeemed {
		t.Errorf("ekspektasi 1 audit log redeem, didapat %+v", distRepo.logs)
	}
}

func TestDistributionService_Redeem_RoleAndRegionAuthorization(t *testing.T) {
	cases := []struct {
		name       string
		actorID    int
		role       string
		regionRT   *string
		wantStatus int
		wantCalls  int
	}{
		{name: "missing actor id", actorID: 0, role: model.RolePanitiaDistribusi, regionRT: strPtr("RT01"), wantStatus: http.StatusUnauthorized, wantCalls: 0},
		{name: "admin forbidden", actorID: 1, role: model.RoleAdmin, regionRT: nil, wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "koordinator forbidden", actorID: 2, role: model.RoleKoordinatorWilayah, regionRT: strPtr("RT01"), wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "panitia nil region", actorID: 5, role: model.RolePanitiaDistribusi, regionRT: nil, wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "panitia whitespace region", actorID: 5, role: model.RolePanitiaDistribusi, regionRT: strPtr("   "), wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "panitia cross region atomic reject", actorID: 5, role: model.RolePanitiaDistribusi, regionRT: strPtr("RT02"), wantStatus: http.StatusForbidden, wantCalls: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(tc.actorID, tc.role, tc.regionRT)
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
			d := seedTestDistribution(distRepo, animal.ID, "KBN-CROSS-01", "1234567890123456", "RT01", model.DistributionStatusAllocated)

			resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CROSS-01/redeem", nil)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("%s: ekspektasi %d, didapat %d", tc.name, tc.wantStatus, resp.StatusCode)
			}
			if distRepo.redeemCalls != tc.wantCalls {
				t.Errorf("%s: ekspektasi redeemCalls=%d, didapat %d", tc.name, tc.wantCalls, distRepo.redeemCalls)
			}
			if distRepo.distributions[d.ID].Status != model.DistributionStatusAllocated {
				t.Errorf("%s: status kupon tidak boleh berubah saat ditolak", tc.name)
			}
			if len(distRepo.logs) != 0 {
				t.Errorf("%s: tidak boleh ada audit log saat transaksi ditolak", tc.name)
			}
		})
	}
}

func TestDistributionService_Redeem_ValidationNotFoundAndErrors(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(5, model.RolePanitiaDistribusi, strPtr("RT01"))

	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/redeem-empty", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("kode kosong: ekspektasi 400, didapat %d", resp.StatusCode)
	}
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/"+strings.Repeat("A", 31)+"/redeem", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("kode > 30: ekspektasi 400, didapat %d", resp.StatusCode)
	}
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-MISSING/redeem", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("not found: ekspektasi 404, didapat %d", resp.StatusCode)
	}

	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 2)
	seedTestDistribution(distRepo, animal.ID, "KBN-RED", "1234567890123456", "RT01", model.DistributionStatusRedeemed)
	seedTestDistribution(distRepo, animal.ID, "KBN-CAN", "1234567890123457", "RT01", model.DistributionStatusCancelled)

	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-RED/redeem", nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("sudah redeemed: ekspektasi 409, didapat %d", resp.StatusCode)
	}
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CAN/redeem", nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("sudah cancelled: ekspektasi 409, didapat %d", resp.StatusCode)
	}

	distRepo.redeemErr = errors.New("tx failure")
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-RED/redeem", nil); resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("tx error: ekspektasi 500, didapat %d", resp.StatusCode)
	}
}

// ----------------------------------------------------------------------------
// CANCEL TESTS (ROLE, ATOMIC REGION, QUOTA, MASKING)
// ----------------------------------------------------------------------------

func TestDistributionService_Cancel_SuccessAndMasked(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(3, model.RoleKoordinatorWilayah, strPtr("RT01"))
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
	rawNIK := "1234567890123456"
	seedTestDistribution(distRepo, animal.ID, "KBN-CANCEL-01", rawNIK, "RT01", model.DistributionStatusAllocated)

	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CANCEL-01/cancel", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ekspektasi status 200, didapat %d", resp.StatusCode)
	}

	rawBody, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(rawBody), rawNIK) {
		t.Fatalf("response Cancel tidak boleh mengekspos NIK asli: %s", string(rawBody))
	}

	var res struct {
		Success bool                       `json:"success"`
		Data    model.DistributionResponse `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &res); err != nil {
		t.Fatalf("gagal decode response: %v", err)
	}
	if res.Data.Status != model.DistributionStatusCancelled {
		t.Errorf("ekspektasi status cancelled, didapat %s", res.Data.Status)
	}
	if res.Data.RecipientNIK != "123456******3456" {
		t.Errorf("ekspektasi NIK tersamarkan, didapat %q", res.Data.RecipientNIK)
	}
	if animalRepo.animals[animal.ID].AllocatedPackages != 0 {
		t.Errorf("ekspektasi kuota kembali menjadi 0, didapat %d", animalRepo.animals[animal.ID].AllocatedPackages)
	}
	if distRepo.cancelCalls != 1 || distRepo.lastActorID != 3 || distRepo.lastRegionRT != "RT01" {
		t.Errorf("ekspektasi CancelCouponTx(actor=3, region='RT01'), didapat calls=%d actor=%d region=%q", distRepo.cancelCalls, distRepo.lastActorID, distRepo.lastRegionRT)
	}
	if len(distRepo.logs) != 1 || distRepo.logs[0].ToStatus != model.DistributionStatusCancelled {
		t.Errorf("ekspektasi 1 audit log cancel, didapat %+v", distRepo.logs)
	}
}

func TestDistributionService_Cancel_RoleAndRegionAuthorization(t *testing.T) {
	cases := []struct {
		name       string
		actorID    int
		role       string
		regionRT   *string
		wantStatus int
		wantCalls  int
	}{
		{name: "missing actor id", actorID: 0, role: model.RoleKoordinatorWilayah, regionRT: strPtr("RT01"), wantStatus: http.StatusUnauthorized, wantCalls: 0},
		{name: "admin forbidden", actorID: 1, role: model.RoleAdmin, regionRT: nil, wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "panitia forbidden", actorID: 5, role: model.RolePanitiaDistribusi, regionRT: strPtr("RT01"), wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "koordinator nil region", actorID: 3, role: model.RoleKoordinatorWilayah, regionRT: nil, wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "koordinator whitespace region", actorID: 3, role: model.RoleKoordinatorWilayah, regionRT: strPtr("   "), wantStatus: http.StatusForbidden, wantCalls: 0},
		{name: "koordinator cross region atomic reject", actorID: 3, role: model.RoleKoordinatorWilayah, regionRT: strPtr("RT02"), wantStatus: http.StatusForbidden, wantCalls: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, _ := setupDistributionApp(tc.actorID, tc.role, tc.regionRT)
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
			d := seedTestDistribution(distRepo, animal.ID, "KBN-CROSS-02", "1234567890123456", "RT01", model.DistributionStatusAllocated)

			resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CROSS-02/cancel", nil)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("%s: ekspektasi %d, didapat %d", tc.name, tc.wantStatus, resp.StatusCode)
			}
			if distRepo.cancelCalls != tc.wantCalls {
				t.Errorf("%s: ekspektasi cancelCalls=%d, didapat %d", tc.name, tc.wantCalls, distRepo.cancelCalls)
			}
			if distRepo.distributions[d.ID].Status != model.DistributionStatusAllocated {
				t.Errorf("%s: status kupon tidak boleh berubah saat ditolak", tc.name)
			}
			if animalRepo.animals[animal.ID].AllocatedPackages != 1 {
				t.Errorf("%s: kuota hewan tidak boleh berubah saat cancel ditolak", tc.name)
			}
			if len(distRepo.logs) != 0 {
				t.Errorf("%s: tidak boleh ada audit log saat transaksi ditolak", tc.name)
			}
		})
	}
}

func TestDistributionService_Cancel_ValidationNotFoundAndErrors(t *testing.T) {
	app, distRepo, animalRepo, _ := setupDistributionApp(3, model.RoleKoordinatorWilayah, strPtr("RT01"))

	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/cancel-empty", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("kode kosong: ekspektasi 400, didapat %d", resp.StatusCode)
	}
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/"+strings.Repeat("B", 31)+"/cancel", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("kode > 30: ekspektasi 400, didapat %d", resp.StatusCode)
	}
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-MISSING/cancel", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("not found: ekspektasi 404, didapat %d", resp.StatusCode)
	}

	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 2)
	seedTestDistribution(distRepo, animal.ID, "KBN-RED", "1234567890123456", "RT01", model.DistributionStatusRedeemed)
	seedTestDistribution(distRepo, animal.ID, "KBN-CAN", "1234567890123457", "RT01", model.DistributionStatusCancelled)

	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-RED/cancel", nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("sudah redeemed: ekspektasi 409, didapat %d", resp.StatusCode)
	}
	if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CAN/cancel", nil); resp.StatusCode != http.StatusConflict {
		t.Errorf("sudah cancelled: ekspektasi 409, didapat %d", resp.StatusCode)
	}

	distRepo.cancelErr = errors.New("tx failure")
	resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-RED/cancel", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("tx error: ekspektasi 500, didapat %d", resp.StatusCode)
	}

	var errResp helper.Response
	_ = json.NewDecoder(resp.Body).Decode(&errResp)
	if errResp.Success {
		t.Error("ekspektasi success false pada error response")
	}
}

func seedTestDistributionLogs(logRepo *mockDistributionLogRepo, distributionID int) {
	fromAllocated := model.DistributionStatusAllocated
	noteAllocate := "Alokasi kupon awal"
	noteRedeem := "Penukaran kupon selesai"
	logRepo.logsByDist[distributionID] = []model.DistributionLog{
		{
			ID:             1,
			DistributionID: distributionID,
			ActorID:        3,
			FromStatus:     nil,
			ToStatus:       model.DistributionStatusAllocated,
			Note:           &noteAllocate,
			CreatedAt:      time.Now().UTC(),
		},
		{
			ID:             2,
			DistributionID: distributionID,
			ActorID:        5,
			FromStatus:     &fromAllocated,
			ToStatus:       model.DistributionStatusRedeemed,
			Note:           &noteRedeem,
			CreatedAt:      time.Now().UTC(),
		},
	}
}

func TestDistributionService_GetLogs_AdminSuccessAllRegions(t *testing.T) {
	app, distRepo, animalRepo, logRepo := setupDistributionApp(1, model.RoleAdmin, nil)
	animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 2)
	d1 := seedTestDistribution(distRepo, animal.ID, "KBN-LOG-01", "1234567890123456", "RT 01", model.DistributionStatusAllocated)
	d2 := seedTestDistribution(distRepo, animal.ID, "KBN-LOG-02", "1234567890123457", "RT 02", model.DistributionStatusRedeemed)
	seedTestDistributionLogs(logRepo, d1.ID)
	seedTestDistributionLogs(logRepo, d2.ID)

	resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/KBN-LOG-02/logs", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin akses lintas RT: ekspektasi 200, didapat %d", resp.StatusCode)
	}
	if logRepo.findCalls != 1 {
		t.Errorf("ekspektasi findCalls=1, didapat %d", logRepo.findCalls)
	}

	var parsed struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			CouponCode     string                  `json:"coupon_code"`
			DistributionID int                     `json:"distribution_id"`
			Logs           []model.DistributionLog `json:"logs"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		t.Fatalf("gagal decode response GetLogs: %v", err)
	}
	if !parsed.Success {
		t.Error("ekspektasi success=true")
	}
	if parsed.Data.CouponCode != "KBN-LOG-02" || parsed.Data.DistributionID != d2.ID {
		t.Errorf("metadata coupon_code/distribution_id tidak sesuai: %+v", parsed.Data)
	}
	if len(parsed.Data.Logs) != 2 {
		t.Fatalf("ekspektasi 2 log, didapat %d", len(parsed.Data.Logs))
	}
	if parsed.Data.Logs[0].ToStatus != model.DistributionStatusAllocated || parsed.Data.Logs[1].ToStatus != model.DistributionStatusRedeemed {
		t.Errorf("urutan/isi status log tidak sesuai: %+v", parsed.Data.Logs)
	}
}

func TestDistributionService_GetLogs_RegionRolesOwnRegionSuccess(t *testing.T) {
	roles := []struct {
		name    string
		actorID int
		role    string
	}{
		{name: "koordinator wilayah own RT", actorID: 3, role: model.RoleKoordinatorWilayah},
		{name: "panitia distribusi own RT", actorID: 5, role: model.RolePanitiaDistribusi},
	}

	for _, tc := range roles {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, logRepo := setupDistributionApp(tc.actorID, tc.role, strPtr("RT 01"))
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
			d := seedTestDistribution(distRepo, animal.ID, "KBN-OWN-01", "1234567890123456", "RT 01", model.DistributionStatusRedeemed)
			seedTestDistributionLogs(logRepo, d.ID)

			resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/KBN-OWN-01/logs", nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s: ekspektasi 200, didapat %d", tc.name, resp.StatusCode)
			}
			if logRepo.findCalls != 1 {
				t.Errorf("%s: ekspektasi findCalls=1, didapat %d", tc.name, logRepo.findCalls)
			}

			var parsed struct {
				Success bool `json:"success"`
				Data    struct {
					CouponCode     string                  `json:"coupon_code"`
					DistributionID int                     `json:"distribution_id"`
					Logs           []model.DistributionLog `json:"logs"`
				} `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
				t.Fatalf("gagal decode response: %v", err)
			}
			if len(parsed.Data.Logs) != 2 || parsed.Data.DistributionID != d.ID {
				t.Errorf("%s: payload log tidak sesuai: %+v", tc.name, parsed.Data)
			}
		})
	}
}

func TestDistributionService_GetLogs_AuthorizationAndRegionScoping(t *testing.T) {
	cases := []struct {
		name       string
		actorID    int
		role       string
		regionRT   *string
		wantStatus int
	}{
		{name: "unauthenticated missing actor", actorID: 0, role: model.RolePanitiaDistribusi, regionRT: strPtr("RT 01"), wantStatus: http.StatusUnauthorized},
		{name: "invalid role", actorID: 9, role: "guest", regionRT: strPtr("RT 01"), wantStatus: http.StatusUnauthorized},
		{name: "koordinator missing region nil", actorID: 3, role: model.RoleKoordinatorWilayah, regionRT: nil, wantStatus: http.StatusForbidden},
		{name: "panitia whitespace region", actorID: 5, role: model.RolePanitiaDistribusi, regionRT: strPtr("   "), wantStatus: http.StatusForbidden},
		{name: "koordinator cross region denied", actorID: 3, role: model.RoleKoordinatorWilayah, regionRT: strPtr("RT 01"), wantStatus: http.StatusForbidden},
		{name: "panitia cross region denied", actorID: 5, role: model.RolePanitiaDistribusi, regionRT: strPtr("RT 01"), wantStatus: http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, distRepo, animalRepo, logRepo := setupDistributionApp(tc.actorID, tc.role, tc.regionRT)
			animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
			d := seedTestDistribution(distRepo, animal.ID, "KBN-RT02-01", "1234567890123456", "RT 02", model.DistributionStatusAllocated)
			seedTestDistributionLogs(logRepo, d.ID)

			resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/KBN-RT02-01/logs", nil)
			if resp.StatusCode != tc.wantStatus {
				t.Errorf("%s: ekspektasi %d, didapat %d", tc.name, tc.wantStatus, resp.StatusCode)
			}
			if logRepo.findCalls != 0 {
				t.Errorf("%s: logRepo.FindByDistributionID tidak boleh dipanggil saat ditolak, didapat %d", tc.name, logRepo.findCalls)
			}
		})
	}
}

func TestDistributionService_GetLogs_ValidationNotFoundAndRepoErrors(t *testing.T) {
	t.Run("validation and not found", func(t *testing.T) {
		app, _, _, logRepo := setupDistributionApp(1, model.RoleAdmin, nil)

		if resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/logs-empty", nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("kode kosong: ekspektasi 400, didapat %d", resp.StatusCode)
		}
		if resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/"+strings.Repeat("C", 31)+"/logs", nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("kode > 30: ekspektasi 400, didapat %d", resp.StatusCode)
		}
		if resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/KBN-4040/logs", nil); resp.StatusCode != http.StatusNotFound {
			t.Errorf("kupon tidak ditemukan: ekspektasi 404, didapat %d", resp.StatusCode)
		}
		if logRepo.findCalls != 0 {
			t.Errorf("ekspektasi logRepo.findCalls=0 saat gagal validasi/not found, didapat %d", logRepo.findCalls)
		}
	})

	t.Run("distribution repo find error returns 500", func(t *testing.T) {
		app, distRepo, _, logRepo := setupDistributionApp(1, model.RoleAdmin, nil)
		distRepo.findErr = errors.New("db find distribution failure")

		resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/KBN-ERR-01/logs", nil)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("distRepo error: ekspektasi 500, didapat %d", resp.StatusCode)
		}
		if logRepo.findCalls != 0 {
			t.Errorf("logRepo tidak boleh dipanggil jika FindByCouponCode gagal, didapat %d", logRepo.findCalls)
		}
	})

	t.Run("log repo find error returns 500", func(t *testing.T) {
		app, distRepo, animalRepo, logRepo := setupDistributionApp(1, model.RoleAdmin, nil)
		animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
		seedTestDistribution(distRepo, animal.ID, "KBN-LOG-ERR", "1234567890123456", "RT 01", model.DistributionStatusAllocated)
		logRepo.findErr = errors.New("db find logs failure")

		resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions/KBN-LOG-ERR/logs", nil)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Errorf("logRepo error: ekspektasi 500, didapat %d", resp.StatusCode)
		}
		if logRepo.findCalls != 1 {
			t.Errorf("ekspektasi logRepo.findCalls=1, didapat %d", logRepo.findCalls)
		}
	})
}

func TestDistributionService_Regression_EdgeCasesAndErrorSanitization(t *testing.T) {
	t.Run("Create over-allocated animal returns 409", func(t *testing.T) {
		app, distRepo, animalRepo, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
		animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 5, 6) // allocated > estimated

		body, _ := json.Marshal(model.DistributionCreateRequest{
			AnimalID:      animal.ID,
			RecipientNIK:  "3201012345678901",
			RecipientName: "Budi",
			RecipientRT:   "RT01",
		})
		resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
		if resp.StatusCode != http.StatusConflict {
			t.Errorf("ekspektasi 409 saat allocated > estimated, didapat %d", resp.StatusCode)
		}
		if distRepo.allocateCalls != 0 {
			t.Errorf("AllocateCouponTx tidak boleh dipanggil saat kuota terlampaui")
		}
	})

	t.Run("Create animal repo generic error returns 500 without leaking DB detail", func(t *testing.T) {
		app, _, animalRepo, _ := setupDistributionApp(7, model.RoleKoordinatorWilayah, strPtr("RT01"))
		animalRepo.findErr = errors.New("pgx internal secret host 10.0.0.5 timeout")

		body, _ := json.Marshal(model.DistributionCreateRequest{
			AnimalID:      1,
			RecipientNIK:  "3201012345678901",
			RecipientName: "Budi",
			RecipientRT:   "RT01",
		})
		resp := doJSONRequest(t, app, http.MethodPost, "/api/v1/distributions", body)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("ekspektasi 500, didapat %d", resp.StatusCode)
		}
		rawBody, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(rawBody), "10.0.0.5") || strings.Contains(string(rawBody), "pgx") {
			t.Errorf("response 500 tidak boleh membocorkan detail internal DB: %s", string(rawBody))
		}
	})

	t.Run("FindAll unauthenticated and invalid role return 401", func(t *testing.T) {
		appNoAuth, _, _, _ := setupDistributionApp(0, model.RoleAdmin, nil)
		if resp := doJSONRequest(t, appNoAuth, http.MethodGet, "/api/v1/distributions", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("missing actor: ekspektasi 401, didapat %d", resp.StatusCode)
		}

		appInvalidRole, _, _, _ := setupDistributionApp(1, "unknown_role", nil)
		if resp := doJSONRequest(t, appInvalidRole, http.MethodGet, "/api/v1/distributions", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("invalid role: ekspektasi 401, didapat %d", resp.StatusCode)
		}
	})

	t.Run("FindAllByRegionRT repo error returns 500 without leaking DB detail", func(t *testing.T) {
		app, distRepo, _, _ := setupDistributionApp(4, model.RoleKoordinatorWilayah, strPtr("RT01"))
		distRepo.findErr = errors.New("pq: fatal internal database error")

		resp := doJSONRequest(t, app, http.MethodGet, "/api/v1/distributions", nil)
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("ekspektasi 500, didapat %d", resp.StatusCode)
		}
		rawBody, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(rawBody), "pq:") {
			t.Errorf("response 500 tidak boleh membocorkan detail internal DB: %s", string(rawBody))
		}
	})

	t.Run("Redeem concurrent conflict returns 409", func(t *testing.T) {
		app, distRepo, animalRepo, _ := setupDistributionApp(5, model.RolePanitiaDistribusi, strPtr("RT01"))
		animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
		seedTestDistribution(distRepo, animal.ID, "KBN-CONC-R", "1234567890123456", "RT01", model.DistributionStatusAllocated)
		distRepo.redeemErr = repository.ErrConcurrentConflict

		resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CONC-R/redeem", nil)
		if resp.StatusCode != http.StatusConflict {
			t.Errorf("Redeem ErrConcurrentConflict: ekspektasi 409, didapat %d", resp.StatusCode)
		}
	})

	t.Run("Cancel concurrent conflict returns 409 and constraint violation returns 400", func(t *testing.T) {
		app, distRepo, animalRepo, _ := setupDistributionApp(3, model.RoleKoordinatorWilayah, strPtr("RT01"))
		animal := seedTestAnimal(animalRepo, model.AnimalStatusSlaughtered, 10, 1)
		seedTestDistribution(distRepo, animal.ID, "KBN-CONC-C", "1234567890123456", "RT01", model.DistributionStatusAllocated)

		distRepo.cancelErr = repository.ErrConcurrentConflict
		if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CONC-C/cancel", nil); resp.StatusCode != http.StatusConflict {
			t.Errorf("Cancel ErrConcurrentConflict: ekspektasi 409, didapat %d", resp.StatusCode)
		}

		distRepo.cancelErr = repository.ErrConstraintViolation
		if resp := doJSONRequest(t, app, http.MethodPatch, "/api/v1/distributions/KBN-CONC-C/cancel", nil); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("Cancel ErrConstraintViolation: ekspektasi 400, didapat %d", resp.StatusCode)
		}
	})
}
