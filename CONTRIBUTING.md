# Panduan Kontribusi & Git Workflow — KurbanTrack Backend

Dokumen ini menjadi panduan praktis bagi seluruh anggota tim KurbanTrack (termasuk Git Master) agar proses pengembangan, kolaborasi Git, pengujian, dan integrasi ke `main` berjalan konsisten, aman, dan sesuai dengan [AGENTS.md](./AGENTS.md).

> [!IMPORTANT]
> Seluruh kontributor wajib membaca dan mematuhi aturan arsitektur, batasan package, keamanan, dan standar kode Go di [AGENTS.md](./AGENTS.md). Apabila ada perbedaan atau kebutuhan di luar panduan, diskusikan dan minta persetujuan Git Master serta tim sebelum mengubah kode.

---

## 1. Prasyarat Kontribusi & Persiapan Repository

### A. Perangkat Lunak yang Dibutuhkan
- **Go**: Versi sesuai [go.mod](./go.mod) (`go 1.26.5`).
- **PostgreSQL**: Versi 14+ (direkomendasikan 16 atau 18) untuk pengujian database lokal bila diperlukan.
- **Git**: Terpasang dan terkonfigurasi dengan identitas author yang jelas (`user.name` dan `user.email`).

### B. Persiapan Repository Lokal
1. Clone repository dan masuk ke direktori proyek:
   ```bash
   git clone https://github.com/RozanRamadani/kurbanTrack.git
   cd kurbanTrack
   ```
2. Unduh dependensi modul Go:
   ```bash
   go mod download
   go mod verify
   ```
3. Siapkan file environment lokal dari template [.env.example](./.env.example):
   ```bash
   cp .env.example .env
   ```
   Sesuaikan nilai `DB_*` dan `JWT_SECRET` untuk kebutuhan lokal Anda. **Jangan pernah melakukan commit terhadap file `.env`** atau menuliskan kredensial secara langsung (*hardcode*) di dalam kode sumber.
4. **Line Ending (`LF`) untuk File Go**:
   Repository ini menegakkan line ending `LF` untuk seluruh file `*.go` melalui [.gitattributes](./.gitattributes). Pastikan editor/IDE Anda menyimpan file Go dengan format `LF` agar pemeriksaan `gofmt` di lokal dan CI tetap konsisten.

### C. Kepatuhan Arsitektur Clean Architecture (Modul 4)
Setiap kontribusi wajib menjaga batas dependensi dan struktur package Modul 4 yang ditetapkan di [AGENTS.md](./AGENTS.md):
- **Struktur direktori utama**: package Go `app/model`, `app/repository`, `app/service`, `config`, `database`, `helper`, `middleware`, dan `route`, serta direktori migrasi database `migrations`.
- **Dilarang keras**: Membuat package, folder, file, atau struct bernama `controller`, `handler`, `domain`, `usecase`, atau `delivery`.
- Jangan mengimpor `fiber` di `app/repository`, jangan mengeksekusi query SQL di `app/service`, dan jangan menaruh business logic di `route/` atau `main.go`.

---

## 2. Workflow Sinkronisasi `main` & Pembuatan Branch

Setiap anggota tim, **termasuk Git Master**, wajib bekerja pada branch terpisah dan selalu memulai pekerjaan dari `main` terbaru.

```bash
# 1. Pastikan working tree saat ini bersih
git status

# 2. Ambil update terbaru dari remote
git fetch origin

# 3. Pindah ke branch main lokal dan sinkronkan secara fast-forward
git checkout main
git merge --ff-only origin/main

# 4. Buat feature/fix/docs/chore branch baru dari main terbaru
git checkout -b <prefix>/<nama-fitur-singkat>
```

> [!NOTE]
> Gunakan `git merge --ff-only origin/main` saat memperbarui `main` lokal agar riwayat lokal tidak menyimpang. Jika branch kerja Anda yang sedang berjalan tertinggal dari `main`, sinkronkan menggunakan `git merge origin/main` (dengan merge commit), bukan `rebase`.

---

## 3. Konvensi Penamaan Branch

Gunakan huruf kecil (*lowercase*) dengan pemisah tanda hubung (`-`) serta prefix yang sesuai jenis pekerjaan:

| Prefix | Tujuan | Contoh di KurbanTrack |
| :--- | :--- | :--- |
| `feat/` | Penambahan fitur atau endpoint baru | `feat/animal-service`, `feat/distribution-service`, `feat/distribution-audit-log` |
| `fix/` | Perbaikan bug, keamanan, atau reliabilitas | `fix/fail-fast-db-startup`, `fix/missing-animal-record` |
| `docs/` | Penambahan atau pembaruan dokumentasi | `docs/contributing-workflow`, `docs/project-documentation` |
| `chore/` | Konfigurasi CI, tooling, dependensi, atau housekeeping | `chore/ci-quality-gate-hardening`, `chore/gofmt-normalization` |
| `test/` | Penambahan atau perbaikan cakupan pengujian | `test/distribution-integration` |

---

## 4. Conventional Commits

Seluruh pesan commit wajib mengikuti format **Conventional Commits**:

```text
<type>(<scope>): <deskripsi singkat dalam bentuk imperatif>
```

### Tipe yang Umum Digunakan
- `feat`: Penambahan fungsionalitas atau behavior baru.
- `fix`: Perbaikan bug atau celah validasi/keamanan.
- `test`: Penambahan atau perbaikan unit/integration/HTTP test.
- `docs`: Perubahan dokumentasi (`README.md`, `CONTRIBUTING.md`, `AGENTS.md`).
- `ci`: Perubahan pada workflow GitHub Actions (`.github/workflows/`).
- `chore`: Pemeliharaan build, konfigurasi, dependensi, atau `.gitattributes`.
- `refactor`: Penataan internal kode tanpa mengubah perilaku eksternal.

### Contoh Commit yang Relevan untuk KurbanTrack
```text
feat(distribution): implement atomic coupon allocation service
feat(distribution): enforce region_rt scoping and NIK masking
fix(main): enforce fail-fast PostgreSQL startup and safe error logging
test(database): add unit tests for fail-fast connection, cleanup, and error sanitization
docs(contributing): add team contribution and git workflow guide
ci(github): enforce go vet and race detector in CI workflow
chore(git): enforce LF line endings for Go files
```

---

## 5. Prinsip Micro-Commits

Pecah pekerjaan menjadi **micro-commits** yang kecil, fokus, dan memiliki makna logis yang jelas:
- **Satu perubahan logis per commit**: misalnya memisahkan perubahan layer `model`, `repository`, `service`, `route`, dan `test` bila masing-masing berdiri sebagai unit logis yang utuh.
- **Harus bermakna dan dapat dikompilasi**: jangan memecah satu baris perubahan kecil secara paksa hanya demi menambah jumlah commit (**dilarang membuat commit kosong atau artifisial**).
- **Jangan mencampur perubahan yang tidak berkaitan**: perbaikan bug di modul lain atau pemformatan file yang tidak disentuh harus berada di branch/commit terpisah.
- Setiap commit harus mempermudah reviewer membaca diff dan memudahkan `git revert` secara aman apabila diperlukan.

---

## 6. Proses Push & Pembuatan Pull Request

1. Pastikan seluruh commit di branch lokal sudah rapi dan diverifikasi (`git status` bersih).
2. Push branch fitur ke `origin`:
   ```bash
   git push -u origin <nama-branch>
   ```
3. Buka Pull Request di GitHub dengan:
   - **Base branch**: `main`
   - **Compare branch**: `<nama-branch>`
   - **Title**: Gunakan format Conventional Commits yang merangkum tujuan PR.
   - **Description**: Cantumkan ringkasan perubahan (*Summary*), daftar pengujian & quality gate yang benar-benar sudah dijalankan (*Testing / Quality Gates*), serta catatan batasan (*Notes*, misalnya jika live PostgreSQL test di-skip karena `TEST_DATABASE_URL` tidak disetel).

---

## 7. Checklist Sebelum Mengajukan Pull Request

Sebelum membuka atau menandai PR siap direview, pastikan seluruh poin berikut terpenuhi (selaras dengan pipeline di [.github/workflows/go-ci.yml](./.github/workflows/go-ci.yml)):

- [ ] **Branch terbarui**: Branch sudah disinkronkan dengan `origin/main` terbaru.
- [ ] **Dependency valid**: `go mod verify` berhasil tanpa error.
- [ ] **Formatting bersih**: `gofmt -l .` menghasilkan output kosong (jalankan `gofmt -w <file>` jika perlu).
- [ ] **Analisis statis lolos**: `go vet ./...` lolos tanpa peringatan.
- [ ] **Pengujian & Race Detector lolos**:
  - Di Linux / macOS / CI (`ubuntu-latest`):
    ```bash
    CGO_ENABLED=1 go test -race -count=1 ./...
    ```
  - Di Windows lokal tanpa compiler GCC (`CGO_ENABLED=0`), jalankan minimal:
    ```bash
    go test -count=1 ./...
    ```
    lalu pastikan workflow **Go CI** di GitHub Actions (`ubuntu-latest` dengan `CGO_ENABLED=1`) lolos menjalankan `go test -race -v -count=1 ./...`.
- [ ] **Kompilasi lolos**: `go build ./...` berhasil tanpa error.
- [ ] **Kebersihan diff**: Pastikan tidak ada *trailing whitespace* atau *conflict marker* baik pada perubahan yang sudah di-commit maupun yang belum di-commit:
  ```bash
  git diff origin/main...HEAD --check
  git diff --check
  ```
  Perintah pertama memeriksa seluruh perubahan pada branch terhadap `main`, sedangkan perintah kedua memeriksa perubahan lokal yang belum di-commit.
- [ ] **Keamanan terjaga**: Tidak ada file `.env`, `JWT_SECRET`, kredensial DB, SQL concatenation, registrasi publik sebagai `admin`, atau kebocoran NIK lengkap ke role non-admin.
- [ ] **Kejujuran laporan**: Jangan mengklaim test lolos apabila belum benar-benar dijalankan. Jika ada test yang dilewati (misalnya live DB test tanpa `TEST_DATABASE_URL`), nyatakan alasannya dengan jelas di deskripsi PR.

---

## 8. Tanggung Jawab Reviewer & Git Master

### Kontributor
- Memastikan kode mengikuti Clean Architecture Modul 4 dan seluruh aturan bisnis di [AGENTS.md](./AGENTS.md).
- Menjalankan checklist pra-PR dan menuliskan ringkasan perubahan serta hasil tes secara jujur.
- Menindaklanjuti seluruh catatan *Request Changes* hingga disetujui.

### Reviewer
- Memeriksa kesesuaian scope terhadap roadmap yang disetujui dan [AGENTS.md](./AGENTS.md).
- Memastikan keamanan (parameterized SQL, JWT, RBAC, region scoping, NIK masking, sanitasi log) dan ketepatan transaksi database.
- Memverifikasi kecukupan unit/integration test dan tidak adanya perubahan di luar scope PR.

### Git Master
- Bertanggung jawab atas review final, penyelesaian konflik integrasi antar-branch, dan eksekusi merge PR ke `main`.
- Memastikan seluruh status check CI (`Build & Test`) dan quality gate terpenuhi sebelum PR di-merge.
- Mengoordinasikan urutan merge antar-anggota agar branch lain tetap selaras dengan `main`.

---

## 9. Kebijakan Merge

Saat menggabungkan Pull Request ke `main`, repository KurbanTrack menerapkan aturan berikut:
- **WAJIB menggunakan**: **Create a merge commit**.
- **DILARANG**: **Squash and Merge**.
- **DILARANG**: **Rebase and Merge**.

Kebijakan ini menjaga rekam jejak micro-commit dan konteks sejarah pengembangan setiap branch secara utuh di repository.

---

## 10. Larangan Keras Git

Hal-hal berikut **dilarang keras** bagi seluruh kontributor maupun Git Master:
1. **Dilarang direct push ke `main`** — seluruh perubahan ke `main` wajib melalui Pull Request yang direview.
2. **Dilarang force push** (`git push --force` atau `--force-with-lease` ke branch bersama / `main`).
3. **Dilarang `git reset --hard`** — gunakan `git revert` jika perlu membatalkan commit yang sudah tercatat di branch bersama.
4. **Dilarang menimpa pekerjaan anggota tim lain** atau melakukan commit perubahan yang tidak berkaitan dengan tugas branch Anda.
5. **Dilarang melakukan commit file sensitif atau artifak lokal** (`.env`, `logs/*.log`, binary hasil kompilasi `.exe`).

---

## 11. Rekomendasi Pengaturan GitHub Branch Protection

> [!NOTE]
> Bagian ini **hanya berupa rekomendasi konfigurasi** bagi Git Master pada menu *GitHub Repository Settings -> Branches* untuk branch `main`, dan **bukan pernyataan bahwa pengaturan tersebut sudah aktif**. Status aktual proteksi branch harus diverifikasi langsung di pengaturan repository GitHub.

Rekomendasi aturan *Branch Protection* untuk branch `main`:
1. **Require a pull request before merging**:
   - Aktifkan kewajiban minimal 1 approval (dari Git Master / reviewer yang ditunjuk) sebelum PR dapat di-merge.
   - Aktifkan opsi *Dismiss stale pull request approvals when new commits are pushed*.
2. **Require status checks to pass before merging**:
   - Aktifkan *Require branches to be up to date before merging*.
   - Tandai job **`Build & Test`** dari workflow **`Go CI`** ([.github/workflows/go-ci.yml](./.github/workflows/go-ci.yml)) sebagai status check wajib.
3. **Batasi Metode Merge di Repository Settings -> General -> Pull Requests**:
   - Aktifkan **Allow merge commits**.
   - Nonaktifkan **Allow squash merging** dan **Allow rebase merging** agar selaras dengan kebijakan merge proyek.
4. **Proteksi Riwayat Branch `main`**:
   - Pastikan **Do not allow bypassing the above settings** dipertimbangkan sesuai kebijakan tim.
   - Tetap **nonaktifkan** *Allow force pushes* dan *Allow deletions* pada branch `main`.

---

Lihat juga [README.md](./README.md) untuk informasi gambaran umum proyek dan panduan menjalankan aplikasi secara lokal, serta [AGENTS.md](./AGENTS.md) sebagai acuan aturan teknis utama.
