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
