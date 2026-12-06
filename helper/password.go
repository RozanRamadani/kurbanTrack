package helper

import (
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// MaxPasswordBytes adalah batas maksimum panjang password dalam byte sesuai batas bcrypt.
const MaxPasswordBytes = 72

// ErrPasswordTooLong dikembalikan saat password melebihi batas 72 byte bcrypt.
var ErrPasswordTooLong = errors.New("password maksimal 72 byte")

// HashPassword mengenkripsi plain password menggunakan bcrypt dengan cost standar (10).
func HashPassword(password string) (string, error) {
	if strings.TrimSpace(password) == "" {
		return "", errors.New("password tidak boleh kosong")
	}

	if len(password) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}

	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// CheckPasswordHash membandingkan plain password dengan password_hash dari database.
func CheckPasswordHash(password, hash string) bool {
	if password == "" || hash == "" {
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
