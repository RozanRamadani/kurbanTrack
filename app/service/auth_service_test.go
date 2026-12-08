package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v2"
	"kurbantrack-backend/app/model"
	"kurbantrack-backend/app/repository"
	"kurbantrack-backend/app/service"
	"kurbantrack-backend/helper"
)

type mockUserRepoForServiceTest struct {
	users          map[int]*model.User
	nextID         int
	createCalls    int
	createErr      error
	findByEmailErr error
}

func newMockUserRepoForServiceTest() *mockUserRepoForServiceTest {
	return &mockUserRepoForServiceTest{
		users:  make(map[int]*model.User),
		nextID: 1,
	}
}

func (m *mockUserRepoForServiceTest) Create(ctx context.Context, user *model.User) error {
	m.createCalls++
	if m.createErr != nil {
		return m.createErr
	}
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

func (m *mockUserRepoForServiceTest) FindByID(ctx context.Context, id int) (*model.User, error) {
	u, ok := m.users[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

func (m *mockUserRepoForServiceTest) FindByEmail(ctx context.Context, email string) (*model.User, error) {
	if m.findByEmailErr != nil {
		return nil, m.findByEmailErr
	}
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (m *mockUserRepoForServiceTest) FindAll(ctx context.Context) ([]model.User, error) {
	list := make([]model.User, 0, len(m.users))
	for _, u := range m.users {
		list = append(list, *u)
	}
	return list, nil
}

func TestAuthService_RegisterUser_Success(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	req := &model.UserCreateRequest{
		Name:     "Budi Panitia",
		Email:    "budi@kurbantrack.local",
		Password: "password123",
		Role:     model.RolePanitiaDistribusi,
	}

	res, err := svc.RegisterUser(context.Background(), req)
	if err != nil {
		t.Fatalf("RegisterUser gagal: %v", err)
	}

	if res.ID <= 0 || res.Name != "Budi Panitia" || res.Email != "budi@kurbantrack.local" {
		t.Errorf("UserResponse tidak sesuai: %+v", res)
	}
	if res.Role != model.RolePanitiaDistribusi {
		t.Errorf("Role tidak sesuai: %s", res.Role)
	}
}

func TestAuthService_RegisterUser_NilRequest(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	_, err := svc.RegisterUser(context.Background(), nil)
	if err == nil {
		t.Fatal("RegisterUser seharusnya menghasilkan error untuk request nil")
	}

	var valErr *service.ValidationError
	if !errors.As(err, &valErr) {
		t.Errorf("Ekspektasi ValidationError, didapat: %T", err)
	}
}

func TestAuthService_RegisterUser_DuplicateEmail(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	req := &model.UserCreateRequest{
		Name:     "Budi Panitia",
		Email:    "budi@kurbantrack.local",
		Password: "password123",
		Role:     model.RolePanitiaDistribusi,
	}

	_, err := svc.RegisterUser(context.Background(), req)
	if err != nil {
		t.Fatalf("Registrasi pertama gagal: %v", err)
	}

	// Registrasi kedua dengan email yang sama
	_, err = svc.RegisterUser(context.Background(), req)
	if !errors.Is(err, service.ErrConflict) {
		t.Errorf("Ekspektasi ErrConflict saat email duplikat, didapat: %v", err)
	}
}

func TestAuthService_RegisterUser_PasswordLessThan6Chars(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	req := &model.UserCreateRequest{
		Name:     "Budi Panitia",
		Email:    "budi@kurbantrack.local",
		Password: "12345", // 5 karakter
		Role:     model.RolePanitiaDistribusi,
	}

	_, err := svc.RegisterUser(context.Background(), req)
	if err == nil {
		t.Fatal("RegisterUser seharusnya gagal saat password < 6 karakter")
	}

	var valErr *service.ValidationError
	if !errors.As(err, &valErr) {
		t.Errorf("Ekspektasi ValidationError, didapat: %T", err)
	}
}

func TestAuthService_RegisterUser_EmptyNameOrEmail(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	// Nama kosong
	req1 := &model.UserCreateRequest{
		Name:     "",
		Email:    "test@test.local",
		Password: "password123",
	}
	if _, err := svc.RegisterUser(context.Background(), req1); err == nil {
		t.Error("Harus error jika nama kosong")
	}

	// Email kosong
	req2 := &model.UserCreateRequest{
		Name:     "Tester",
		Email:    "",
		Password: "password123",
	}
	if _, err := svc.RegisterUser(context.Background(), req2); err == nil {
		t.Error("Harus error jika email kosong")
	}
}

func TestAuthService_RegisterUser_InvalidRole(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	req := &model.UserCreateRequest{
		Name:     "Attacker",
		Email:    "attacker@evil.local",
		Password: "password123",
		Role:     "superadmin_invalid",
	}

	_, err := svc.RegisterUser(context.Background(), req)
	if err == nil {
		t.Fatal("RegisterUser seharusnya gagal saat role tidak valid")
	}

	var valErr *service.ValidationError
	if !errors.As(err, &valErr) || valErr.Field != "role" {
		t.Errorf("Ekspektasi ValidationError pada field role, didapat: %v", err)
	}
}

func TestAuthService_RegisterUser_DefaultRole(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	// Request dengan role kosong
	req := &model.UserCreateRequest{
		Name:     "Budi",
		Email:    "budi@test.local",
		Password: "password123",
		Role:     "",
	}

	res, err := svc.RegisterUser(context.Background(), req)
	if err != nil {
		t.Fatalf("RegisterUser gagal: %v", err)
	}

	if res.Role != model.RolePanitiaDistribusi {
		t.Errorf("Role default harus panitia_distribusi, didapat: %s", res.Role)
	}
}

func TestAuthService_RegisterUser_RepositoryGenericError(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	repo.createErr = errors.New("database connection failed")
	svc := service.NewAuthService(repo)

	req := &model.UserCreateRequest{
		Name:     "Budi",
		Email:    "budi@test.local",
		Password: "password123",
		Role:     model.RolePanitiaDistribusi,
	}

	_, err := svc.RegisterUser(context.Background(), req)
	if err == nil || err.Error() != "database connection failed" {
		t.Errorf("Ekspektasi error database connection failed, didapat: %v", err)
	}
}

func TestAuthService_LoginUser_Success(t *testing.T) {
	_ = os.Setenv("JWT_SECRET", "test-secret-key-for-auth-tests")
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	// Register user terlebih dahulu
	hashed, _ := helper.HashPassword("secretPassword123")
	user := &model.User{
		Name:         "Admin Test",
		Email:        "admin@test.local",
		PasswordHash: hashed,
		Role:         model.RoleAdmin,
	}
	_ = repo.Create(context.Background(), user)

	loginReq := &model.UserLoginRequest{
		Email:    "admin@test.local",
		Password: "secretPassword123",
	}

	res, err := svc.LoginUser(context.Background(), loginReq)
	if err != nil {
		t.Fatalf("LoginUser gagal: %v", err)
	}

	if res.Token == "" {
		t.Error("Token JWT tidak boleh kosong")
	}
	if res.User.Email != "admin@test.local" || res.User.Role != model.RoleAdmin {
		t.Errorf("User data pada AuthResponse tidak sesuai: %+v", res.User)
	}
}

func TestAuthService_LoginUser_NilRequest(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	_, err := svc.LoginUser(context.Background(), nil)
	if err == nil {
		t.Fatal("LoginUser seharusnya gagal saat request nil")
	}

	var valErr *service.ValidationError
	if !errors.As(err, &valErr) {
		t.Errorf("Ekspektasi ValidationError, didapat: %T", err)
	}
}

func TestAuthService_LoginUser_EmailNotFound(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	loginReq := &model.UserLoginRequest{
		Email:    "notfound@test.local",
		Password: "somePassword123",
	}

	_, err := svc.LoginUser(context.Background(), loginReq)
	if !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("Ekspektasi ErrUnauthorized saat email tidak ditemukan, didapat: %v", err)
	}
}

func TestAuthService_LoginUser_WrongPassword(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	hashed, _ := helper.HashPassword("correctPassword123")
	user := &model.User{
		Name:         "User Test",
		Email:        "user@test.local",
		PasswordHash: hashed,
		Role:         model.RolePanitiaDistribusi,
	}
	_ = repo.Create(context.Background(), user)

	loginReq := &model.UserLoginRequest{
		Email:    "user@test.local",
		Password: "wrongPassword123",
	}

	_, err := svc.LoginUser(context.Background(), loginReq)
	if !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("Ekspektasi ErrUnauthorized saat password salah, didapat: %v", err)
	}
}

func TestAuthService_LoginUser_EmptyCredentials(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	// Email kosong
	_, err := svc.LoginUser(context.Background(), &model.UserLoginRequest{Email: "", Password: "pass"})
	if err == nil {
		t.Error("Harus error jika email kosong")
	}

	// Password kosong
	_, err = svc.LoginUser(context.Background(), &model.UserLoginRequest{Email: "test@test.com", Password: ""})
	if err == nil {
		t.Error("Harus error jika password kosong")
	}
}

func TestAuthService_LoginUser_RepositoryGenericError(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	repo.findByEmailErr = errors.New("db query timeout")
	svc := service.NewAuthService(repo)

	loginReq := &model.UserLoginRequest{
		Email:    "user@test.local",
		Password: "password123",
	}

	_, err := svc.LoginUser(context.Background(), loginReq)
	if err == nil || err.Error() != "db query timeout" {
		t.Errorf("Ekspektasi db query timeout, didapat: %v", err)
	}
}

func TestAuthService_RegisterAndLogin_Exact72Bytes_Success(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-for-auth-tests")
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)
	ctx := context.Background()

	cases := []struct {
		name     string
		email    string
		password string
	}{
		{
			name:     "ASCII tepat 72 byte",
			email:    "ascii72@kurbantrack.local",
			password: strings.Repeat("a", 72),
		},
		{
			name:     "UTF-8 multi-byte tepat 72 byte",
			email:    "utf872@kurbantrack.local",
			password: strings.Repeat("é", 36),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.password) != 72 {
				t.Fatalf("Setup harus tepat 72 byte, didapat %d", len(tc.password))
			}

			res, err := svc.RegisterUser(ctx, &model.UserCreateRequest{
				Name:     "User 72",
				Email:    tc.email,
				Password: tc.password,
				Role:     model.RolePanitiaDistribusi,
			})
			if err != nil {
				t.Fatalf("RegisterUser gagal untuk password 72 byte: %v", err)
			}
			if res.Email != tc.email {
				t.Errorf("Ekspektasi email %s, didapat %s", tc.email, res.Email)
			}

			loginRes, err := svc.LoginUser(ctx, &model.UserLoginRequest{
				Email:    tc.email,
				Password: tc.password,
			})
			if err != nil {
				t.Fatalf("LoginUser gagal untuk password 72 byte: %v", err)
			}
			if loginRes.Token == "" {
				t.Error("Token JWT tidak boleh kosong")
			}
		})
	}
}

func TestAuthService_RegisterUser_PasswordExceeds72Bytes_ASCII(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	_, err := svc.RegisterUser(context.Background(), &model.UserCreateRequest{
		Name:     "Budi Panjang",
		Email:    "long73@kurbantrack.local",
		Password: strings.Repeat("x", 73),
		Role:     model.RolePanitiaDistribusi,
	})
	if err == nil {
		t.Fatal("RegisterUser seharusnya gagal untuk password 73 byte")
	}

	var valErr *service.ValidationError
	if !errors.As(err, &valErr) || valErr.Field != "password" {
		t.Errorf("Ekspektasi ValidationError pada field 'password', didapat: %v", err)
	}
}

func TestAuthService_RegisterUser_PasswordExceeds72Bytes_MultibyteUTF8(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	pw := strings.Repeat("🔒", 19) // 19 rune, 76 byte
	if utf8.RuneCountInString(pw) >= 72 || len(pw) <= 72 {
		t.Fatalf("Setup UTF-8 tidak valid: runes=%d bytes=%d", utf8.RuneCountInString(pw), len(pw))
	}

	_, err := svc.RegisterUser(context.Background(), &model.UserCreateRequest{
		Name:     "Budi UTF8",
		Email:    "utf8long@kurbantrack.local",
		Password: pw,
		Role:     model.RolePanitiaDistribusi,
	})
	if err == nil {
		t.Fatal("RegisterUser seharusnya gagal saat panjang byte UTF-8 > 72 byte")
	}

	var valErr *service.ValidationError
	if !errors.As(err, &valErr) || valErr.Field != "password" {
		t.Errorf("Ekspektasi ValidationError pada field 'password', didapat: %v", err)
	}
}

func TestAuthService_RegisterHTTP_PasswordExceeds72Bytes_Returns400(t *testing.T) {
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	app := fiber.New()
	app.Post("/api/v1/auth/register", svc.Register)

	invalidCases := []struct {
		name     string
		email    string
		password string
	}{
		{
			name:     "73 byte ASCII",
			email:    "http73@kurbantrack.local",
			password: strings.Repeat("p", 73),
		},
		{
			name:     "37 rune multi-byte (74 byte)",
			email:    "httputf8@kurbantrack.local",
			password: strings.Repeat("é", 37),
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			payload, _ := json.Marshal(model.UserCreateRequest{
				Name:     "Tester HTTP",
				Email:    tc.email,
				Password: tc.password,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test gagal: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("Ekspektasi HTTP 400 Bad Request, didapat %d", resp.StatusCode)
			}

			var body struct {
				Success bool                   `json:"success"`
				Message string                 `json:"message"`
				Error   map[string]interface{} `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("Gagal decode JSON response: %v", err)
			}
			if body.Success {
				t.Error("Ekspektasi success=false")
			}
			if body.Error["field"] != "password" {
				t.Errorf("Ekspektasi error.field='password', didapat %v", body.Error["field"])
			}
		})
	}

	// Pastikan password tepat 72 byte mengembalikan 201 Created via HTTP
	validPayload, _ := json.Marshal(model.UserCreateRequest{
		Name:     "Tester Valid 72",
		Email:    "http72@kurbantrack.local",
		Password: strings.Repeat("k", 72),
	})
	validReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(validPayload))
	validReq.Header.Set("Content-Type", "application/json")

	validResp, err := app.Test(validReq, -1)
	if err != nil {
		t.Fatalf("app.Test valid 72 byte gagal: %v", err)
	}
	defer validResp.Body.Close()

	if validResp.StatusCode != http.StatusCreated {
		t.Errorf("Ekspektasi HTTP 201 Created untuk password 72 byte, didapat %d", validResp.StatusCode)
	}
}

func TestAuthService_RegisterHTTP_PreventsSelfAssignedRegionRT(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-for-auth-tests")

	rt01 := "RT01"
	rt02 := "RT02"

	cases := []struct {
		name     string
		email    string
		role     string
		regionRT *string
	}{
		{
			name:     "public registration dengan region_rt RT01 diabaikan",
			email:    "public.rt01@kurbantrack.local",
			role:     "",
			regionRT: &rt01,
		},
		{
			name:     "public registration dengan region_rt RT02 diabaikan",
			email:    "public.rt02@kurbantrack.local",
			role:     "",
			regionRT: &rt02,
		},
		{
			name:     "public registration tanpa region_rt tetap nil",
			email:    "public.nort@kurbantrack.local",
			role:     "",
			regionRT: nil,
		},
		{
			name:     "public registration dengan role admin dan region_rt RT01 diturunkan ke panitia tanpa region",
			email:    "public.admin@kurbantrack.local",
			role:     model.RoleAdmin,
			regionRT: &rt01,
		},
		{
			name:     "public registration dengan role koordinator_wilayah dan region_rt RT02 diturunkan ke panitia tanpa region",
			email:    "public.koord@kurbantrack.local",
			role:     model.RoleKoordinatorWilayah,
			regionRT: &rt02,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			app := fiber.New()
			app.Post("/api/v1/auth/register", svc.Register)
			app.Post("/api/v1/auth/login", svc.Login)

			payload, err := json.Marshal(model.UserCreateRequest{
				Name:     "Public User",
				Email:    tc.email,
				Password: "password123",
				Role:     tc.role,
				RegionRT: tc.regionRT,
			})
			if err != nil {
				t.Fatalf("Gagal marshal payload: %v", err)
			}

			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test register gagal: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("Ekspektasi HTTP 201 Created, didapat %d", resp.StatusCode)
			}

			var body struct {
				Success bool               `json:"success"`
				Message string             `json:"message"`
				Data    model.UserResponse `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("Gagal decode response register: %v", err)
			}
			if !body.Success {
				t.Error("Ekspektasi success=true")
			}
			if body.Data.Role != model.RolePanitiaDistribusi {
				t.Errorf("Ekspektasi response role %q, didapat %q", model.RolePanitiaDistribusi, body.Data.Role)
			}
			if body.Data.RegionRT != nil {
				t.Errorf("Ekspektasi response region_rt nil, didapat %q", *body.Data.RegionRT)
			}

			// Verifikasi nilai aktual yang disimpan ke repository
			stored, err := repo.FindByEmail(context.Background(), tc.email)
			if err != nil {
				t.Fatalf("User seharusnya tersimpan di repository: %v", err)
			}
			if stored.Role != model.RolePanitiaDistribusi {
				t.Errorf("Ekspektasi stored user role %q, didapat %q", model.RolePanitiaDistribusi, stored.Role)
			}
			if stored.RegionRT != nil {
				t.Errorf("Ekspektasi stored user RegionRT nil, didapat %q", *stored.RegionRT)
			}

			// Pastikan alur login tetap berfungsi dan JWT tidak membawa region_rt
			loginPayload, _ := json.Marshal(model.UserLoginRequest{
				Email:    tc.email,
				Password: "password123",
			})
			loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(loginPayload))
			loginReq.Header.Set("Content-Type", "application/json")

			loginResp, err := app.Test(loginReq, -1)
			if err != nil {
				t.Fatalf("app.Test login gagal: %v", err)
			}
			defer loginResp.Body.Close()

			if loginResp.StatusCode != http.StatusOK {
				t.Fatalf("Ekspektasi HTTP 200 OK saat login, didapat %d", loginResp.StatusCode)
			}

			var loginBody struct {
				Success bool               `json:"success"`
				Data    model.AuthResponse `json:"data"`
			}
			if err := json.NewDecoder(loginResp.Body).Decode(&loginBody); err != nil {
				t.Fatalf("Gagal decode response login: %v", err)
			}
			if loginBody.Data.Token == "" {
				t.Fatal("Token JWT tidak boleh kosong")
			}

			claims, err := helper.ParseToken(loginBody.Data.Token)
			if err != nil {
				t.Fatalf("Gagal parse JWT hasil login: %v", err)
			}
			if claims.Role != model.RolePanitiaDistribusi {
				t.Errorf("Ekspektasi JWT role %q, didapat %q", model.RolePanitiaDistribusi, claims.Role)
			}
			if claims.RegionRT != nil {
				t.Errorf("Ekspektasi JWT region_rt nil, didapat %q", *claims.RegionRT)
			}
		})
	}
}

func TestAuthService_RegisterUser_AuthorizedProvisioningPreservesRegionRT(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret-key-for-auth-tests")
	repo := newMockUserRepoForServiceTest()
	svc := service.NewAuthService(repo)

	region := "RT01"
	res, err := svc.RegisterUser(context.Background(), &model.UserCreateRequest{
		Name:     "Koordinator RT01",
		Email:    "koord.rt01@kurbantrack.local",
		Password: "password123",
		Role:     model.RoleKoordinatorWilayah,
		RegionRT: &region,
	})
	if err != nil {
		t.Fatalf("RegisterUser internal gagal: %v", err)
	}

	if res.Role != model.RoleKoordinatorWilayah {
		t.Errorf("Ekspektasi role %q, didapat %q", model.RoleKoordinatorWilayah, res.Role)
	}
	if res.RegionRT == nil || *res.RegionRT != region {
		t.Fatalf("Ekspektasi response region_rt %q, didapat %v", region, res.RegionRT)
	}

	stored, err := repo.FindByEmail(context.Background(), "koord.rt01@kurbantrack.local")
	if err != nil {
		t.Fatalf("User internal seharusnya tersimpan di repository: %v", err)
	}
	if stored.RegionRT == nil || *stored.RegionRT != region {
		t.Fatalf("Ekspektasi stored RegionRT %q, didapat %v", region, stored.RegionRT)
	}

	loginRes, err := svc.LoginUser(context.Background(), &model.UserLoginRequest{
		Email:    "koord.rt01@kurbantrack.local",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("LoginUser gagal: %v", err)
	}

	claims, err := helper.ParseToken(loginRes.Token)
	if err != nil {
		t.Fatalf("Gagal parse JWT hasil login: %v", err)
	}
	if claims.RegionRT == nil || *claims.RegionRT != region {
		t.Errorf("Ekspektasi JWT region_rt %q, didapat %v", region, claims.RegionRT)
	}
}

func TestAuthService_RegisterUser_FieldLengthBoundaries(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	email100 := strings.Repeat("a", 86) + "@example.local"
	email101 := strings.Repeat("a", 87) + "@example.local"
	if utf8.RuneCountInString(email100) != 100 || utf8.RuneCountInString(email101) != 101 {
		t.Fatalf("Setup panjang email tidak valid: len100=%d len101=%d",
			utf8.RuneCountInString(email100), utf8.RuneCountInString(email101))
	}

	validCases := []struct {
		name           string
		req            *model.UserCreateRequest
		expectedRegion *string
	}{
		{
			name: "name tepat 100 karakter ASCII diterima",
			req: &model.UserCreateRequest{
				Name:     strings.Repeat("a", 100),
				Email:    "name100@example.local",
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			},
		},
		{
			name: "name tepat 100 karakter UTF-8 multi-byte diterima",
			req: &model.UserCreateRequest{
				Name:     strings.Repeat("é", 100),
				Email:    "name100utf8@example.local",
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			},
		},
		{
			name: "email tepat 100 karakter diterima",
			req: &model.UserCreateRequest{
				Name:     "Email Batas",
				Email:    email100,
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			},
		},
		{
			name: "region_rt tepat 10 karakter ASCII diterima (provisioning internal)",
			req: &model.UserCreateRequest{
				Name:     "Koordinator RT",
				Email:    "rt10@example.local",
				Password: "password123",
				Role:     model.RoleKoordinatorWilayah,
				RegionRT: strPtr("RT01-RW009"),
			},
			expectedRegion: strPtr("RT01-RW009"),
		},
		{
			name: "region_rt tepat 10 karakter UTF-8 multi-byte diterima",
			req: &model.UserCreateRequest{
				Name:     "Koordinator UTF8",
				Email:    "rt10utf8@example.local",
				Password: "password123",
				Role:     model.RoleKoordinatorWilayah,
				RegionRT: strPtr(strings.Repeat("é", 10)),
			},
			expectedRegion: strPtr(strings.Repeat("é", 10)),
		},
		{
			name: "region_rt nil tetap diterima",
			req: &model.UserCreateRequest{
				Name:     "Admin Tanpa RT",
				Email:    "admin.nort@example.local",
				Password: "password123",
				Role:     model.RoleAdmin,
				RegionRT: nil,
			},
			expectedRegion: nil,
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			res, err := svc.RegisterUser(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("RegisterUser seharusnya berhasil, didapat error: %v", err)
			}
			if repo.createCalls != 1 {
				t.Errorf("Ekspektasi repo.Create dipanggil 1 kali, didapat %d", repo.createCalls)
			}
			stored, err := repo.FindByEmail(context.Background(), res.Email)
			if err != nil {
				t.Fatalf("User seharusnya tersimpan di repository: %v", err)
			}
			if tc.expectedRegion == nil {
				if stored.RegionRT != nil || res.RegionRT != nil {
					t.Errorf("Ekspektasi RegionRT nil, didapat stored=%v res=%v", stored.RegionRT, res.RegionRT)
				}
			} else {
				if stored.RegionRT == nil || *stored.RegionRT != *tc.expectedRegion {
					t.Errorf("Ekspektasi stored RegionRT %q, didapat %v", *tc.expectedRegion, stored.RegionRT)
				}
			}
		})
	}

	invalidCases := []struct {
		name          string
		req           *model.UserCreateRequest
		expectedField string
	}{
		{
			name: "name 101 karakter ASCII ditolak",
			req: &model.UserCreateRequest{
				Name:     strings.Repeat("a", 101),
				Email:    "name101@example.local",
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			},
			expectedField: "name",
		},
		{
			name: "name 101 karakter UTF-8 multi-byte ditolak",
			req: &model.UserCreateRequest{
				Name:     strings.Repeat("é", 101),
				Email:    "name101utf8@example.local",
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			},
			expectedField: "name",
		},
		{
			name: "email 101 karakter ditolak",
			req: &model.UserCreateRequest{
				Name:     "Email Panjang",
				Email:    email101,
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			},
			expectedField: "email",
		},
		{
			name: "region_rt 11 karakter ASCII ditolak",
			req: &model.UserCreateRequest{
				Name:     "Koordinator RT Panjang",
				Email:    "rt11@example.local",
				Password: "password123",
				Role:     model.RoleKoordinatorWilayah,
				RegionRT: strPtr("RT01-RW0099"),
			},
			expectedField: "region_rt",
		},
		{
			name: "region_rt 11 karakter UTF-8 multi-byte ditolak",
			req: &model.UserCreateRequest{
				Name:     "Koordinator RT UTF8 Panjang",
				Email:    "rt11utf8@example.local",
				Password: "password123",
				Role:     model.RoleKoordinatorWilayah,
				RegionRT: strPtr(strings.Repeat("é", 11)),
			},
			expectedField: "region_rt",
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			_, err := svc.RegisterUser(context.Background(), tc.req)
			if err == nil {
				t.Fatalf("RegisterUser seharusnya menolak input untuk kasus %q", tc.name)
			}

			var valErr *service.ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("Ekspektasi ValidationError, didapat %T (%v)", err, err)
			}
			if valErr.Field != tc.expectedField {
				t.Errorf("Ekspektasi field %q, didapat %q", tc.expectedField, valErr.Field)
			}
			if repo.createCalls != 0 {
				t.Errorf("Repository Create tidak boleh dipanggil saat validasi gagal, dipanggil %d kali", repo.createCalls)
			}
			if len(repo.users) != 0 {
				t.Errorf("Tidak boleh ada user tersimpan saat validasi gagal, jumlah=%d", len(repo.users))
			}
		})
	}
}

func TestAuthService_RegisterHTTP_FieldLengthBoundaries(t *testing.T) {
	email100 := strings.Repeat("b", 86) + "@example.local"
	email101 := strings.Repeat("b", 87) + "@example.local"

	invalidCases := []struct {
		name          string
		payload       model.UserCreateRequest
		expectedField string
	}{
		{
			name: "HTTP name 101 karakter mengembalikan 400",
			payload: model.UserCreateRequest{
				Name:     strings.Repeat("n", 101),
				Email:    "http.name101@example.local",
				Password: "password123",
			},
			expectedField: "name",
		},
		{
			name: "HTTP name 101 karakter UTF-8 mengembalikan 400",
			payload: model.UserCreateRequest{
				Name:     strings.Repeat("é", 101),
				Email:    "http.name101utf8@example.local",
				Password: "password123",
			},
			expectedField: "name",
		},
		{
			name: "HTTP email 101 karakter mengembalikan 400",
			payload: model.UserCreateRequest{
				Name:     "Tester Email Panjang",
				Email:    email101,
				Password: "password123",
			},
			expectedField: "email",
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			app := fiber.New()
			app.Post("/api/v1/auth/register", svc.Register)

			bodyBytes, _ := json.Marshal(tc.payload)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(bodyBytes))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test gagal: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("Ekspektasi HTTP 400 Bad Request, didapat %d", resp.StatusCode)
			}

			var body struct {
				Success bool                   `json:"success"`
				Message string                 `json:"message"`
				Error   map[string]interface{} `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("Gagal decode JSON response: %v", err)
			}
			if body.Success {
				t.Error("Ekspektasi success=false")
			}
			if body.Error["field"] != tc.expectedField {
				t.Errorf("Ekspektasi error.field=%q, didapat %v", tc.expectedField, body.Error["field"])
			}
			if repo.createCalls != 0 || len(repo.users) != 0 {
				t.Errorf("User tidak boleh tersimpan saat validasi HTTP gagal (createCalls=%d, users=%d)", repo.createCalls, len(repo.users))
			}
		})
	}

	validCases := []struct {
		name    string
		payload model.UserCreateRequest
	}{
		{
			name: "HTTP name tepat 100 karakter UTF-8 mengembalikan 201",
			payload: model.UserCreateRequest{
				Name:     strings.Repeat("é", 100),
				Email:    "http.name100@example.local",
				Password: "password123",
				Role:     model.RoleAdmin, // Pastikan pemaksaan role panitia_distribusi tetap bekerja
			},
		},
		{
			name: "HTTP email tepat 100 karakter mengembalikan 201",
			payload: model.UserCreateRequest{
				Name:     "Tester Email 100",
				Email:    email100,
				Password: "password123",
			},
		},
	}

	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			app := fiber.New()
			app.Post("/api/v1/auth/register", svc.Register)

			bodyBytes, _ := json.Marshal(tc.payload)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(bodyBytes))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test gagal: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("Ekspektasi HTTP 201 Created, didapat %d", resp.StatusCode)
			}
			if repo.createCalls != 1 {
				t.Errorf("Ekspektasi repo.Create dipanggil 1 kali, didapat %d", repo.createCalls)
			}
			stored, err := repo.FindByEmail(context.Background(), tc.payload.Email)
			if err != nil {
				t.Fatalf("User seharusnya tersimpan di repository: %v", err)
			}
			if stored.Role != model.RolePanitiaDistribusi {
				t.Errorf("Ekspektasi role public registration tetap %q, didapat %q", model.RolePanitiaDistribusi, stored.Role)
			}
		})
	}
}

func TestAuthService_RegisterUser_EmailFormatValidation(t *testing.T) {
	invalidEmails := []struct {
		name  string
		email string
	}{
		{name: "teks biasa tanpa @", email: "bukan-format-email"},
		{name: "domain kosong", email: "faris@"},
		{name: "local-part kosong", email: "@example.com"},
		{name: "domain diawali titik", email: "faris@.com"},
		{name: "domain diakhiri titik", email: "faris@example."},
		{name: "domain mengandung titik ganda", email: "faris@example..com"},
		{name: "domain tanpa TLD", email: "faris@localhost"},
		{name: "dengan display name", email: "Faris <faris@example.com>"},
		{name: "dengan angle brackets", email: "<faris@example.com>"},
		{name: "dengan komentar RFC", email: "faris@example.com (Faris)"},
		{name: "whitespace internal di local-part", email: "far is@example.com"},
		{name: "whitespace internal di domain", email: "faris@exa mple.com"},
		{name: "tanda @ ganda", email: "faris@@example.com"},
		{name: "underscore pada domain", email: "faris@example_test.com"},
		{name: "underscore di tengah label domain", email: "faris@exa_mple.com"},
		{name: "karakter ilegal tanda seru pada domain", email: "faris@exam!ple.com"},
		{name: "karakter ilegal pagar pada domain", email: "faris@example#.com"},
		{name: "karakter ilegal dolar pada domain", email: "faris@example$.com"},
		{name: "hyphen di awal label domain", email: "faris@-example.com"},
		{name: "hyphen di akhir label domain", email: "faris@example-.com"},
		{name: "label domain melebihi 63 karakter", email: "faris@" + strings.Repeat("a", 64) + ".com"},
		{name: "karakter non-ASCII pada domain", email: "faris@exämple.com"},
	}

	for _, tc := range invalidEmails {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			_, err := svc.RegisterUser(context.Background(), &model.UserCreateRequest{
				Name:     "Faris Tester",
				Email:    tc.email,
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			})
			if err == nil {
				t.Fatalf("RegisterUser seharusnya menolak email tidak valid %q", tc.email)
			}

			var valErr *service.ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("Ekspektasi ValidationError, didapat %T (%v)", err, err)
			}
			if valErr.Field != "email" {
				t.Errorf("Ekspektasi field 'email', didapat %q", valErr.Field)
			}
			if repo.createCalls != 0 {
				t.Errorf("Repository Create tidak boleh dipanggil untuk email tidak valid, dipanggil %d kali", repo.createCalls)
			}
			if len(repo.users) != 0 {
				t.Errorf("Tidak boleh ada user tersimpan untuk email tidak valid, jumlah=%d", len(repo.users))
			}
		})
	}

	validEmails := []struct {
		name          string
		inputEmail    string
		expectedEmail string
	}{
		{name: "standar .com", inputEmail: "faris@example.com", expectedEmail: "faris@example.com"},
		{name: "titik di local-part", inputEmail: "faris.sabiq@example.com", expectedEmail: "faris.sabiq@example.com"},
		{name: "angka dan multi-level TLD", inputEmail: "faris123@example.co.id", expectedEmail: "faris123@example.co.id"},
		{name: "plus addressing", inputEmail: "faris+test@example.com", expectedEmail: "faris+test@example.com"},
		{name: "trim dan lowercase tetap bekerja", inputEmail: "  Faris.Sabiq@Example.COM  ", expectedEmail: "faris.sabiq@example.com"},
		{name: "subdomain dengan hyphen", inputEmail: "faris@sub-domain.example.com", expectedEmail: "faris@sub-domain.example.com"},
		{name: "domain alfanumerik multi-level TLD", inputEmail: "faris123@domain123.co.id", expectedEmail: "faris123@domain123.co.id"},
		{name: "domain dengan hyphen dan angka", inputEmail: "faris@example-123.com", expectedEmail: "faris@example-123.com"},
		{name: "label domain tepat 63 karakter", inputEmail: "faris@" + strings.Repeat("a", 63) + ".com", expectedEmail: "faris@" + strings.Repeat("a", 63) + ".com"},
	}

	for _, tc := range validEmails {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			res, err := svc.RegisterUser(context.Background(), &model.UserCreateRequest{
				Name:     "Faris Valid",
				Email:    tc.inputEmail,
				Password: "password123",
				Role:     model.RolePanitiaDistribusi,
			})
			if err != nil {
				t.Fatalf("RegisterUser gagal untuk email valid %q: %v", tc.inputEmail, err)
			}
			if repo.createCalls != 1 {
				t.Errorf("Ekspektasi repo.Create dipanggil 1 kali, didapat %d", repo.createCalls)
			}
			if res.Email != tc.expectedEmail {
				t.Errorf("Ekspektasi normalized email %q, didapat %q", tc.expectedEmail, res.Email)
			}
		})
	}

	// Regression: provisioning internal dengan role & region_rt serta login tetap berfungsi normal
	t.Run("regression/internal provisioning and login", func(t *testing.T) {
		t.Setenv("JWT_SECRET", "test-secret-key-for-auth-tests")
		repo := newMockUserRepoForServiceTest()
		svc := service.NewAuthService(repo)
		rt01 := "RT01"

		res, err := svc.RegisterUser(context.Background(), &model.UserCreateRequest{
			Name:     "Koordinator RT01",
			Email:    "koord.rt01@example.co.id",
			Password: "password123",
			Role:     model.RoleKoordinatorWilayah,
			RegionRT: &rt01,
		})
		if err != nil {
			t.Fatalf("RegisterUser internal gagal: %v", err)
		}
		if res.Role != model.RoleKoordinatorWilayah || res.RegionRT == nil || *res.RegionRT != rt01 {
			t.Fatalf("Data provisioning internal tidak sesuai: %+v", res)
		}

		loginRes, err := svc.LoginUser(context.Background(), &model.UserLoginRequest{
			Email:    "koord.rt01@example.co.id",
			Password: "password123",
		})
		if err != nil {
			t.Fatalf("LoginUser gagal: %v", err)
		}
		if loginRes.Token == "" {
			t.Error("Token JWT tidak boleh kosong")
		}
	})
}

func TestAuthService_RegisterHTTP_EmailFormatValidation(t *testing.T) {
	invalidEmails := []string{
		"bukan-format-email",
		"faris@",
		"@example.com",
		"faris@.com",
		"Faris <faris@example.com>",
		"far is@example.com",
		"faris@example_test.com",
		"faris@exämple.com",
	}

	for _, email := range invalidEmails {
		t.Run("invalid/"+email, func(t *testing.T) {
			repo := newMockUserRepoForServiceTest()
			svc := service.NewAuthService(repo)

			app := fiber.New()
			app.Post("/api/v1/auth/register", svc.Register)

			payload, _ := json.Marshal(model.UserCreateRequest{
				Name:     "Tester HTTP",
				Email:    email,
				Password: "password123",
			})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")

			resp, err := app.Test(req, -1)
			if err != nil {
				t.Fatalf("app.Test gagal: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("Ekspektasi HTTP 400 Bad Request untuk %q, didapat %d", email, resp.StatusCode)
			}

			var body struct {
				Success bool                   `json:"success"`
				Message string                 `json:"message"`
				Error   map[string]interface{} `json:"error"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatalf("Gagal decode response JSON: %v", err)
			}
			if body.Success {
				t.Error("Ekspektasi success=false")
			}
			if body.Error["field"] != "email" {
				t.Errorf("Ekspektasi error.field='email', didapat %v", body.Error["field"])
			}
			if repo.createCalls != 0 || len(repo.users) != 0 {
				t.Errorf("User tidak boleh tersimpan untuk email tidak valid (createCalls=%d, users=%d)", repo.createCalls, len(repo.users))
			}
		})
	}

	t.Run("valid email returns 201 and enforces panitia_distribusi role", func(t *testing.T) {
		repo := newMockUserRepoForServiceTest()
		svc := service.NewAuthService(repo)

		app := fiber.New()
		app.Post("/api/v1/auth/register", svc.Register)

		payload, _ := json.Marshal(model.UserCreateRequest{
			Name:     "Faris Valid HTTP",
			Email:    "faris+test@example.com",
			Password: "password123",
			Role:     model.RoleAdmin,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")

		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatalf("app.Test gagal: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("Ekspektasi HTTP 201 Created, didapat %d", resp.StatusCode)
		}
		if repo.createCalls != 1 {
			t.Errorf("Ekspektasi repo.Create dipanggil 1 kali, didapat %d", repo.createCalls)
		}

		stored, err := repo.FindByEmail(context.Background(), "faris+test@example.com")
		if err != nil {
			t.Fatalf("User seharusnya tersimpan di repository: %v", err)
		}
		if stored.Role != model.RolePanitiaDistribusi {
			t.Errorf("Ekspektasi role public registration tetap %q, didapat %q", model.RolePanitiaDistribusi, stored.Role)
		}
	})
}
