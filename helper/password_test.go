package helper_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"kurbantrack-backend/helper"
)

func TestHashPassword_Success(t *testing.T) {
	password := "RahasiaKurban2026!"
	hash, err := helper.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword gagal: %v", err)
	}

	if hash == "" || hash == password {
		t.Fatal("Hash tidak boleh kosong atau sama dengan plain password")
	}

	// Format hash bcrypt diawali dengan $2a$
	if !strings.HasPrefix(hash, "$2a$") {
		t.Errorf("Format hash bukan bcrypt ($2a$): %s", hash)
	}

	// Verifikasi kecocokan password
	if !helper.CheckPasswordHash(password, hash) {
		t.Error("CheckPasswordHash seharusnya menghasilkan true untuk password yang benar")
	}
}

func TestHashPassword_DifferentSalts(t *testing.T) {
	password := "PasswordKuat123"
	hash1, err1 := helper.HashPassword(password)
	hash2, err2 := helper.HashPassword(password)

	if err1 != nil || err2 != nil {
		t.Fatalf("Gagal hashing: %v, %v", err1, err2)
	}

	// Bcrypt harus menghasilkan hash berbeda karena salt unik setiap enkripsi
	if hash1 == hash2 {
		t.Error("Dua hash dari password yang sama tidak boleh identik (salt harus unik)")
	}

	// Kedua hash tetap valid untuk password yang sama
	if !helper.CheckPasswordHash(password, hash1) || !helper.CheckPasswordHash(password, hash2) {
		t.Error("Kedua hash harus valid untuk password yang sama")
	}
}

func TestHashPassword_EmptyOrWhitespace(t *testing.T) {
	_, err := helper.HashPassword("")
	if err == nil {
		t.Error("HashPassword seharusnya menghasilkan error untuk password kosong")
	}

	_, err = helper.HashPassword("   ")
	if err == nil {
		t.Error("HashPassword seharusnya menghasilkan error untuk password yang hanya whitespace")
	}
}

func TestCheckPasswordHash_WrongPassword(t *testing.T) {
	password := "PasswordAsli"
	hash, err := helper.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword gagal: %v", err)
	}

	if helper.CheckPasswordHash("PasswordSalah", hash) {
		t.Error("CheckPasswordHash seharusnya menghasilkan false untuk password yang salah")
	}
}

func TestCheckPasswordHash_EmptyInput(t *testing.T) {
	if helper.CheckPasswordHash("", "$2a$10$abcdefghijklmnopqrstuu") {
		t.Error("CheckPasswordHash harus false jika password kosong")
	}

	if helper.CheckPasswordHash("password", "") {
		t.Error("CheckPasswordHash harus false jika hash kosong")
	}
}

func TestHashPassword_Exact72Bytes_Valid(t *testing.T) {
	ascii72 := strings.Repeat("a", 72)
	hashASCII, err := helper.HashPassword(ascii72)
	if err != nil {
		t.Fatalf("HashPassword untuk tepat 72 byte ASCII seharusnya berhasil, didapat: %v", err)
	}
	if !helper.CheckPasswordHash(ascii72, hashASCII) {
		t.Error("CheckPasswordHash harus true untuk password 72 byte ASCII")
	}

	// 'é' adalah 2 byte UTF-8, sehingga 36 karakter = tepat 72 byte
	utf8Exact72 := strings.Repeat("é", 36)
	if len(utf8Exact72) != 72 {
		t.Fatalf("Setup test salah: panjang byte harus 72, didapat %d", len(utf8Exact72))
	}
	hashUTF8, err := helper.HashPassword(utf8Exact72)
	if err != nil {
		t.Fatalf("HashPassword untuk tepat 72 byte UTF-8 seharusnya berhasil, didapat: %v", err)
	}
	if !helper.CheckPasswordHash(utf8Exact72, hashUTF8) {
		t.Error("CheckPasswordHash harus true untuk password 72 byte UTF-8")
	}
}

func TestHashPassword_Exceeds72Bytes_ASCII(t *testing.T) {
	ascii73 := strings.Repeat("a", 73)
	_, err := helper.HashPassword(ascii73)
	if !errors.Is(err, helper.ErrPasswordTooLong) {
		t.Errorf("Ekspektasi ErrPasswordTooLong untuk 73 byte ASCII, didapat: %v", err)
	}
}

func TestHashPassword_Exceeds72Bytes_MultibyteUTF8(t *testing.T) {
	cases := []struct {
		name     string
		password string
	}{
		{
			name:     "37 karakter 2-byte (74 byte)",
			password: strings.Repeat("é", 37),
		},
		{
			name:     "19 karakter 4-byte (76 byte)",
			password: strings.Repeat("🔒", 19),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if utf8.RuneCountInString(tc.password) >= 72 {
				t.Fatalf("Setup harus memiliki jumlah karakter < 72, didapat %d", utf8.RuneCountInString(tc.password))
			}
			if len(tc.password) <= 72 {
				t.Fatalf("Setup harus memiliki panjang byte > 72, didapat %d", len(tc.password))
			}

			_, err := helper.HashPassword(tc.password)
			if !errors.Is(err, helper.ErrPasswordTooLong) {
				t.Errorf("Ekspektasi ErrPasswordTooLong, didapat: %v", err)
			}
		})
	}
}
