# KurbanTrack Backend

REST API untuk pengelolaan hewan qurban dan distribusi paket daging. Backend dibangun dengan Go, Fiber v2, PostgreSQL, dan pendekatan Clean Architecture sesuai struktur praktikum.

## 1. Fitur

- **Autentikasi**: registrasi dan login menggunakan JWT.
- **Animals CRUD**: pengelolaan data hewan qurban.
- **Distribusi kupon**: alokasi, daftar distribusi, penebusan, dan pembatalan kupon.
- **RBAC**: pembatasan endpoint berdasarkan role.
- **Isolasi wilayah**: koordinator dan panitia hanya mengakses data sesuai `region_rt` pada JWT.
- **Perlindungan data**: NIK penerima disamarkan pada response distribusi.
- **Audit log**: riwayat perubahan status kupon tersimpan di `distribution_logs` dan dapat diakses melalui API.
- **Transaksi PostgreSQL**: alokasi, redeem, cancel, pembaruan kuota, dan pencatatan audit dilakukan secara atomik pada repository.

## 2. Tech Stack

| Komponen | Teknologi |
|---|---|
| Bahasa | Go 1.22+ |
| HTTP framework | Fiber v2 |
| Database | PostgreSQL 14+ (CI menggunakan PostgreSQL 16) |
| Driver / connection pool | pgx/v5 |
| Authentication | JWT HS256 |
| Password hashing | bcrypt |
| Arsitektur | Clean Architecture |

## 3. Struktur Proyek

```text
kurbanTrack/
├── app/
│   ├── model/          # Entity, DTO, dan konstanta
│   ├── repository/     # Interface dan implementasi akses PostgreSQL
│   └── service/        # Aturan bisnis dan HTTP-facing service
├── config/             # Konfigurasi Fiber, environment, dan logger
├── database/           # Koneksi dan lifecycle PostgreSQL
├── helper/             # Helper response, JWT, dan password
├── middleware/         # Authentication dan role middleware
├── migrations/         # SQL migration
├── route/              # Registrasi endpoint
├── .env.example
├── main.go
└── README.md
```

## 4. Prasyarat

- Go 1.22 atau lebih baru
- PostgreSQL 14 atau lebih baru
- Git

## 5. Instalasi

```bash
git clone <URL_REPOSITORY>
cd kurbanTrack
go mod download
```

Buat database PostgreSQL, misalnya:

```sql
CREATE DATABASE kurbantrack_db;
```

Salin konfigurasi contoh:

```bash
cp .env.example .env
```

Sesuaikan nilai konfigurasi lokal:

```env
APP_PORT=8080
APP_ENV=development

DB_HOST=localhost
DB_PORT=5432
DB_USER=postgres
DB_PASSWORD=your_postgres_password
DB_NAME=kurbantrack_db
DB_SSLMODE=disable

JWT_SECRET=replace_with_a_long_random_secret
```

Jangan commit file `.env` atau membagikan nilai `JWT_SECRET`.

## 6. Migrasi Database

Jalankan migration dari root repository:

```bash
psql -h localhost -p 5432 -U postgres -d kurbantrack_db -v ON_ERROR_STOP=1 -f migrations/001_init_schema.sql
```

Migration menyiapkan tabel utama:

- `users`: akun, role, dan wilayah pengguna.
- `animals`: data hewan dan kuota paket.
- `distributions`: data penerima dan status kupon.
- `distribution_logs`: catatan audit perubahan status distribusi.

## 7. Menjalankan Aplikasi

```bash
go run .
```

Aplikasi menggunakan `APP_PORT` (default dari konfigurasi: `8080`). Startup akan gagal jika konfigurasi JWT tidak valid atau koneksi/ping PostgreSQL gagal.

## 8. Role dan Otorisasi

| Role | Hak akses utama |
|---|---|
| `admin` | Mengelola hewan dan melihat seluruh data distribusi serta audit log |
| `koordinator_wilayah` | Membuat dan membatalkan alokasi; melihat data dan audit log pada wilayahnya |
| `panitia_distribusi` | Melihat distribusi dan menebus kupon pada wilayahnya |

Registrasi publik (`POST /api/v1/auth/register`) selalu menetapkan role `panitia_distribusi`. Role dengan hak lebih tinggi harus diberikan melalui proses provisioning akun yang tepercaya, bukan melalui payload registrasi publik.

Untuk endpoint distribusi non-admin, wilayah diambil dari claim `region_rt` pada JWT. Nilai wilayah pada request tidak dapat digunakan untuk memperluas akses pengguna.

## 9. API Endpoint

Base path: `/api/v1`

Semua endpoint selain health check dan auth memerlukan header:

```http
Authorization: Bearer <JWT>
```

### Health dan autentikasi

| Method | Endpoint | Akses | Keterangan |
|---|---|---|---|
| GET | `/health` | Publik | Memeriksa kesiapan aplikasi dan koneksi database |
| POST | `/api/v1/auth/register` | Publik | Registrasi akun role panitia |
| POST | `/api/v1/auth/login` | Publik | Login dan memperoleh JWT |

Contoh registrasi:

```json
{
  "name": "Panitia Masjid",
  "email": "panitia@example.com",
  "password": "password123"
}
```

Contoh login:

```json
{
  "email": "panitia@example.com",
  "password": "password123"
}
```

### Animals

| Method | Endpoint | Akses |
|---|---|---|
| POST | `/api/v1/animals` | Admin |
| GET | `/api/v1/animals` | Semua pengguna terautentikasi |
| GET | `/api/v1/animals/:id` | Semua pengguna terautentikasi |
| PUT | `/api/v1/animals/:id` | Admin |
| DELETE | `/api/v1/animals/:id` | Admin |

Ketentuan utama:
- Spesies yang didukung: `sapi`, `kambing`, dan `domba`.
- Bobot dan estimasi paket harus bernilai positif.
- Kode hewan harus unik.
- Data hewan tidak dapat dihapus jika masih memiliki alokasi aktif atau terhalang foreign key.

Contoh pendaftaran hewan:

```json
{
  "code": "SP-001",
  "species": "sapi",
  "sohibul_name": "Haji Ahmad",
  "weight_kg": 350.5,
  "estimated_packages": 100
}
```

### Distributions

| Method | Endpoint | Akses |
|---|---|---|
| POST | `/api/v1/distributions` | Koordinator wilayah |
| GET | `/api/v1/distributions` | Admin, koordinator, panitia |
| PATCH | `/api/v1/distributions/:code/redeem` | Panitia distribusi |
| PATCH | `/api/v1/distributions/:code/cancel` | Koordinator wilayah |
| GET | `/api/v1/distributions/:code/logs` | Admin, koordinator, panitia |

Contoh payload alokasi:

```json
{
  "animal_id": 1,
  "recipient_nik": "3578123456789012",
  "recipient_name": "Nama Penerima",
  "recipient_rt": "RT01"
}
```

`coordinator_id` ditentukan dari identitas JWT, bukan dipercaya dari request body. Alokasi hanya dapat dilakukan untuk hewan berstatus `slaughtered`, wilayah penerima harus sesuai wilayah koordinator, kuota diperiksa secara transaksional, dan NIK penerima harus unik.

Aturan status kupon:
- Kupon baru memiliki status `allocated`.
- Redeem hanya diperbolehkan dari status `allocated`.
- Cancel hanya diperbolehkan dari status `allocated` dan mengembalikan kuota hewan secara atomik.
- Setiap perubahan status dicatat di `distribution_logs` dalam transaksi yang sama.
- NIK disamarkan pada response distribusi; akses admin tetap mengikuti response contract aplikasi yang berlaku.

### Format Response

Response API menggunakan struktur JSON terstandar. Contoh bentuk sukses:

```json
{
  "success": true,
  "message": "Pesan deskriptif",
  "data": {},
  "error": null
}
```

Status HTTP mengikuti hasil operasi, misalnya `201` untuk pembuatan, `400` untuk input tidak valid, `401` untuk belum terautentikasi, `403` untuk akses yang ditolak, `404` untuk data yang tidak ditemukan, dan `409` untuk konflik aturan bisnis atau transisi status.

## 10. Pengujian dan Quality Gate

Jalankan pemeriksaan lokal:

```bash
go test ./...
go vet ./...
go build ./...
gofmt -l .
```

Repository integration tests PostgreSQL menggunakan environment variable `TEST_DATABASE_URL`. Contoh:

```bash
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/kurbantrack_test?sslmode=disable" go test -race -count=1 ./...
```

**Penting:** integration test akan mereset schema `public` dan membersihkan tabel pada database yang ditentukan. Karena itu, test suite menolak database yang namanya tidak berakhiran `_test`. Gunakan database khusus pengujian dan jangan arahkan `TEST_DATABASE_URL` ke database aplikasi atau database berisi data penting.

GitHub Actions menjalankan PostgreSQL 16 sebagai service, lalu memeriksa dependency, format Go, `go vet`, test dengan race detector, dan build.

Cakupan pengujian saat ini mencakup unit test service, HTTP route test dengan mock repository, serta repository integration test PostgreSQL untuk transaksi, audit log, dan skenario konkurensi. HTTP route tests menggunakan mock; bukan pengujian end-to-end yang menjalankan seluruh HTTP stack terhadap PostgreSQL.

## 11. Catatan Keamanan

- Jangan commit `.env`, password, token, atau secret.
- Gunakan `JWT_SECRET` yang kuat dan berbeda untuk tiap environment.
- Registrasi publik tidak dapat membuat akun admin atau koordinator.
- Akses distribusi dibatasi berdasarkan role dan claim wilayah.
- NIK penerima disamarkan pada response distribusi.
- Query database menggunakan parameter dan operasi multi-langkah penting memakai transaksi.

## 12. Konteks Proyek

Proyek ini dikembangkan untuk keperluan akademik Praktikum Pemrograman Backend Lanjut, Semester 5.
