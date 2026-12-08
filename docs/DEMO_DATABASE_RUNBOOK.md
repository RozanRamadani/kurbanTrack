# Runbook Database Demo & Automated Testing — KurbanTrack Backend

Dokumen ini adalah panduan operasional untuk menyiapkan **database demo** (`kurbantrack_demo`), menjalankan backend, melakukan demo alur distribusi, dan menjalankan **seluruh pengujian otomatis** dari awal sampai akhir dengan satu perintah.

Acuan aturan teknis tetap [AGENTS.md](../AGENTS.md), sedangkan alur kontribusi & quality gate ada di [CONTRIBUTING.md](../CONTRIBUTING.md).

> [!IMPORTANT]
> Script demo melakukan `TRUNCATE` + seed pada database **demo**. Jangan pernah mengarahkan `DB_NAME` ke database selain `kurbantrack_demo` saat menjalankan script demo, dan jangan pernah mengarahkan test database integration ke database non-`_test`.

---

## 1. Ringkasan Alur

| Urutan | Aktivitas | Perintah |
| :---: | :--- | :--- |
| 1 | Siapkan `.env` demo | `cp .env.example .env` lalu sesuaikan |
| 2 | Siapkan database demo + skema + data baseline | lihat [Bagian 4](#4-menyiapkan-database-demo) |
| 3 | Jalankan backend | `go run .` |
| 4 | Uji kode, migrasi, dan logika database | `./scripts/test_db_and_code.sh` |
| 5 | Uji API end-to-end & konsistensi kuota demo | `./scripts/test_demo_e2e.sh` |

---

## 2. Prasyarat

- **Go** sesuai [go.mod](../go.mod).
- **PostgreSQL Server** 14+ yang aktif di `DB_HOST:DB_PORT` (PostgreSQL 16 direkomendasikan).
- **psql Client** 14+; gunakan versi client yang sama atau lebih baru daripada server bila memungkinkan.
- Tool CLI: `psql`, `pg_isready`, `curl`, `jq`.

Seed demo menggunakan pernyataan SQL PostgreSQL standar dan diuji pada PostgreSQL/psql 14. CI menjalankan migrasi serta seed terhadap PostgreSQL 14 untuk menjaga kompatibilitas minimum tersebut.
- Dua database terpisah:
  - `kurbantrack_demo` — dipakai backend untuk demo/presentasi.
  - `kurbantrack_test` — **hanya** untuk integration test (test ini melakukan `DROP SCHEMA` dan `TRUNCATE`, sehingga nama database **wajib** berakhiran `_test`).

---

## 3. Konfigurasi Environment

Buat `.env` dari template, lalu sesuaikan nilainya:

```bash
cp .env.example .env
```

Variabel yang dibaca backend ([config/env.go](../config/env.go)) dan script:

| Variabel | Contoh (demo) | Keterangan |
| :--- | :--- | :--- |
| `APP_PORT` | `8080` | Port HTTP backend; script E2E memakai nilai ini untuk `GET /health` dan `/api/v1` |
| `APP_ENV` | `development` | `production` mewajibkan `JWT_SECRET` kuat (≥ 32 byte, bukan placeholder) |
| `DB_HOST` | `127.0.0.1` | Host PostgreSQL |
| `DB_PORT` | `5432` | Port PostgreSQL |
| `DB_USER` | `student_task` | User database |
| `DB_PASSWORD` | `task123` | Password database (jangan di-commit) |
| `DB_NAME` | `kurbantrack_demo` | **Wajib** `kurbantrack_demo` untuk script demo |
| `DB_SSLMODE` | `disable` | Mode SSL koneksi |
| `JWT_SECRET` | *(string acak)* | Wajib diisi; jangan di-commit dan jangan pernah ditampilkan di log/response |

> [!NOTE]
> `scripts/test_demo_e2e.sh` hanya memuat variabel `APP_PORT` dan `DB_*` dari `.env` (tanpa mengeksekusi seluruh isi file). Variabel environment yang sudah di-export di shell Anda tetap diutamakan.

---

## 4. Menyiapkan Database Demo

```bash
# 1) Buat database demo (sekali saja)
createdb -h 127.0.0.1 -U student_task kurbantrack_demo

# 2) Terapkan skema (idempoten: CREATE TABLE IF NOT EXISTS)
psql -h 127.0.0.1 -U student_task -d kurbantrack_demo -v ON_ERROR_STOP=1 \
  -f migrations/001_init_schema.sql

# 3) Muat baseline demo (TRUNCATE + data demo)
psql -h 127.0.0.1 -U student_task -d kurbantrack_demo -v ON_ERROR_STOP=1 \
  -f scripts/seed_demo.sql
```

Script `scripts/test_demo_e2e.sh` melakukan langkah (2) otomatis bila skema belum ada, dan selalu memuat ulang langkah (3) sebelum serta sesudah pengujian.

### Menjalankan backend

```bash
go run .
# atau setelah build
go build -o kurbantrack . && ./kurbantrack
```

Verifikasi cepat:

```bash
curl -s http://127.0.0.1:8080/health
# {"success":true,"message":"Service is healthy","data":{"database":"connected","server":"healthy"}}
```

---

## 5. Akun & Data Baseline Demo

Seluruh akun demo memakai password yang sama: **`password123`**.

| Email | Role | `region_rt` |
| :--- | :--- | :--- |
| `admin@kurbantrack.id` | `admin` | – |
| `koor.rt01@kurbantrack.id` | `koordinator_wilayah` | `RT01` |
| `koor.rt02@kurbantrack.id` | `koordinator_wilayah` | `RT02` |
| `panitia.rt01@kurbantrack.id` | `panitia_distribusi` | `RT01` |

Hewan baseline:

| Code | Spesies | Status | `allocated_packages` / `estimated_packages` |
| :--- | :--- | :--- | :--- |
| `SAPI-DEMO-01` | sapi | `slaughtered` | `2` / `10` |
| `KAMBING-DEMO-01` | kambing | `slaughtered` | `0` / `5` |
| `SAPI-DEMO-02` | sapi | `registered` | `0` / `8` |

Kupon baseline: 1 `allocated`, 1 `redeemed`, 1 `cancelled` (semua untuk `SAPI-DEMO-01`, wilayah `RT01`), dengan 5 baris audit di `distribution_logs`.

---

## 6. Alur Demo Manual (Opsional)

```bash
API=http://127.0.0.1:8080/api/v1
TOKEN=$(curl -s -X POST $API/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"koor.rt01@kurbantrack.id","password":"password123"}' | jq -r '.data.token')

# Alokasi kupon (koordinator RT01, hewan slaughtered)
curl -s -X POST $API/distributions -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"animal_id":1,"recipient_nik":"3578010101900001","recipient_name":"Ahmad Fauzi","recipient_rt":"RT01"}' | jq
```

Poin yang perlu ditegaskan saat presentasi:

- NIK penerima **selalu tersamarkan** pada response (`357801******0001`).
- Koordinator hanya dapat mengalokasikan untuk `region_rt` miliknya (lintas wilayah → `403`).
- Alokasi pada hewan non-`slaughtered` → `400`; kuota habis / status kupon tidak valid → `409`.
- Setiap perubahan status tercatat otomatis di `distribution_logs`.

---

## 7. Urutan Eksekusi Automated Testing Scripts

Kedua script executable (`chmod +x`) dirancang berurutan dari yang paling ringan ke paling berat, dan **tidak menulis apa pun ke `migrations/`**.

```bash
# Urutan wajib: kode & database dulu, baru API end-to-end
./scripts/test_db_and_code.sh && ./scripts/test_demo_e2e.sh
```

### 7.1 `scripts/test_db_and_code.sh` — Kode, Migrasi & Database

Tidak membutuhkan backend yang berjalan. Prasyarat: Go toolchain, `git`, PostgreSQL aktif (Tahap 3).

| Tahap | Isi | Kriteria lulus |
| :---: | :--- | :--- |
| 1 | Static & hygiene: `bash -n` untuk kedua script, `gofmt -l .`, `go vet ./...`, `git diff --check` | Sintaks Bash valid, `gofmt` tidak mengeluarkan file, vet bersih, diff bersih |
| 2 | Unit & HTTP handler test tanpa DB: `TEST_DATABASE_URL="" go test -race -count=1 ./...` | Seluruh unit/mock service/handler test lulus dengan race detector; integration test otomatis di-skip |
| 3 | Integration & concurrency PostgreSQL: `go test -v -race -count=1 -run TestDistributionRepository_Integration ./app/repository/...` dan `go test -v -race -count=3 -run TestDistributionRepository_Concurrency ./app/repository/...` | Migrasi fresh + audit log lulus; konkurensi konsisten 3× berturut-turut |
| 4 | Compilation check: `go build -o /tmp/kurbantrack_test_bin .` lalu hapus binary | Build sukses dan `/tmp` bersih |

Konfigurasi database test:

```bash
# Default bila TEST_DATABASE_URL belum diset:
export TEST_DATABASE_URL="postgres://student_task:task123@127.0.0.1:5432/kurbantrack_test?sslmode=disable"
```

> [!WARNING]
> Script menolak berjalan bila nama database pada `TEST_DATABASE_URL` tidak berakhiran `_test` (aturan yang sama ditegakkan test di [distribution_repository_integration_test.go](../app/repository/distribution_repository_integration_test.go)), karena test melakukan `DROP SCHEMA public CASCADE` dan `TRUNCATE`.

Jika database test belum ada:

```bash
createdb -h 127.0.0.1 -U student_task kurbantrack_test
```

### 7.2 `scripts/test_demo_e2e.sh` — End-to-End API & Kuota Demo

Prasyarat: backend **sudah berjalan** (`go run .`) dengan `.env` menunjuk ke `kurbantrack_demo`, serta `curl`, `jq`, dan `psql` tersedia.

| Tahap | Isi | Kriteria lulus |
| :---: | :--- | :--- |
| 1 | Environment & reset baseline: `pg_isready`, cek koneksi DB, pastikan skema ada (auto-apply migrasi bila perlu), muat `scripts/seed_demo.sql`, cek `GET /health` | Health `200` dan `data.database == "connected"` |
| 2 | Autentikasi & RBAC: login 4 akun demo; uji koordinator RT02 mengalokasi penerima RT01 (403), panitia mengalokasi/membatalkan kupon (403) | Semua login `200` dan seluruh pelanggaran role/wilayah `403` |
| 3 | Alur transaksi: verifikasi kuota awal `SAPI-DEMO-01 = 2`; tolak alokasi pada `SAPI-DEMO-02` (`registered`, 400); buat 2 kupon RT01; redeem (double redeem 409); cancel (kuota kembali atomik); redeem kupon cancelled 409; audit log `allocated → redeemed` dan `allocated → cancelled` | Semua status HTTP dan urutan log sesuai |
| 4 | Konsistensi kuota PostgreSQL: setiap baris `animals.allocated_packages` == `COUNT(distributions WHERE status IN ('allocated','redeemed'))`; tidak ada kuota negatif/melebihi estimasi | 0 baris inkonsisten |
| 5 | Cleanup / restore baseline: muat ulang `scripts/seed_demo.sql`; verifikasi 4 user, 3 hewan, 3 kupon, kuota `SAPI-DEMO-01 = 2` | Database demo kembali ke kondisi presentasi |

Catatan keamanan script E2E:

- Script **menolak** berjalan bila `DB_NAME` bukan `kurbantrack_demo` (karena melakukan `TRUNCATE` + seed).
- Bila pengujian gagal sebelum Tahap 5, trap `EXIT` otomatis memulihkan baseline demo, sehingga database tidak tertinggal dalam kondisi setengah terpakai.
- Password demo dapat dioverride tanpa mengubah seed: `DEMO_PASSWORD=password123 ./scripts/test_demo_e2e.sh`.

### 7.3 Interpretasi Hasil

- Setiap tahap mencetak baris `[PASS] ...`; ringkasan akhir mencetak seluruh tahap dengan status `[PASS]`.
- Exit code `0` = seluruh tahap lulus. Exit code non-zero = berhenti pada tahap pertama yang gagal, dengan pesan `[FAIL]` beserta body response/baris data penyebab.

| Gejala | Penyebab umum | Solusi |
| :--- | :--- | :--- |
| `gofmt` menemukan file | Kode belum diformat | `gofmt -w .` lalu jalankan ulang |
| Tahap 2 gagal | Ada perubahan yang merusak unit test / data race | Perbaiki test/kode; jangan menonaktifkan race detector |
| `Tidak dapat terhubung ke database test` | PostgreSQL mati atau DB `_test` belum dibuat | `pg_isready`, lalu `createdb ... kurbantrack_test` |
| `nama database test wajib berakhiran '_test'` | `TEST_DATABASE_URL` menunjuk DB aplikasi/demo | Arahkan ke database khusus test |
| `Backend belum menyala di .../health` | Server belum dijalankan / `APP_PORT` berbeda | `go run .` lalu ulangi; pastikan `APP_PORT` sama |
| `DB_NAME=... bukan 'kurbantrack_demo'` | `.env` menunjuk DB lain | Perbaiki `.env`; jangan paksa script ke DB non-demo |
| `Inkonsistensi kuota` di Tahap 4 | Ada operasi manual langsung ke DB | Muat ulang `scripts/seed_demo.sql`, lalu ulangi skenario lewat API |

---

## 8. Verifikasi Konsistensi Kuota Manual

Query yang dipakai Tahap 4 (aman dijalankan kapan saja terhadap database demo):

```sql
SELECT a.code,
       a.allocated_packages,
       COALESCE(d.active_count, 0) AS kupon_aktif
FROM animals a
LEFT JOIN (
    SELECT animal_id, COUNT(*) AS active_count
    FROM distributions
    WHERE status IN ('allocated', 'redeemed')
    GROUP BY animal_id
) d ON d.animal_id = a.id
WHERE a.allocated_packages <> COALESCE(d.active_count, 0)
ORDER BY a.code;
```

Hasil kosong berarti konsisten. Kupon `cancelled` tidak dihitung karena kuotanya sudah dikembalikan secara atomik.

---

## 9. Checklist Sebelum Presentasi

- [ ] `.env` menunjuk `kurbantrack_demo`, `JWT_SECRET` terisi dan tidak di-commit.
- [ ] `./scripts/test_db_and_code.sh` hijau.
- [ ] Backend berjalan dan `GET /health` mengembalikan `database: connected`.
- [ ] `./scripts/test_demo_e2e.sh` hijau (baseline otomatis dipulihkan di Tahap 5).
- [ ] Akun demo `password123` dapat login dan data baseline sesuai [Bagian 5](#5-akun--data-baseline-demo).
- [ ] `git status -s` bersih dan `git diff --check` tidak mengeluarkan output.
