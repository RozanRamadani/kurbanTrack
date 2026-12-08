#!/usr/bin/env bash
#
# KurbanTrack Backend — Automated Code, Migration & Database Test Runner
#
# Menjalankan pengujian berurutan dari tahap paling ringan ke paling berat:
#   Tahap 1 — Static & Hygiene Check (gofmt, go vet, git diff --check)
#   Tahap 2 — Unit & HTTP Handler Tests tanpa DB (race detector)
#   Tahap 3 — PostgreSQL Integration & Concurrency Tests (database *_test)
#   Tahap 4 — Compilation Check
#
# Penggunaan:
#   ./scripts/test_db_and_code.sh
#   TEST_DATABASE_URL="postgres://user:pass@127.0.0.1:5432/kurbantrack_test?sslmode=disable" \
#     ./scripts/test_db_and_code.sh
#
# Prasyarat: Go toolchain, git, dan (untuk Tahap 3) PostgreSQL aktif dengan database
# yang namanya WAJIB berakhiran "_test".
#
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

DEFAULT_TEST_DATABASE_URL="postgres://student_task:task123@127.0.0.1:5432/kurbantrack_test?sslmode=disable"
BUILD_BIN="/tmp/kurbantrack_test_bin"

if [[ -t 1 ]]; then
    COLOR_GREEN=$'\033[0;32m'
    COLOR_RED=$'\033[0;31m'
    COLOR_YELLOW=$'\033[0;33m'
    COLOR_CYAN=$'\033[0;36m'
    COLOR_RESET=$'\033[0m'
else
    COLOR_GREEN=''
    COLOR_RED=''
    COLOR_YELLOW=''
    COLOR_CYAN=''
    COLOR_RESET=''
fi

PASSED_STAGES=()

info() { printf '%s\n' "${COLOR_CYAN}$*${COLOR_RESET}"; }
ok() { printf '%s\n' "${COLOR_GREEN}$*${COLOR_RESET}"; }
warn() { printf '%s\n' "${COLOR_YELLOW}$*${COLOR_RESET}"; }

fail() {
    printf '\n%s\n' "${COLOR_RED}[FAIL] $*${COLOR_RESET}" >&2
    exit 1
}

stage() {
    printf '\n%s\n' "${COLOR_CYAN}================================================================${COLOR_RESET}"
    printf '%s\n' "${COLOR_CYAN}==> $*${COLOR_RESET}"
    printf '%s\n' "${COLOR_CYAN}================================================================${COLOR_RESET}"
}

on_error() {
    local exit_code=$?
    local line_no=${1:-?}
    printf '\n%s\n' "${COLOR_RED}[FAIL] Perintah gagal pada baris ${line_no} (exit code ${exit_code}).${COLOR_RESET}" >&2
    exit "${exit_code}"
}
trap 'on_error ${LINENO}' ERR

# ----------------------------------------------------------------------------
# Util: ekstrak nama database dari TEST_DATABASE_URL (format URI libpq)
# ----------------------------------------------------------------------------
db_name_from_url() {
    local url=$1 path
    path=${url%%\?*}   # buang query string
    path=${path#*://}  # buang skema (postgres:// / postgresql://)
    path=${path#*/}    # buang kredensial + host:port
    printf '%s' "${path%/}"
}

# ----------------------------------------------------------------------------
# TAHAP 1 — Static & Hygiene Check
# ----------------------------------------------------------------------------
stage "TAHAP 1 — STATIC & HYGIENE CHECK"

info ">>> bash -n scripts/test_db_and_code.sh scripts/test_demo_e2e.sh"
bash -n scripts/test_db_and_code.sh scripts/test_demo_e2e.sh
ok "[PASS] Sintaks kedua Bash script valid"
PASSED_STAGES+=("Bash Syntax Check")

info ">>> gofmt -l ."
unformatted="$(gofmt -l .)"
if [[ -n "${unformatted}" ]]; then
    printf '%s\n' "${unformatted}"
    fail "gofmt menemukan file Go yang belum terformat. Jalankan: gofmt -w ."
fi
ok "[PASS] gofmt bersih (tidak ada file yang perlu diformat)"

info ">>> go vet ./..."
go vet ./...
ok "[PASS] go vet lolos tanpa peringatan"

info ">>> git diff --check"
git diff --check
ok "[PASS] git diff --check bersih (tanpa trailing whitespace / conflict marker)"
PASSED_STAGES+=("Tahap 1 — Static & Hygiene Check")

# ----------------------------------------------------------------------------
# TAHAP 2 — Unit & HTTP Handler Tests tanpa DB
# ----------------------------------------------------------------------------
stage "TAHAP 2 — UNIT & HTTP HANDLER TESTS (TANPA DB, RACE DETECTOR)"

info ">>> TEST_DATABASE_URL=\"\" go test -race -count=1 ./..."
# TEST_DATABASE_URL dikosongkan agar live PostgreSQL integration test di-skip
# dan seluruh unit test / mock service / HTTP handler test berjalan murni tanpa DB.
TEST_DATABASE_URL="" go test -race -count=1 ./...
ok "[PASS] Seluruh unit & HTTP handler test lolos dengan race detector"
PASSED_STAGES+=("Tahap 2 — Unit & HTTP Handler Tests (tanpa DB)")

# ----------------------------------------------------------------------------
# TAHAP 3 — PostgreSQL Integration & Concurrency Tests
# ----------------------------------------------------------------------------
stage "TAHAP 3 — POSTGRESQL INTEGRATION & CONCURRENCY TESTS"

TEST_DATABASE_URL="${TEST_DATABASE_URL:-${DEFAULT_TEST_DATABASE_URL}}"
if [[ -z "${TEST_DATABASE_URL}" ]]; then
    fail "TEST_DATABASE_URL kosong; set ke database PostgreSQL yang berakhiran '_test'."
fi
export TEST_DATABASE_URL

TEST_DB_NAME="$(db_name_from_url "${TEST_DATABASE_URL}")"
if [[ -z "${TEST_DB_NAME}" ]]; then
    fail "TEST_DATABASE_URL tidak memuat nama database: ${TEST_DATABASE_URL}"
fi
if [[ "${TEST_DB_NAME,,}" != *_test ]]; then
    fail "TEST_DATABASE_URL (${TEST_DATABASE_URL}) menunjuk database '${TEST_DB_NAME}'. Nama database test WAJIB berakhiran '_test' (contoh: kurbantrack_test) karena test ini melakukan DROP SCHEMA & TRUNCATE."
fi
info "Database test yang digunakan: ${TEST_DB_NAME}"

if command -v psql >/dev/null 2>&1; then
    info ">>> cek konektivitas PostgreSQL"
    if ! psql "${TEST_DATABASE_URL}" -v ON_ERROR_STOP=1 -Atc 'SELECT 1' >/dev/null 2>&1; then
        fail "Tidak dapat terhubung ke database test '${TEST_DB_NAME}'. Pastikan PostgreSQL aktif (pg_isready) dan database sudah dibuat: createdb -h <host> -U <user> ${TEST_DB_NAME}"
    fi
    ok "[PASS] Koneksi ke database test '${TEST_DB_NAME}' berhasil"
else
    warn "[WARN] psql tidak ditemukan; melewati pre-check konektivitas database."
fi

info ">>> go test -v -race -count=1 -run TestDistributionRepository_Integration ./app/repository/..."
go test -v -race -count=1 -run TestDistributionRepository_Integration ./app/repository/...
ok "[PASS] Integration test repository distribusi lolos (migrasi fresh + audit log)"

info ">>> go test -v -race -count=3 -run TestDistributionRepository_Concurrency ./app/repository/..."
# count=3 memverifikasi konsistensi hasil pada eksekusi berulang (tidak flaky).
go test -v -race -count=3 -run TestDistributionRepository_Concurrency ./app/repository/...
ok "[PASS] Concurrency test (kuota atomik, redeem/cancel race) konsisten 3x berturut-turut"
PASSED_STAGES+=("Tahap 3 — PostgreSQL Integration & Concurrency Tests (${TEST_DB_NAME})")

# ----------------------------------------------------------------------------
# TAHAP 4 — Compilation Check
# ----------------------------------------------------------------------------
stage "TAHAP 4 — COMPILATION CHECK"

info ">>> go build -o ${BUILD_BIN} ."
go build -o "${BUILD_BIN}" .
rm -f "${BUILD_BIN}"
if [[ -e "${BUILD_BIN}" ]]; then
    fail "Gagal menghapus binary sementara ${BUILD_BIN}; working tree harus tetap bersih."
fi
ok "[PASS] Kompilasi aplikasi berhasil (binary sementara sudah dihapus)"
PASSED_STAGES+=("Tahap 4 — Compilation Check")

# ----------------------------------------------------------------------------
# RINGKASAN
# ----------------------------------------------------------------------------
printf '\n%s\n' "${COLOR_GREEN}================================================================${COLOR_RESET}"
printf '%s\n' "${COLOR_GREEN}  RINGKASAN STATUS — SEMUA TAHAP PASS${COLOR_RESET}"
printf '%s\n' "${COLOR_GREEN}================================================================${COLOR_RESET}"
for passed in "${PASSED_STAGES[@]}"; do
    printf '  %s[PASS]%s %s\n' "${COLOR_GREEN}" "${COLOR_RESET}" "${passed}"
done
printf '\n'
ok "Selesai. Kode, migrasi, dan logika database KurbanTrack dalam kondisi hijau."
