#!/usr/bin/env bash
#
# KurbanTrack Backend — End-to-End Demo API & Quota Test Runner
#
# Menguji alur bisnis lengkap terhadap backend yang SEDANG BERJALAN dan database demo
# (default: kurbantrack_demo):
#   Tahap 1 — Cek environment, reset baseline demo (seed), cek /health
#   Tahap 2 — Autentikasi & RBAC (role + region scoping)
#   Tahap 3 — Alur transaksi: allocate -> redeem -> cancel -> audit logs
#   Tahap 4 — Verifikasi konsistensi kuota di PostgreSQL
#   Tahap 5 — Cleanup / restore baseline demo
#
# Penggunaan:
#   ./scripts/test_demo_e2e.sh
#
# Prasyarat:
#   - PostgreSQL aktif dan database kurbantrack_demo sudah dimigrasi
#   - Backend berjalan (go run . / ./kurbantrack) dengan .env menunjuk ke kurbantrack_demo
#   - curl, jq, psql tersedia
#
# PERINGATAN: script ini melakukan TRUNCATE + seed pada DB_NAME dari .env.
# Script menolak berjalan bila DB_NAME bukan "kurbantrack_demo".
#
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

EXPECTED_DB_NAME="kurbantrack_demo"
DEMO_PASSWORD="${DEMO_PASSWORD:-password123}"
SEED_FILE="scripts/seed_demo.sql"
MIGRATION_FILE="migrations/001_init_schema.sql"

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
NEEDS_RESTORE=0

info() { printf '%s\n' "${COLOR_CYAN}$*${COLOR_RESET}"; }
ok() { printf '%s\n' "${COLOR_GREEN}$*${COLOR_RESET}"; }
warn() { printf '%s\n' "${COLOR_YELLOW}$*${COLOR_RESET}"; }

fail() {
    printf '\n%s\n' "${COLOR_RED}[FAIL] $*${COLOR_RESET}" >&2
    exit 1
}

passed() { printf '    %s[PASS]%s %s\n' "${COLOR_GREEN}" "${COLOR_RESET}" "$*"; }

stage() {
    printf '\n%s\n' "${COLOR_CYAN}================================================================${COLOR_RESET}"
    printf '%s\n' "${COLOR_CYAN}==> $*${COLOR_RESET}"
    printf '%s\n' "${COLOR_CYAN}================================================================${COLOR_RESET}"
}

# ----------------------------------------------------------------------------
# Loader .env terbatas: hanya variabel yang dibutuhkan, tanpa `source` penuh
# agar nilai seperti JWT_SECRET tidak dieksekusi sebagai shell code.
# Variabel environment yang sudah di-export tetap diutamakan.
# ----------------------------------------------------------------------------
load_env_file() {
    local file=$1 line key value
    while IFS= read -r line || [[ -n "${line}" ]]; do
        line="${line%$'\r'}"
        [[ "${line}" =~ ^[[:space:]]*$ ]] && continue
        [[ "${line}" =~ ^[[:space:]]*# ]] && continue
        [[ "${line}" != *=* ]] && continue
        key="${line%%=*}"
        key="${key//[[:space:]]/}"
        value="${line#*=}"
        value="${value%\"}"
        value="${value#\"}"
        value="${value%\'}"
        value="${value#\'}"
        case "${key}" in
            APP_PORT | DB_HOST | DB_PORT | DB_USER | DB_PASSWORD | DB_NAME | DB_SSLMODE)
                if [[ -z "${!key-}" ]]; then
                    export "${key}=${value}"
                fi
                ;;
        esac
    done <"${file}"
}

if [[ -f "${REPO_ROOT}/.env" ]]; then
    load_env_file "${REPO_ROOT}/.env"
fi

TMP_DIR="$(mktemp -d)"
cleanup() {
    if [[ "${NEEDS_RESTORE}" -eq 1 ]]; then
        printf '\n'
        warn "[WARN] Pengujian berhenti sebelum Tahap 5 — memulihkan baseline ${DB_NAME} agar siap presentasi..."
        if "${PSQL_BASE[@]}" -v ON_ERROR_STOP=1 -q -f "${SEED_FILE}" >/dev/null 2>&1; then
            ok "[PASS] Baseline demo dipulihkan otomatis."
        else
            printf '%s\n' "${COLOR_RED}[FAIL] Gagal memulihkan baseline otomatis. Jalankan manual: psql -f ${SEED_FILE}${COLOR_RESET}" >&2
        fi
    fi
    rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

# ----------------------------------------------------------------------------
# TAHAP 1 — Environment & Reset Baseline Demo
# ----------------------------------------------------------------------------
stage "TAHAP 1 — CEK ENVIRONMENT & RESET BASELINE DEMO"

for tool in curl jq psql; do
    command -v "${tool}" >/dev/null 2>&1 || fail "Tool wajib tidak ditemukan: ${tool}."
    passed "tool tersedia: ${tool}"
done

DB_HOST="${DB_HOST:-127.0.0.1}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-postgres}"
DB_PASSWORD="${DB_PASSWORD-}"
DB_NAME="${DB_NAME:-}"
DB_SSLMODE="${DB_SSLMODE:-disable}"
APP_PORT="${APP_PORT:-8080}"

if [[ "${DB_NAME}" != "${EXPECTED_DB_NAME}" ]]; then
    fail "DB_NAME='${DB_NAME}' bukan '${EXPECTED_DB_NAME}'. Script ini melakukan TRUNCATE + seed, jadi hanya boleh dijalankan terhadap database demo. Periksa .env Anda."
fi
passed "DB_NAME=${DB_NAME} sesuai target demo"

export PGPASSWORD="${DB_PASSWORD}"
PSQL_BASE=(psql -h "${DB_HOST}" -p "${DB_PORT}" -U "${DB_USER}" -d "${DB_NAME}")

info ">>> cek PostgreSQL aktif (${DB_HOST}:${DB_PORT})"
if command -v pg_isready >/dev/null 2>&1; then
    pg_isready -h "${DB_HOST}" -p "${DB_PORT}" >/dev/null || fail "PostgreSQL tidak siap di ${DB_HOST}:${DB_PORT}. Jalankan service PostgreSQL terlebih dahulu."
    passed "pg_isready: PostgreSQL menerima koneksi"
fi
if ! "${PSQL_BASE[@]}" -Atc 'SELECT 1' >/dev/null 2>&1; then
    fail "Tidak dapat terhubung ke database '${DB_NAME}' sebagai '${DB_USER}'. Periksa .env dan pastikan database demo sudah dibuat."
fi
passed "koneksi database ${DB_NAME} berhasil"

info ">>> pastikan skema database demo tersedia"
TABLES_PRESENT="$("${PSQL_BASE[@]}" -Atc "SELECT to_regclass('public.animals') IS NOT NULL AND to_regclass('public.distributions') IS NOT NULL")"
if [[ "${TABLES_PRESENT}" != "t" ]]; then
    warn "[WARN] Skema demo belum lengkap — menerapkan ${MIGRATION_FILE}"
    "${PSQL_BASE[@]}" -v ON_ERROR_STOP=1 -q -f "${MIGRATION_FILE}" >/dev/null
    passed "migrasi ${MIGRATION_FILE} diterapkan"
else
    passed "skema database demo sudah tersedia"
fi

info ">>> reset baseline demo via ${SEED_FILE}"
# NEEDS_RESTORE diset SEBELUM seed dijalankan: bila seed gagal di tengah jalan,
# trap EXIT tetap berupaya memulihkan baseline demo.
NEEDS_RESTORE=1
"${PSQL_BASE[@]}" -v ON_ERROR_STOP=1 -q -f "${SEED_FILE}" >/dev/null
passed "seed baseline demo berhasil dimuat (4 user, 3 hewan, 3 kupon)"

API_BASE="http://127.0.0.1:${APP_PORT}/api/v1"
HEALTH_URL="http://127.0.0.1:${APP_PORT}/health"

info ">>> cek endpoint ${HEALTH_URL}"
SERVER_UP=0
for _ in $(seq 1 10); do
    if curl -fsS --max-time 3 "${HEALTH_URL}" >/dev/null 2>&1; then
        SERVER_UP=1
        break
    fi
    sleep 1
done
if [[ "${SERVER_UP}" -ne 1 ]]; then
    fail "Backend belum menyala di ${HEALTH_URL}. Jalankan server terlebih dahulu (contoh: go run .) dengan .env yang menunjuk ke ${DB_NAME}."
fi
HEALTH_REQUEST_STATUS="$(curl -sS -o "${TMP_DIR}/health.json" -w '%{http_code}' --max-time 5 "${HEALTH_URL}")"
[[ "${HEALTH_REQUEST_STATUS}" == "200" ]] || fail "GET /health mengembalikan HTTP ${HEALTH_REQUEST_STATUS}."
HTTP_BODY="$(cat "${TMP_DIR}/health.json")"
jq -e '.success == true and .data.database == "connected"' >/dev/null 2>&1 <<<"${HTTP_BODY}" ||
    fail "Health check tidak sehat: ${HTTP_BODY}"
passed "GET /health sehat (database connected)"
PASSED_STAGES+=("Tahap 1 — Environment & Reset Baseline Demo")

# ----------------------------------------------------------------------------
# Helper HTTP + assertion
# ----------------------------------------------------------------------------
HTTP_STATUS=""
HTTP_BODY=""

http() {
    local method=$1 path=$2 token=${3-} body=${4-}
    local -a args=(-sS -X "${method}" "${API_BASE}${path}" -H 'Accept: application/json'
        -o "${TMP_DIR}/body.json" -w '%{http_code}' --max-time 20)
    if [[ -n "${token}" ]]; then
        args+=(-H "Authorization: Bearer ${token}")
    fi
    if [[ -n "${body}" ]]; then
        args+=(-H 'Content-Type: application/json' --data-binary "${body}")
    fi
    if ! HTTP_STATUS="$(curl "${args[@]}")"; then
        fail "Request ${method} ${path} gagal (curl error). Pastikan backend berjalan di ${API_BASE}."
    fi
    HTTP_BODY="$(cat "${TMP_DIR}/body.json")"
}

assert_status() {
    local expected=$1 label=$2
    if [[ "${HTTP_STATUS}" != "${expected}" ]]; then
        fail "${label}: expected HTTP ${expected}, got HTTP ${HTTP_STATUS} — body: ${HTTP_BODY}"
    fi
    passed "${label} (HTTP ${HTTP_STATUS})"
}

assert_jq() {
    local label=$1 filter=$2
    if ! jq -e "${filter}" >/dev/null 2>&1 <<<"${HTTP_BODY}"; then
        fail "${label}: assertion gagal (${filter}) — body: ${HTTP_BODY}"
    fi
    passed "${label}"
}

assert_eq() {
    local expected=$1 actual=$2 label=$3
    if [[ "${expected}" != "${actual}" ]]; then
        fail "${label}: expected '${expected}', got '${actual}'"
    fi
    passed "${label} == ${expected}"
}

json_login() {
    jq -nc --arg email "$1" --arg password "${DEMO_PASSWORD}" '{email:$email, password:$password}'
}

json_allocate() {
    jq -nc --argjson animal_id "$1" --arg nik "$2" --arg name "$3" --arg rt "$4" \
        '{animal_id:$animal_id, recipient_nik:$nik, recipient_name:$name, recipient_rt:$rt}'
}

login() {
    local email=$1 var_name=$2 token
    http POST "/auth/login" "" "$(json_login "${email}")"
    assert_status 200 "POST /auth/login ${email}"
    assert_jq "login ${email} mengembalikan JWT" '.success == true and (.data.token | type == "string" and length > 20)'
    token="$(jq -r '.data.token // empty' <<<"${HTTP_BODY}")"
    [[ -n "${token}" ]] || fail "Token JWT kosong untuk ${email}"
    printf -v "${var_name}" '%s' "${token}"
}

# ----------------------------------------------------------------------------
# TAHAP 2 — Autentikasi & RBAC
# ----------------------------------------------------------------------------
stage "TAHAP 2 — AUTENTIKASI & RBAC (ROLE + REGION SCOPING)"

ADMIN_TOKEN=''
KOOR01_TOKEN=''
KOOR02_TOKEN=''
PANITIA01_TOKEN=''

login "admin@kurbantrack.id" ADMIN_TOKEN
login "koor.rt01@kurbantrack.id" KOOR01_TOKEN
login "koor.rt02@kurbantrack.id" KOOR02_TOKEN
login "panitia.rt01@kurbantrack.id" PANITIA01_TOKEN

info ">>> GET /api/v1/animals untuk memetakan data baseline"
http GET "/animals" "${ADMIN_TOKEN}"
assert_status 200 "GET /api/v1/animals (admin)"
assert_jq "daftar hewan berisi data baseline" '(.data | type == "array") and (.data | length >= 3)'

SAPI1_ID="$(jq -r '.data[] | select(.code == "SAPI-DEMO-01") | .id' <<<"${HTTP_BODY}")"
SAPI2_ID="$(jq -r '.data[] | select(.code == "SAPI-DEMO-02") | .id' <<<"${HTTP_BODY}")"
[[ -n "${SAPI1_ID}" ]] || fail "Hewan baseline SAPI-DEMO-01 tidak ditemukan di database demo."
[[ -n "${SAPI2_ID}" ]] || fail "Hewan baseline SAPI-DEMO-02 tidak ditemukan di database demo."
passed "SAPI-DEMO-01 (id=${SAPI1_ID}) dan SAPI-DEMO-02 (id=${SAPI2_ID}) ditemukan"

info ">>> RBAC wilayah: Koordinator RT02 mencoba alokasi penerima RT01 (harus 403)"
http POST "/distributions" "${KOOR02_TOKEN}" "$(json_allocate "${SAPI1_ID}" "3578010102990001" "Penerima Lintas Wilayah" "RT01")"
assert_status 403 "POST /api/v1/distributions lintas wilayah ditolak"

info ">>> RBAC role: Panitia Distribusi mencoba alokasi kupon (harus 403)"
http POST "/distributions" "${PANITIA01_TOKEN}" "$(json_allocate "${SAPI1_ID}" "3578010102990002" "Penerima Oleh Panitia" "RT01")"
assert_status 403 "POST /api/v1/distributions oleh panitia ditolak"

info ">>> RBAC role: Panitia Distribusi mencoba cancel kupon (harus 403)"
http GET "/distributions" "${ADMIN_TOKEN}"
assert_status 200 "GET /api/v1/distributions (admin)"
BASELINE_ALLOCATED_CODE="$(jq -r '[.data[] | select(.status == "allocated")][0].coupon_code // empty' <<<"${HTTP_BODY}")"
[[ -n "${BASELINE_ALLOCATED_CODE}" ]] || fail "Tidak ada kupon baseline berstatus 'allocated' untuk uji RBAC."
http PATCH "/distributions/${BASELINE_ALLOCATED_CODE}/cancel" "${PANITIA01_TOKEN}"
assert_status 403 "PATCH /api/v1/distributions/:code/cancel oleh panitia ditolak"
PASSED_STAGES+=("Tahap 2 — Autentikasi & RBAC")

# ----------------------------------------------------------------------------
# TAHAP 3 — Alur Transaksi: Allocate -> Redeem -> Cancel -> Audit Logs
# ----------------------------------------------------------------------------
stage "TAHAP 3 — ALUR TRANSAKSI (ALLOCATE -> REDEEM -> CANCEL -> LOGS)"

info ">>> verifikasi kuota awal SAPI-DEMO-01 (baseline = 2 paket teralokasi)"
http GET "/animals/${SAPI1_ID}" "${ADMIN_TOKEN}"
assert_status 200 "GET /api/v1/animals/:id (SAPI-DEMO-01)"
assert_jq "SAPI-DEMO-01 berstatus slaughtered" '.data.status == "slaughtered"'
INITIAL_ALLOCATED="$(jq -r '.data.allocated_packages' <<<"${HTTP_BODY}")"
assert_eq 2 "${INITIAL_ALLOCATED}" "kuota awal SAPI-DEMO-01"

info ">>> alokasi pada hewan berstatus registered (SAPI-DEMO-02) harus ditolak 400"
http POST "/distributions" "${KOOR01_TOKEN}" "$(json_allocate "${SAPI2_ID}" "3578010102990003" "Penerima Hewan Belum Sembelih" "RT01")"
assert_status 400 "POST /api/v1/distributions pada hewan 'registered' ditolak"

info ">>> buat 2 kupon baru di RT01 untuk SAPI-DEMO-01"
http POST "/distributions" "${KOOR01_TOKEN}" "$(json_allocate "${SAPI1_ID}" "3578010101991001" "Penerima E2E Satu" "RT01")"
assert_status 201 "alokasi kupon #1"
assert_jq "kupon #1 berstatus allocated" '.data.status == "allocated"'
COUPON_1="$(jq -r '.data.coupon_code // empty' <<<"${HTTP_BODY}")"
[[ -n "${COUPON_1}" ]] || fail "coupon_code kupon #1 kosong."
NIK_1_MASKED="$(jq -r '.data.recipient_nik' <<<"${HTTP_BODY}")"
[[ "${NIK_1_MASKED}" == *"*"* ]] || fail "NIK kupon #1 tidak tersamarkan: ${NIK_1_MASKED}"
[[ "${NIK_1_MASKED}" != "3578010101991001" ]] || fail "NIK lengkap bocor pada response kupon #1."
passed "NIK kupon #1 tersamarkan (${NIK_1_MASKED})"

http POST "/distributions" "${KOOR01_TOKEN}" "$(json_allocate "${SAPI1_ID}" "3578010101991002" "Penerima E2E Dua" "RT01")"
assert_status 201 "alokasi kupon #2"
assert_jq "kupon #2 berstatus allocated" '.data.status == "allocated"'
COUPON_2="$(jq -r '.data.coupon_code // empty' <<<"${HTTP_BODY}")"
[[ -n "${COUPON_2}" ]] || fail "coupon_code kupon #2 kosong."

info ">>> kuota SAPI-DEMO-01 naik menjadi 4 setelah 2 alokasi"
http GET "/animals/${SAPI1_ID}" "${ADMIN_TOKEN}"
assert_status 200 "GET /api/v1/animals/:id setelah alokasi"
assert_eq 4 "$(jq -r '.data.allocated_packages' <<<"${HTTP_BODY}")" "kuota setelah 2 alokasi"

info ">>> redeem kupon #1 oleh panitia.rt01"
http PATCH "/distributions/${COUPON_1}/redeem" "${PANITIA01_TOKEN}"
assert_status 200 "PATCH /api/v1/distributions/:code/redeem"
assert_jq "kupon #1 berstatus redeemed" '.data.status == "redeemed"'

info ">>> double redeem kupon #1 harus ditolak 409"
http PATCH "/distributions/${COUPON_1}/redeem" "${PANITIA01_TOKEN}"
assert_status 409 "double redeem ditolak"

info ">>> cancel kupon #2 oleh koor.rt01 harus mengembalikan kuota"
http PATCH "/distributions/${COUPON_2}/cancel" "${KOOR01_TOKEN}"
assert_status 200 "PATCH /api/v1/distributions/:code/cancel"
assert_jq "kupon #2 berstatus cancelled" '.data.status == "cancelled"'

http GET "/animals/${SAPI1_ID}" "${ADMIN_TOKEN}"
assert_status 200 "GET /api/v1/animals/:id setelah cancel"
assert_eq 3 "$(jq -r '.data.allocated_packages' <<<"${HTTP_BODY}")" "kuota setelah cancel (atomik dikembalikan)"

info ">>> redeem kupon yang sudah dibatalkan harus ditolak 409"
http PATCH "/distributions/${COUPON_2}/redeem" "${PANITIA01_TOKEN}"
assert_status 409 "redeem kupon cancelled ditolak"

info ">>> audit log kupon #1: allocated -> redeemed"
http GET "/distributions/${COUPON_1}/logs" "${PANITIA01_TOKEN}"
assert_status 200 "GET /api/v1/distributions/:code/logs (kupon #1)"
assert_jq "transisi status kupon #1 tercatat berurutan" \
    '[.data.logs[].to_status] == ["allocated", "redeemed"]'
assert_jq "from_status kupon #1 berantai (null -> allocated)" \
    '[.data.logs[].from_status] == [null, "allocated"]'

info ">>> audit log kupon #2: allocated -> cancelled"
http GET "/distributions/${COUPON_2}/logs" "${KOOR01_TOKEN}"
assert_status 200 "GET /api/v1/distributions/:code/logs (kupon #2)"
assert_jq "transisi status kupon #2 tercatat berurutan" \
    '[.data.logs[].to_status] == ["allocated", "cancelled"]'
assert_jq "from_status kupon #2 berantai (null -> allocated)" \
    '[.data.logs[].from_status] == [null, "allocated"]'

info ">>> region scoping audit log: koor.rt02 membaca log kupon RT01 harus 403"
http GET "/distributions/${COUPON_1}/logs" "${KOOR02_TOKEN}"
assert_status 403 "GET logs lintas wilayah ditolak"
PASSED_STAGES+=("Tahap 3 — Alur Transaksi & Audit Log")

# ----------------------------------------------------------------------------
# TAHAP 4 — Verifikasi Konsistensi Kuota di PostgreSQL
# ----------------------------------------------------------------------------
stage "TAHAP 4 — VERIFIKASI KONSISTENSI KUOTA DI POSTGRESQL"

QUOTA_MISMATCH_SQL="
SELECT a.code || ' | allocated_packages=' || a.allocated_packages || ' | kupon_aktif=' || COALESCE(d.active_count, 0)
FROM animals a
LEFT JOIN (
    SELECT animal_id, COUNT(*) AS active_count
    FROM distributions
    WHERE status IN ('allocated', 'redeemed')
    GROUP BY animal_id
) d ON d.animal_id = a.id
WHERE a.allocated_packages <> COALESCE(d.active_count, 0)
ORDER BY a.code;"

MISMATCHES="$("${PSQL_BASE[@]}" -At -c "${QUOTA_MISMATCH_SQL}")"
if [[ -n "${MISMATCHES}" ]]; then
    printf '%s\n' "${MISMATCHES}" >&2
    fail "Inkonsistensi kuota: allocated_packages tidak sama dengan jumlah kupon 'allocated'/'redeemed'."
fi
passed "setiap animals.allocated_packages == COUNT(kupon allocated/redeemed)"

info ">>> ringkasan kuota per hewan"
"${PSQL_BASE[@]}" -At -F ' | ' -c "
SELECT a.code,
       a.status,
       a.allocated_packages || '/' || a.estimated_packages AS kuota,
       (SELECT COUNT(*) FROM distributions d WHERE d.animal_id = a.id AND d.status IN ('allocated', 'redeemed')) AS kupon_aktif
FROM animals a
ORDER BY a.code;" | while IFS= read -r row; do
    [[ -n "${row}" ]] && printf '    %s\n' "${row}"
done

NEGATIVE_QUOTA="$("${PSQL_BASE[@]}" -At -c "SELECT COUNT(*) FROM animals WHERE allocated_packages < 0 OR allocated_packages > estimated_packages")"
assert_eq 0 "${NEGATIVE_QUOTA}" "jumlah hewan dengan kuota tidak valid (negatif / melebihi estimasi)"
PASSED_STAGES+=("Tahap 4 — Konsistensi Kuota PostgreSQL")

# ----------------------------------------------------------------------------
# TAHAP 5 — Cleanup / Restore Baseline
# ----------------------------------------------------------------------------
stage "TAHAP 5 — CLEANUP / RESTORE BASELINE DEMO"

info ">>> memuat ulang ${SEED_FILE} agar ${DB_NAME} siap presentasi"
"${PSQL_BASE[@]}" -v ON_ERROR_STOP=1 -q -f "${SEED_FILE}" >/dev/null
NEEDS_RESTORE=0
passed "baseline demo dipulihkan"

assert_eq 4 "$("${PSQL_BASE[@]}" -At -c 'SELECT COUNT(*) FROM users')" "jumlah user baseline"
assert_eq 3 "$("${PSQL_BASE[@]}" -At -c 'SELECT COUNT(*) FROM animals')" "jumlah hewan baseline"
assert_eq 3 "$("${PSQL_BASE[@]}" -At -c 'SELECT COUNT(*) FROM distributions')" "jumlah kupon baseline"
assert_eq 2 "$("${PSQL_BASE[@]}" -At -c "SELECT allocated_packages FROM animals WHERE code = 'SAPI-DEMO-01'")" \
    "kuota baseline SAPI-DEMO-01"
assert_eq 0 "$("${PSQL_BASE[@]}" -At -c "
SELECT COUNT(*)
FROM animals a
LEFT JOIN (
    SELECT animal_id, COUNT(*) AS active_count
    FROM distributions
    WHERE status IN ('allocated', 'redeemed')
    GROUP BY animal_id
) d ON d.animal_id = a.id
WHERE a.allocated_packages <> COALESCE(d.active_count, 0)")" "inkonsistensi kuota setelah restore"
PASSED_STAGES+=("Tahap 5 — Cleanup / Restore Baseline")

# ----------------------------------------------------------------------------
# RINGKASAN
# ----------------------------------------------------------------------------
printf '\n%s\n' "${COLOR_GREEN}================================================================${COLOR_RESET}"
printf '%s\n' "${COLOR_GREEN}  RINGKASAN STATUS — SEMUA TAHAP PASS${COLOR_RESET}"
printf '%s\n' "${COLOR_GREEN}================================================================${COLOR_RESET}"
for passed_stage in "${PASSED_STAGES[@]}"; do
    printf '  %s[PASS]%s %s\n' "${COLOR_GREEN}" "${COLOR_RESET}" "${passed_stage}"
done
printf '\n'
ok "Selesai. Alur API end-to-end dan konsistensi kuota demo terverifikasi; database ${DB_NAME} kembali ke baseline."
