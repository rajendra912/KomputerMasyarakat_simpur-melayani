# Simpur Melayani — Sistem Informasi Pelayanan Administrasi Surat Desa Simpur (Go + SQLite)

Versi **layak uji (UAT-ready)** dari aplikasi **Simpur Melayani** untuk Pemerintah Desa Simpur, Kecamatan Belik, Kabupaten Pemalang, Jawa Tengah. Dibangun sebagai *monolith* **Go SSR (`html/template`)** dengan **SQLite pure-Go (`modernc.org/sqlite`)**, autentikasi **Argon2id**, manajemen sesi *server-side*, proteksi **CSRF**, kontrol akses berbasis peran (**RBAC**), serta **unggah/unduh dokumen nyata ke penyimpanan privat tervalidasi *magic bytes***.

> **Untuk rekan tim (*developer* / penguji):** Baca dokumentasi teknis lengkap, peta *debugging*, skema DB, diagram arsitektur, dan panduan *upgrade* fitur di **[`DOKUMENTASI_SISTEM.md`](./DOKUMENTASI_SISTEM.md)**.

---

## Ringkasan Improvisasi dari Prototipe HTML ke Sistem Layak Uji

| Aspek | Prototipe HTML (`localStorage`) | Sistem Go + SQLite (`simpur-melayani/`) |
|---|---|---|
| **Penyimpanan** | `localStorage` per browser | **SQLite 3** (*WAL mode*, *foreign keys*, *CHECK constraints*, transaksi atomik) |
| **Autentikasi** | Pergantian peran demo tanpa sandi | **Login & registrasi nyata** (hash **Argon2id**, *session token* SHA-256 di DB, cookie `HttpOnly` + `SameSite=Lax`) |
| **Otorisasi (RBAC)** | Pemisahan logis di *client* | **Middleware *server-side*** + verifikasi kepemilikan data & lampiran (`403 Forbidden`) |
| **Dokumen Persyaratan** | Hanya *metadata* simulasi | **Upload & download file nyata** ke folder privat `data/uploads/` (validasi ukuran, ekstensi, & ***magic bytes*** PDF/JPG/PNG) |
| **Keamanan Web** | *Escaping* JS manual | Auto-escape `html/template`, **CSP ketat** (`script-src 'self'`, `style-src 'self'`), **CSRF** (*Origin* + token per sesi), *rate limit* login/register, anti *path traversal*, anti *CSV formula injection* |
| **Privasi Lacak Tiket** | Hanya lewat akun demo | Tersedia `/lacak` publik dengan **minimisasi data UU PDP** (hanya nomor, jenis surat, status, & tanggal — tanpa nama/keperluan/dokumen) |
| **Deployment** | Buka file lokal | 1 binary statis (`//go:embed`) + **`Dockerfile`** multi-stage & **`docker-compose.yml`** + `/healthz` |

---

## Prasyarat & Cara Menjalankan

### 1. Menjalankan Secara Lokal (Tanpa Docker & Tanpa `gcc`)

Cukup membutuhkan **Go 1.24+** (diuji pada `go1.27.4 windows/amd64`):

```powershell
cd c:\Kuliah\Komas\simpur-melayani
go run ./cmd/server
```

Atau *build* menjadi satu binary Windows standalone:

```powershell
go build -o simpur-melayani.exe ./cmd/server
.\simpur-melayani.exe
```

Buka browser ke: **http://localhost:8080**

Database (`data/simpur.db`) dan 14 berkas PDF simulasi (`data/uploads/`) akan dibuat serta di-*seed* otomatis saat pertama kali dijalankan.

### 2. Menjalankan dengan Docker Compose

```powershell
cd c:\Kuliah\Komas\simpur-melayani
docker compose up --build -d
```

Data SQLite dan file unggahan disimpan pada *named volume* `simpur_data` (`/data`).

### 3. Konfigurasi Environment

Salin `.env.example` menjadi `.env` bila ingin mengubah pengaturan:

- `PORT` (default `8080`)
- `DB_PATH` (default `data/simpur.db`)
- `UPLOAD_DIR` (default `data/uploads`)
- `DEMO_MODE` (default `true` — tampilkan banner uji, tombol *quick-fill* di `/login`, dan tombol *Reset Data Awal* di `/admin`; ubah ke `false` untuk produksi)
- `SECURE_COOKIE` (default `false` untuk `http://localhost`; ubah ke `true` di belakang HTTPS *reverse proxy*)
- `SESSION_TTL_HOURS` (default `24`)
- `MAX_UPLOAD_MB` (default `5`)
- `TRUSTED_ORIGIN` (opsional, mis. `https://simpur.desa.id`)

---

## Akun Demo Pengujian (Saat `DEMO_MODE=true`)

Seluruh akun dan berkas awal merupakan **data simulasi** sesuai PRD Bab 19 (tidak mengandung NIK, alamat, atau dokumen asli warga):

| Peran | Email | Kata Sandi | Keterangan Data Awal |
|---|---|---|---|
| **Warga 01** | `warga1@simpur.demo` | `WargaDemo123!` | 4 pengajuan (`SM-2026-001` Selesai, `002` Siap Diambil, `003` Perlu Perbaikan, `004` Diajukan) |
| **Warga 02** | `warga2@simpur.demo` | `WargaDemo123!` | 2 pengajuan (`SM-2026-005` Diproses, `006` Terverifikasi) — untuk uji isolasi data `AC-14` |
| **Perangkat Desa** | `perangkat@simpur.demo` | `AdminDemo123!` | Akses dasbor, verifikasi berkas, kelola syarat (`FR-06`), ekspor CSV (`FR-42`), & reset data uji |

Warga baru juga dapat mendaftar sendiri di `/register` (peran selalu dikunci sebagai `resident` di server).

---

## Daftar Route Utama

| Route | Akses | Fungsi |
|---|---|---|
| `GET /` | Publik | **Screen 01** — Beranda & katalog 4 layanan surat (`SKU`, `SKTM`, `SKD`, `SPN`) |
| `GET /layanan/{code}` | Publik | Detail informasi & persyaratan surat tanpa login (`FR-05`) |
| `GET /lacak` | Publik | Pelacakan status tiket minimisasi data (UU PDP) |
| `GET/POST /login`, `/register`, `POST /logout` | Publik / Auth | Autentikasi Argon2id & sesi server-side |
| `GET/POST /pengajuan/{code}` | Warga | **Screen 02** — Formulir pengajuan dinamis + unggah file nyata |
| `GET/POST /pengajuan/{id}/edit` | Warga pemilik | Mode perbaikan & kirim ulang dengan nomor sama (`BR-05`, `BR-07`) |
| `GET /riwayat`, `GET /riwayat/{id}` | Warga pemilik | **Screen 03** — Riwayat, filter status, stepper, & timeline `StatusHistory` |
| `GET /lampiran/{id}` | Pemilik / Perangkat | Unduh berkas privat dengan cek kepemilikan & header `nosniff` |
| `GET /admin` | Perangkat Desa | **Screen 04** — Dasbor statistik dinamis, pencarian, & filter |
| `GET /admin/pengajuan/{id}` | Perangkat Desa | **Screen 05** — Detail, checklist berkas (`FR-36`), & pembaruan status ketat |
| `GET/POST /admin/layanan` | Perangkat Desa | Kelola deskripsi, kegunaan, persyaratan, & status aktif layanan (`FR-06`) |
| `GET /admin/export.csv` | Perangkat Desa | Ekspor rekap CSV hasil filter (`FR-42`, aman dari *formula injection*) |
| `GET /healthz` | Publik | *Healthcheck* JSON + ping SQLite |

---

## Struktur Proyek

```text
simpur-melayani/
├── cmd/server/main.go               # Entrypoint & graceful shutdown
├── internal/
│   ├── config/config.go             # Loader konfigurasi .env & environment
│   ├── domain/                      # Entitas PRD, state machine 6 status, validator form
│   ├── security/                    # Argon2id, token/CSV, rate limiter, magic-bytes upload
│   ├── storage/                     # SQLite pure-Go, migrasi SQL embed, seed PDF, repository
│   ├── service/                     # AuthService & AppService (transaksi + file privat)
│   └── web/                         # //go:embed templates & static, middleware, router, handlers
├── Dockerfile
├── docker-compose.yml
├── .env.example
└── README.md
```

---

## Menjalankan Pengujian Otomatis

```powershell
go vet ./...
go test -v ./...
```

Pengujian mencakup:
- **Unit test domain:** seluruh aturan transisi ketat 6 status (`BR-06`, `BR-08`, `BR-09`, `BR-11`) dan validasi form dinamis (`BR-02`).
- **Unit test keamanan:** hash & verifikasi Argon2id, validasi *magic bytes* (menolak HTML yang disamarkan menjadi `.pdf` dan *mismatch* ekstensi), blokir *path traversal* `SafeJoin`, *rate limiter*, dan sanitasi CSV.
- **Integration test HTTP end-to-end:** `/healthz` + *security headers*, akses publik `FR-05`, minimisasi data `/lacak`, blokir CSRF tanpa token (`403`), upload PDF asli vs palsu (`422`), *XSS auto-escape*, isolasi antar warga (`AC-14` -> `403` pada detail & lampiran), blokir perangkat desa mengajukan surat (`403`), siklus penuh `Diajukan` → `Perlu Perbaikan` → kirim ulang nomor sama → `Terverifikasi` → `Diproses` → `Siap Diambil` → `Selesai` (*read-only*), ekspor CSV, dan *empty state* warga baru (`AC-16`).

---

## Catatan Batasan & Tanggung Jawab

- Aplikasi ini **bukan** sistem terintegrasi Dukcapil dan tidak menerbitkan tanda tangan elektronik (TTE). Pengesahan dan penandatanganan surat tetap menjadi kewenangan Kepala Desa Simpur atau pihak yang mewakilinya.
- Sebelum digunakan untuk data warga nyata di produksi: set `DEMO_MODE=false`, `SECURE_COOKIE=true`, jalankan di belakang HTTPS (TLS), hapus/ganti kata sandi akun demo, dan terapkan pencadangan rutin folder `data/`.
