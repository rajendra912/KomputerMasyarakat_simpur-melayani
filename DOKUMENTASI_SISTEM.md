# Dokumentasi Teknis & Panduan Pengembangan — Simpur Melayani (Go + SQLite)

> **Tujuan dokumen ini:** Menjadi peta utama bagi anggota tim saat **memahami cara kerja sistem**, **melacak dan memperbaiki bug**, serta **memperluas atau meng-*upgrade* fitur** pada aplikasi **Simpur Melayani** versi Go layak uji (*UAT-ready*).
>
> Untuk panduan instalasi singkat dan daftar akun demo, lihat juga [`README.md`](./README.md).

---

## Daftar Isi

1. [Ringkasan Sistem & Evolusi Proyek](#1-ringkasan-sistem--evolusi-proyek)
2. [Stack Teknologi & Keputusan Arsitektur](#2-stack-teknologi--keputusan-arsitektur)
3. [Arsitektur Aplikasi & Alur Request](#3-arsitektur-aplikasi--alur-request)
4. [Peta Folder & Tanggung Jawab Setiap File](#4-peta-folder--tanggung-jawab-setiap-file)
5. [Siklus Status & Business Rules (State Machine)](#5-siklus-status--business-rules-state-machine)
6. [Skema Database Relasional (SQLite 3)](#6-skema-database-relasional-sqlite-3)
7. [Inventaris Endpoint (Route) & Matriks Hak Akses](#7-inventaris-endpoint-route--matriks-hak-akses)
8. [Mekanisme Keamanan & Privasi (UU PDP)](#8-mekanisme-keamanan--privasi-uu-pdp)
9. [Konfigurasi Environment](#9-konfigurasi-environment)
10. [Panduan Debugging & Troubleshooting Cepat](#10-panduan-debugging--troubleshooting-cepat)
11. [Panduan Memperluas / Meng-upgrade Sistem](#11-panduan-memperluas--meng-upgrade-sistem)
12. [Roadmap Improvisasi Lanjutan](#12-roadmap-improvisasi-lanjutan)
13. [Pengujian & Status Verifikasi](#13-pengujian--status-verifikasi)
14. [Aturan Kolaborasi Git & Kepatuhan](#14-aturan-kolaborasi-git--kepatuhan)

---

## 1. Ringkasan Sistem & Evolusi Proyek

**Simpur Melayani** adalah sistem informasi pelayanan administrasi persuratan berbasis web untuk **Pemerintah Desa Simpur, Kecamatan Belik, Kabupaten Pemalang, Jawa Tengah** (Mata Kuliah *Komputer dan Masyarakat*, S1 Teknik Informatika FMIPA UNNES).

### Evolusi Versi di Workspace

| Tahap | Lokasi / File | Karakteristik |
|---|---|---|
| **Prototipe v1** | HTML awal (7 Des 2026) | *Single-file* HTML/CSS/JS, tema biru navy, 4 status bebas lompat, data *in-memory*, tanpa autentikasi. |
| **Prototipe v2 (PRD)** | `../simpur_melayani_prototipe_pelayanan_administrasi_surat_desa_simpur.html` | *Single-file* HTML/CSS/JS, tema hijau `#166534`, 6 status ketat, `localStorage`, pengalih peran demo (tanpa server). |
| **Sistem Layak Uji (Saat Ini)** | **`simpur-melayani/` (Go + SQLite)** | *Backend* + SSR nyata dalam 1 *binary* Go, database SQLite persisten, login **Argon2id**, sesi *server-side*, CSRF, RBAC, upload/download file privat tervalidasi *magic bytes*, *automated tests*, dan Docker. |

### Batasan Kewenangan & Inklusivitas
- Sistem **tidak menggantikan** kewenangan Pemerintah Desa Simpur. Pencetakan, pengesahan, dan penandatanganan surat fisik tetap dilakukan oleh **Kepala Desa** atau pihak yang mewakilinya.
- Layanan daring bersifat **pendamping**, bukan pengganti layanan tatap muka di Balai Desa.
- Tidak terintegrasi dengan Dukcapil, verifikasi NIK otomatis, tanda tangan elektronik (TTE), pembayaran, maupun WhatsApp API (*Out of Scope* sesuai `PRD_Simpur_Melayani.md` Bab 4.2).

---

## 2. Stack Teknologi & Keputusan Arsitektur

| Layer | Pilihan | Alasan Teknis |
|---|---|---|
| **Bahasa & Runtime** | Go (`go 1.27.4`, kompatibel `1.24+`) | Performa tinggi, *type-safe*, *deployment* 1 file *binary* mandiri. |
| **HTTP Router** | `net/http` *standard library* (`http.ServeMux`) | Mendukung *method + path parameter* (`GET /layanan/{code}`) secara native sejak Go 1.22 tanpa dependensi pihak ketiga. |
| **Database** | SQLite 3 via `modernc.org/sqlite v1.64.0` | **Pure-Go (tanpa CGO / tanpa `gcc`)**, cocok untuk Windows & build `CGO_ENABLED=0` Alpine Linux, 1 file DB (`data/simpur.db`). |
| **Template & UI** | `html/template` SSR + CSS kustom + Vanilla JS | *Auto-escaping* HTML terhadap XSS, *zero* CDN JS eksternal sehingga CSP ketat `script-src 'self'` berjalan penuh bahkan saat *offline*. |
| **Aset & Migrasi** | `//go:embed` | Template HTML, `app.css`, `app.js`, dan file migrasi SQL dibungkus langsung ke dalam *binary*. |
| **Password Hashing** | `golang.org/x/crypto v0.60.0` (`argon2.IDKey`) | Standar modern OWASP & PRD Bab 14.2 (`Argon2id`, bukan MD5/SHA biasa). |
| **Container** | Multi-stage `Dockerfile` + `docker-compose.yml` | Image Alpine ringan, berjalan sebagai non-root (`appuser`), volume persisten `/data`, dan `HEALTHCHECK /healthz`. |

> **Catatan tentang dependensi:** Hanya ada **2 dependensi langsung** di [`go.mod`](./go.mod): `golang.org/x/crypto` dan `modernc.org/sqlite`. Ini sengaja dijaga minimal agar mudah diaudit, cepat di-*build*, dan minim risiko *breaking change*.

---

## 3. Arsitektur Aplikasi & Alur Request

Aplikasi menerapkan **4 lapisan terpisah** (*clean layered monolith*, PRD Bab 15.2):
1. **Presentation / Web Layer (`internal/web`)** — HTTP routing, middleware keamanan, parsing form/multipart, rendering `html/template`.
2. **Application / Service Layer (`internal/service`)** — orkestrasi alur bisnis, RBAC level domain, koordinasi simpan/hapus file disk dengan transaksi DB.
3. **Domain Layer (`internal/domain`)** — struct entitas, sentinel errors, *state machine* 6 status (`AllowedTransitions`), validator form dinamis.
4. **Data / Storage Layer (`internal/storage`)** — koneksi SQLite, *embedded migrations*, *seed data* + generator PDF contoh, query SQL terparameter.

```mermaid
flowchart LR
    U["Browser Pengguna"] --> R["recoverMiddleware"]
    R --> L["loggingMiddleware"]
    L --> SH["securityHeadersMiddleware (CSP, DENY, nosniff)"]
    SH --> AC["authAndCSRFMiddleware (Cookie -> DB Session + CSRF)"]
    AC --> MUX["http.ServeMux + RBAC Guard"]
    MUX --> H["HTTP Handler (handlers_*.go)"]
    H --> SVC["Service Layer (auth_service / app_service)"]
    SVC --> DOM["Domain Layer (lifecycle & validators)"]
    SVC --> SEC["Security Layer (Argon2id, magic bytes, SafeJoin)"]
    SVC --> REPO["Repository (SQL terparameter)"]
    REPO --> DB[("SQLite data/simpur.db")]
    SVC --> FS[("Folder Privat data/uploads/")]
```

### Pola Interaksi Web
- **PRG (*Post / Redirect / Get*):** Semua aksi mutasi (`POST`) yang berhasil membalas `303 See Other` + *flash message* satu kali baca melalui cookie `simpur_flash`, sehingga menekan *refresh* browser tidak mengirim ulang formulir.
- **Konfirmasi & Anti *Double-Submit*:** Form dengan atribut `data-confirm` ditangani oleh [`static/app.js`](./internal/web/static/app.js) lewat modal konfirmasi aksesibel lalu menonaktifkan tombol `submit` selama pengiriman.

---

## 4. Peta Folder & Tanggung Jawab Setiap File

```text
simpur-melayani/
├── cmd/server/
│   └── main.go                      # Entrypoint: load config, OpenSQLite, EnsureSeed, purge session ticker (1 jam), HTTP server & graceful shutdown
├── internal/
│   ├── config/
│   │   └── config.go                # Membaca .env (tanpa menimpa OS env) & env vars dengan nilai default aman
│   ├── domain/
│   │   ├── models.go                # Entitas User, Session, LetterType, Application, Attachment, StatusHistory, Stats, PublicTicketStatus, sentinel errors
│   │   ├── lifecycle.go             # AllowedTransitions, ValidateTransition (BR-06/08/09/11), BuildStepper, ValidateDynamicForm (BR-02)
│   │   └── lifecycle_test.go        # Unit test state machine & validasi form dinamis
│   ├── security/
│   │   ├── password.go              # Argon2id HashPassword & VerifyPassword (format PHC, constant-time)
│   │   ├── token.go                 # RandomHex, RandomBase64URL, HashToken (SHA-256), ConstantTimeEqual, EscapeCSVCell
│   │   ├── ratelimit.go             # Sliding-window rate limiter per IP (thread-safe + auto-sweep)
│   │   ├── upload.go                # ValidateUpload (size, ext, magic bytes PDF/JPG/PNG), SanitizeFilename, SafeJoin
│   │   └── security_test.go         # Unit test Argon2id, upload spoofing, path traversal, rate limit, CSV escape
│   ├── storage/
│   │   ├── migrations/
│   │   │   └── 001_init.sql         # Skema awal 7 tabel relasional + CHECK constraints + index
│   │   ├── sqlite.go                # OpenSQLite (WAL, FK, busy_timeout, MaxOpenConns=1) + embedded migration runner
│   │   ├── seed.go                  # EnsureSeed, ResetDemoData, DefaultDemoAccounts, defaultLetterTypes, buildSamplePDF
│   │   └── repository.go            # Query SQL terparameter & transaksi atomik (CreateApplicationTx, ResubmitApplicationTx, TransitionStatusTx)
│   ├── service/
│   │   ├── auth_service.go          # RegisterResident (paksa role resident), Login (dummy timing guard), Authenticate, Logout
│   │   └── app_service.go           # CreateApplication, ResubmitApplication, TransitionStatus, AuthorizeAttachmentDownload, UpdateLetterType, ResetDemoData
│   └── web/
│       ├── assets.go                # //go:embed templates/*.html static/*
│       ├── middleware.go            # recover, logging, security headers/CSP, session+CSRF, flash cookie, requireAuth/Resident/Officer
│       ├── router.go                # Registrasi route, kompilasi template + FuncMap, helper render & renderError
│       ├── handlers_public.go       # /healthz, /, /layanan/{code}, /lacak, /login, /register, /logout
│       ├── handlers_resident.go     # /pengajuan/{code}, /pengajuan/{id}/edit, /riwayat, /riwayat/{id}, /lampiran/{id}
│       ├── handlers_admin.go        # /admin, /admin/pengajuan/{id}, /status, /verifikasi, /admin/layanan, /admin/export.csv, /admin/demo/reset
│       ├── integration_test.go      # End-to-end HTTP test (in-process ResponseRecorder + cookiejar + SQLite nyata)
│       ├── static/
│       │   ├── app.css              # Design system PRD (#166534), warna 6 status, responsif >= 360px, utility classes (bebas inline style)
│       │   └── app.js               # Quick-fill demo, toggle sandi, pre-check file client, modal konfirmasi, switcher jenis surat
│       └── templates/
│           ├── layout.html          # Shell utama: demo banner, navbar adaptif peran, flash alert, footer, modal konfirmasi
│           ├── home.html            # Screen 01 — Beranda & katalog 4 layanan
│           ├── service_detail.html  # Detail persyaratan surat publik (FR-05)
│           ├── track_public.html    # Lacak tiket publik (minimisasi data UU PDP)
│           ├── login.html           # Halaman login + quick-fill demo (saat DEMO_MODE=true)
│           ├── register.html        # Registrasi akun warga baru
│           ├── application_form.html# Screen 02 — Formulir pengajuan baru & mode perbaikan
│           ├── tracking.html        # Screen 03 — Riwayat, pencarian, & filter status milik warga
│           ├── tracking_detail.html # Detail pengajuan warga, stepper, unduh berkas, & timeline audit
│           ├── admin_dashboard.html # Screen 04 — Dasbor perangkat desa, sidebar, 7 kartu statistik, tabel
│           ├── admin_verify.html    # Screen 05 — Detail, checklist berkas, tombol aksi status dinamis, & audit log
│           ├── admin_services.html  # Form kelola deskripsi/persyaratan/status aktif tiap layanan (FR-06)
│           └── error.html           # Halaman error ramah (400/403/404/413/500)
├── Dockerfile                       # Multi-stage Alpine build (CGO_ENABLED=0, non-root user)
├── docker-compose.yml               # Orchestration + volume persisten simpur_data:/data
├── .env.example                     # Template environment variables
├── .gitignore                       # Mengabaikan data/, *.db*, .env, *.exe, coverage
├── go.mod / go.sum                  # Definisi modul & checksum dependensi
├── README.md                        # Panduan cepat menjalankan & akun demo
└── DOKUMENTASI_SISTEM.md            # Dokumen ini
```

---

## 5. Siklus Status & Business Rules (State Machine)

Sumber kebenaran tunggal (*single source of truth*): [`internal/domain/lifecycle.go`](./internal/domain/lifecycle.go) dan `CHECK` constraint pada [`001_init.sql`](./internal/storage/migrations/001_init.sql).

```mermaid
flowchart TD
    A["Warga mengisi formulir & unggah berkas"] --> B["Diajukan"]
    B -->|"Perangkat desa (wajib catatan - BR-06)"| C["Perlu Perbaikan"]
    C -->|"Warga perbaiki & kirim ulang (nomor sama - BR-07)"| B
    B -->|"Perangkat desa"| D["Terverifikasi"]
    D -->|"Perangkat desa"| E["Diproses"]
    E -->|"Perangkat desa (wajib centang TTD resmi - BR-09)"| F["Siap Diambil"]
    F -->|"Perangkat desa"| G["Selesai (Read-Only - BR-11)"]
```

### Tabel Transisi Sah (`AllowedTransitions`)

| Status Awal | Status Tujuan | Pelaku Sah | Syarat Khusus |
|---|---|---|---|
| `Diajukan` | `Perlu Perbaikan` | `village_officer` | **Catatan perbaikan wajib diisi** (`BR-06`, maks. 1.000 karakter) |
| `Diajukan` | `Terverifikasi` | `village_officer` | Catatan opsional; otomatis mengosongkan `correction_note` |
| `Perlu Perbaikan` | `Diajukan` | `resident` (pemilik) | **Nomor pengajuan tetap sama** (`BR-07`); `verified` berkas di-reset ke `0` |
| `Terverifikasi` | `Diproses` | `village_officer` | Catatan opsional |
| `Diproses` | `Siap Diambil` | `village_officer` | **Checkbox `signed_confirmed=1` wajib** (`BR-09`) |
| `Siap Diambil` | `Selesai` | `village_officer` | Mengisi `completed_at`; status terkunci permanen (`BR-11`) |

> **Semua transisi lain ditolak di server** (`domain.ErrInvalidTransition`), meskipun pengguna memanipulasi parameter `POST` secara langsung (`AC-12`).

### Warna Badge Status (`app.css`, PRD Bab 16.4)
- `Diajukan` → `.st-diajukan` (Biru `#1D4ED8`)
- `Perlu Perbaikan` → `.st-perbaikan` (Oranye `#C2410C`)
- `Terverifikasi` → `.st-terverifikasi` (Teal `#0F766E`)
- `Diproses` → `.st-diproses` (Ungu `#7E22CE`)
- `Siap Diambil` → `.st-siap` (Hijau `#166534`)
- `Selesai` → `.st-selesai` (Abu-abu `#475569`)

---

## 6. Skema Database Relasional (SQLite 3)

Didefinisikan di [`internal/storage/migrations/001_init.sql`](./internal/storage/migrations/001_init.sql) dengan `PRAGMA foreign_keys = ON`, `journal_mode = WAL`, `busy_timeout = 5000`, `synchronous = NORMAL`, dan `SetMaxOpenConns(1)`.

```mermaid
erDiagram
    users ||--o{ sessions : "memiliki"
    users ||--o{ applications : "mengajukan"
    users ||--o{ status_history : "mengubah"
    letter_types ||--o{ applications : "digunakan_oleh"
    applications ||--o{ attachments : "memiliki"
    applications ||--o{ status_history : "mencatat"

    users {
        TEXT id PK
        TEXT email UK
        TEXT full_name
        TEXT password_hash
        TEXT role
        TEXT area_note
        INTEGER is_demo
        TEXT created_at
    }
    sessions {
        TEXT id PK
        TEXT token_hash UK
        TEXT user_id FK
        TEXT csrf_token
        TEXT expires_at
        TEXT created_at
    }
    letter_types {
        TEXT id PK
        TEXT code UK
        TEXT name
        TEXT priority
        TEXT requirements_json
        TEXT form_fields_json
        TEXT attachment_slots_json
        INTEGER is_active
        INTEGER sort_order
        TEXT updated_at
    }
    applications {
        TEXT id PK
        TEXT application_number UK
        TEXT user_id FK
        TEXT letter_type_id FK
        TEXT form_data_json
        TEXT applicant_name
        TEXT purpose
        TEXT status
        TEXT correction_note
        TEXT submitted_at
        TEXT updated_at
        TEXT completed_at
    }
    attachments {
        TEXT id PK
        TEXT application_id FK
        TEXT slot_key
        TEXT requirement_name
        TEXT file_name
        TEXT stored_name UK
        TEXT file_type
        INTEGER file_size
        INTEGER verified
        TEXT uploaded_at
    }
    status_history {
        TEXT id PK
        TEXT application_id FK
        TEXT previous_status
        TEXT new_status
        TEXT changed_by FK
        TEXT note
        TEXT created_at
    }
```

### Tabel Tambahan
- **`app_sequences (seq_key PK, last_value)`** — counter monotonik per tahun (mis. `SM-2026` → `SM-2026-007`) di dalam transaksi `CreateApplicationTx` untuk menjamin `BR-01` (nomor selalu unik walau suatu saat ada fitur hapus).
- **`schema_migrations (version PK, applied_at)`** — mencatat file SQL migrasi yang sudah dijalankan agar migrasi berjalan **idempoten**.

### Format Waktu
- Semua timestamp disimpan di SQLite dalam format **UTC RFC3339** (`2026-12-08T03:12:00Z`).
- Saat dirender ke template HTML atau diekspor ke CSV, dikonversi ke **WIB (`UTC+7`)** melalui `wibTZ` di [`router.go`](./internal/web/router.go).

---

## 7. Inventaris Endpoint (Route) & Matriks Hak Akses

Terdaftar di [`internal/web/router.go`](./internal/web/router.go).

| Method & Path | Guard / Akses | Handler | File | Keterangan |
|---|---|---|---|---|
| `GET /static/*` | Publik | Embedded `FileServer` | `router.go` | Menyajikan `app.css`, `app.js` (`Cache-Control: max-age=3600`) |
| `GET /healthz` | Publik | `handleHealthz` | `handlers_public.go` | JSON `{"status":"ok"}` + `db.PingContext` |
| `GET /` | Publik | `handleHome` | `handlers_public.go` | **Screen 01** — Beranda & katalog layanan |
| `GET /layanan/{code}` | Publik | `handleServiceDetail` | `handlers_public.go` | Detail persyaratan surat tanpa login (`FR-05`) |
| `GET /lacak` | Publik | `handlePublicTrack` | `handlers_public.go` | Query `?nomor=SM-2026-001` (minimisasi data UU PDP) |
| `GET /login` | Publik | `handleLoginPage` | `handlers_public.go` | Form login + *quick-fill* demo (`DEMO_MODE=true`) |
| `POST /login` | Publik + CSRF + RateLimit | `handleLoginSubmit` | `handlers_public.go` | Verifikasi Argon2id, buat sesi DB |
| `GET /register` | Publik | `handleRegisterPage` | `handlers_public.go` | Form pendaftaran akun warga baru |
| `POST /register` | Publik + CSRF + RateLimit | `handleRegisterSubmit` | `handlers_public.go` | Buat akun warga (`role` dikunci `resident`) |
| `POST /logout` | CSRF | `handleLogout` | `handlers_public.go` | Hapus sesi dari DB & kosongkan cookie |
| `GET /pengajuan` | `requireResident` | inline redirect | `router.go` | Redirect `303` ke `/pengajuan/SKU` |
| `GET /pengajuan/{code}` | `requireResident` | `handleNewApplicationPage` | `handlers_resident.go` | **Screen 02** — Formulir pengajuan dinamis |
| `POST /pengajuan/{code}` | `requireResident` + CSRF | `handleNewApplicationSubmit` | `handlers_resident.go` | `multipart/form-data`, validasi *magic bytes* & simpan file |
| `GET /pengajuan/{id}/edit` | `requireResident` + Owner | `handleEditApplicationPage` | `handlers_resident.go` | Mode perbaikan (hanya jika `Perlu Perbaikan`) |
| `POST /pengajuan/{id}/edit` | `requireResident` + Owner + CSRF | `handleEditApplicationSubmit` | `handlers_resident.go` | `multipart/form-data`, file tak diganti dipertahankan, nomor tetap sama |
| `GET /riwayat` | `requireResident` | `handleResidentTracking` | `handlers_resident.go` | **Screen 03** — Daftar milik user (`?status=&q=`) |
| `GET /riwayat/{id}` | `requireResident` + Owner | `handleResidentDetail` | `handlers_resident.go` | Detail, stepper, lampiran, & timeline audit (`403` jika milik warga lain) |
| `GET /lampiran/{id}` | `requireAuth` + Owner/Officer | `handleDownloadAttachment` | `handlers_resident.go` | Unduh file privat (`Content-Disposition: attachment`, `nosniff`) |
| `GET /admin` | `requireOfficer` | `handleAdminDashboard` | `handlers_admin.go` | **Screen 04** — Dasbor statistik & tabel (`?status=&jenis=&q=`) |
| `GET /admin/pengajuan/{id}` | `requireOfficer` | `handleAdminVerifyPage` | `handlers_admin.go` | **Screen 05** — Verifikasi berkas & tombol aksi status dinamis |
| `POST /admin/pengajuan/{id}/status` | `requireOfficer` + CSRF | `handleAdminTransitionStatus` | `handlers_admin.go` | Transisi status ketat (`BR-06/08/09/11`) |
| `POST /admin/lampiran/{id}/verifikasi` | `requireOfficer` + CSRF | `handleAdminToggleAttachment` | `handlers_admin.go` | Toggle checklist dokumen `verified` (`FR-36`) |
| `GET /admin/layanan` | `requireOfficer` | `handleAdminServicesPage` | `handlers_admin.go` | Daftar form edit 4 jenis surat (`FR-06`) |
| `POST /admin/layanan/{id}` | `requireOfficer` + CSRF | `handleAdminServiceUpdate` | `handlers_admin.go` | Simpan deskripsi, kegunaan, petunjuk, syarat, & status aktif |
| `GET /admin/export.csv` | `requireOfficer` | `handleAdminExportCSV` | `handlers_admin.go` | Ekspor rekap CSV hasil filter + UTF-8 BOM (`FR-42`) |
| `POST /admin/demo/reset` | `requireOfficer` + CSRF | `handleAdminDemoReset` | `handlers_admin.go` | Reset ke 6 seed data (hanya aktif saat `DEMO_MODE=true`) |

---

## 8. Mekanisme Keamanan & Privasi (UU PDP)

1. **Hash Kata Sandi Argon2id** (`internal/security/password.go`):
   - Parameter: `m=32768 KiB (32 MiB)`, `t=2`, `p=2`, `keyLen=32`, `saltLen=16` (format PHC `$argon2id$v=19$...`).
   - Saat login dengan email tak terdaftar, server tetap menjalankan `VerifyPassword` terhadap `dummyHash` (`auth_service.go`) agar waktu respons seragam.
2. **Sesi Server-Side** (`auth_service.go` & `middleware.go`):
   - Cookie `simpur_session` berisi token acak 32 byte (`base64url`); database **hanya menyimpan hash SHA-256**-nya.
   - Atribut cookie: `HttpOnly=true`, `SameSite=Lax`, `Secure` mengikuti `SECURE_COOKIE`.
   - Sesi kedaluwarsa dibersihkan saat startup dan tiap 1 jam via goroutine di `main.go`.
3. **Proteksi CSRF Berlapis** (`middleware.go`):
   - Pemeriksaan `Sec-Fetch-Site` (menolak `cross-site`) dan `Origin` vs `r.Host` (atau `TRUSTED_ORIGIN` di belakang *reverse proxy*).
   - Validasi *constant-time* field `_csrf` (atau header `X-CSRF-Token`): memakai `sessions.csrf_token` untuk pengguna login, dan *double-submit cookie* `simpur_csrf` untuk tamu (`/login`, `/register`).
4. **CSP Ketat & Security Headers** (`middleware.go`):
   - `Content-Security-Policy`: `default-src 'self'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; form-action 'self'; base-uri 'self'; frame-ancestors 'none'`
   - **Penting untuk tim:** Karena `script-src` dan `style-src` **tidak memakai `'unsafe-inline'`**, **jangan** menulis atribut `style="..."` atau `onclick="..."` di dalam template HTML!
   - Dilengkapi `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy`, `Permissions-Policy`, dan `Strict-Transport-Security` (saat `SECURE_COOKIE=true`).
5. **Upload File Aman** (`upload.go` & `app_service.go`):
   - Batas body multipart `4 * maxUploadBytes + 1 MiB` (~21 MiB default) via `http.MaxBytesReader`; batas per file `MAX_UPLOAD_MB` (default 5 MB).
   - Validasi *magic bytes* (`%PDF-`, JPEG `FF D8 FF`, PNG `89 50 4E 47 0D 0A 1A 0A`) dan **kecocokan ekstensi dengan isi sebenarnya**.
   - File disimpan di `data/uploads/` (tidak di-*serve* secara statis) dengan nama hex acak 32 karakter; *rollback* otomatis menghapus file dari disk jika transaksi SQLite gagal, dan menghapus file lama setelah `ResubmitApplication` sukses.
   - `SafeJoin` menjamin path hasil resolusi tetap di dalam `uploadDir` (anti *path traversal*).
6. **Rate Limiting** (`ratelimit.go`):
   - Maksimal **10 percobaan per 15 menit per IP** terpisah untuk `login:<ip>` dan `reg:<ip>`. Direset saat login berhasil.
7. **SQL Injection, XSS, & CSV Injection**:
   - 100% query SQL memakai *placeholder* `?`; pencarian `LIKE` meng-*escape* wildcard `\`, `%`, dan `_`.
   - Seluruh tampilan HTML di-render `html/template` (*context-aware auto-escaping*).
   - `EscapeCSVCell` memberi prefiks `'` untuk sel yang diawali `=`, `+`, `-`, `@`, atau `\t`.
8. **Minimisasi Data UU PDP (`/lacak`)**:
   - `GetPublicTicketStatus` hanya mengembalikan `PublicTicketStatus` (nomor, kode/nama surat, status, keterangan umum, tanggal) — **tanpa** nama pemohon, email, alamat, keperluan, catatan, atau lampiran.

---

## 9. Konfigurasi Environment

Dikelola oleh [`internal/config/config.go`](./internal/config/config.go). Salin [`.env.example`](./.env.example) menjadi `.env` untuk kustomisasi lokal (OS environment tetap memprioritaskan nilai di atas `.env`).

| Variabel | Default | Keterangan |
|---|---|---|
| `PORT` | `8080` | Port HTTP jika `ADDR` tidak diisi |
| `ADDR` | `:<PORT>` | Alamat *bind* lengkap (opsional, mis. `127.0.0.1:8080`) |
| `DB_PATH` | `data/simpur.db` | Lokasi file database SQLite |
| `UPLOAD_DIR` | `data/uploads` | Lokasi folder penyimpanan file unggahan privat |
| `DEMO_MODE` | `true` | `true`: tampilkan banner uji, *quick-fill* login, & tombol *Reset Data Awal*. **Wajib `false` di produksi.** |
| `SECURE_COOKIE` | `false` | Set `true` jika berjalan di belakang HTTPS (*Nginx/Caddy/Traefik/Dokploy*) |
| `SESSION_TTL_HOURS` | `24` | Masa berlaku sesi login (jam) |
| `MAX_UPLOAD_MB` | `5` | Batas ukuran per file unggahan (1–25 MB) |
| `TRUSTED_ORIGIN` | *(kosong)* | Origin publik saat di belakang *reverse proxy*, mis. `https://simpur.desa.id` |

---

## 10. Panduan Debugging & Troubleshooting Cepat

Gunakan tabel ini untuk langsung menuju file sumber saat menemukan masalah:

| Gejala / Bug | Penyebab Paling Mungkin | File & Fungsi yang Dicek |
|---|---|---|
| **`403 Permintaan Ditolak (CSRF)`** saat deploy di balik reverse proxy | Header `Origin` publik (`https://domain`) berbeda dengan `r.Host` internal | Set env `TRUSTED_ORIGIN=https://domain` → cek `isSameOrigin` di `internal/web/middleware.go` |
| **`403 Token Keamanan Kedaluwarsa`** saat submit form | Form HTML baru lupa `<input type="hidden" name="_csrf" value="{{ .CSRFToken }}" />` atau cookie `simpur_csrf` kedaluwarsa | Template form terkait & `authAndCSRFMiddleware` di `internal/web/middleware.go` |
| **`413 Ukuran Berkas Terlalu Besar`** | Total upload multipart melebihi `4 * MaxUploadBytes + 1 MiB` | `authAndCSRFMiddleware` di `internal/web/middleware.go` & `MAX_UPLOAD_MB` |
| **`422` saat upload file `.pdf` / `.jpg` / `.png`** | Isi *magic bytes* tidak cocok dengan ekstensi (mis. file WebP/HEIC/HTML di-*rename* jadi `.jpg`/`.pdf`) | `ValidateUpload` & `sniffAllowedMagic` di `internal/security/upload.go` |
| **Gaya CSS atau JS tidak berjalan di browser (error CSP di Console)** | Ada atribut *inline* `style="..."` atau `onclick="..."` di template baru | Pindahkan ke `static/app.css` / `static/app.js`; cek CSP di `securityHeadersMiddleware` (`middleware.go`) |
| **Status pengajuan tidak bisa diubah** | Melanggar urutan `AllowedTransitions`, catatan kosong saat `Perlu Perbaikan`, `signed_confirmed` tidak tercentang saat `Siap Diambil`, atau status sudah `Selesai` | `ValidateTransition` di `internal/domain/lifecycle.go` & `handleAdminTransitionStatus` (`handlers_admin.go`) |
| **Warga bisa/gagal mengakses `/riwayat/{id}` atau `/lampiran/{id}`** | Pengecekan `app.UserID != user.ID` dan `user.IsOfficer()` | `GetApplicationDetail` & `AuthorizeAttachmentDownload` di `internal/service/app_service.go` |
| **Lampiran `404` padahal data ada di DB** | File di folder `data/uploads/` terhapus/terpindah atau `UPLOAD_DIR` berubah | Cek `config.go` (`UPLOAD_DIR`) & `AuthorizeAttachmentDownload` (`app_service.go`). Jika di mode uji, klik **Reset Data Awal** di `/admin`. |
| **Perubahan template/CSS tidak muncul setelah edit** | Lupa *restart* / *rebuild* karena aset di-embed lewat `//go:embed` | Jalankan ulang `go run ./cmd/server` atau `go build` |
| **`go test` gagal dengan error `connectex` / socket** | Ada test baru yang memakai `httptest.NewServer` di lingkungan sandbox ketat | Gunakan pola `inProcessTransport` (`httptest.ResponseRecorder`) seperti di `internal/web/integration_test.go` |
| **Login selalu `429 Terlalu banyak percobaan`** | Terkena *rate limit* 10x/15 menit untuk IP tersebut | Cek `authLimit` di `internal/web/router.go`; *restart* server lokal mereset limiter *in-memory* |
| **Perlu ulang database bersih dari awal** | Data uji lokal berantakan atau sedang menguji perubahan `001_init.sql` | Hentikan server, hapus folder `data/`, lalu jalankan ulang server (`EnsureSeed` otomatis membuat ulang) |

---

## 11. Panduan Memperluas / Meng-upgrade Sistem

### A. Menambah Jenis Layanan Surat Baru (mis. Surat Pengantar SKCK)
1. Tambahkan item `domain.LetterType` baru di fungsi `defaultLetterTypes()` pada [`internal/storage/seed.go`](./internal/storage/seed.go) (tentukan `ID`, `Code`, `Name`, `Priority`, `Requirements`, `FormFields`, `AttachmentSlots`, `SortOrder`).
2. Jika database sudah berjalan (bukan DB baru), buat file migrasi baru `internal/storage/migrations/002_add_skck.sql` dengan `INSERT OR IGNORE INTO letter_types ...` agar *existing database* ikut terbarui tanpa hapus data.
3. Jalankan ulang aplikasi — formulir dinamis (`/pengajuan/SKCK`), halaman detail (`/layanan/SKCK`), validasi backend, dan halaman `/admin/layanan` akan bekerja otomatis tanpa mengubah handler!

### B. Menambah Kolom atau Slot Lampiran pada Jenis Surat
- Edit `FormFields` (tipe yang didukung: `text`, `textarea`, `select`, `number`) atau `AttachmentSlots` pada `defaultLetterTypes()` di [`seed.go`](./internal/storage/seed.go) (atau via migrasi SQL update kolom JSON).
- Jika ingin menambah **tipe input baru** (mis. `date` atau `tel`):
  1. Tambahkan aturan validasinya di `ValidateDynamicForm` (`internal/domain/lifecycle.go`).
  2. Tambahkan cabang `{{ else if eq .Type "date" }}` di [`internal/web/templates/application_form.html`](./internal/web/templates/application_form.html).

### C. Menambah Migrasi Database Baru
1. Buat file baru di `internal/storage/migrations/` dengan awalan angka berurutan, misalnya `002_add_notifications.sql`.
2. Karena `sqlite.go` memakai `//go:embed migrations/*.sql` dan mengurutkan nama file secara alfabetis, migrasi baru otomatis dijalankan sekali dan dicatat di tabel `schema_migrations` saat server *start*.
3. **Jangan mengubah `001_init.sql`** jika database sudah dipakai bersama di produksi/staging; selalu tambah file migrasi baru.

### D. Menambah Halaman / Route SSR Baru
1. Buat file template baru di `internal/web/templates/nama_halaman.html` yang mendefinisikan `{{ define "content" }} ... {{ end }}` (tanpa inline `style=` / `onclick=`).
2. Daftarkan nama file template tersebut ke slice `pages` di `parseTemplates()` (`internal/web/router.go`).
3. Tambahkan fungsi handler di `handlers_public.go` / `handlers_resident.go` / `handlers_admin.go`.
4. Daftarkan route di `NewServer()` (`internal/web/router.go`) beserta *guard* RBAC yang sesuai (`requireAuth`, `requireResident`, atau `requireOfficer`).
5. Setiap form `POST` **wajib** menyertakan `<input type="hidden" name="_csrf" value="{{ .CSRFToken }}" />`.
6. Tambahkan skenario uji di `internal/web/integration_test.go`.

### E. Mengubah Aturan Status (`State Machine`)
1. Perbarui konstanta & `AllStatuses` di `internal/domain/models.go`.
2. Perbarui `AllowedTransitions`, `ValidateTransition`, `StatusDescription`, `StatusCSSClass`, dan `BuildStepper` di `internal/domain/lifecycle.go`.
3. Tambahkan migrasi SQL untuk memperbarui `CHECK (status IN (...))` pada `applications` dan `status_history`.
4. Tambahkan kelas warna badge di `internal/web/static/app.css` dan panel tombol di `admin_verify.html`.
5. Perbarui `internal/domain/lifecycle_test.go`.

### F. Migrasi ke PostgreSQL (Jika Skala Membesar)
- Lapisan `domain`, `security`, `service`, dan `web` **tidak bergantung langsung** pada driver SQLite.
- Langkah migrasi: definisikan *interface* repository di `service`, ganti *placeholder* `?` menjadi `$1, $2, ...`, sesuaikan DDL SQL (mis. `TIMESTAMPTZ`, `BOOLEAN`, `pgx/v5`), dan tambahkan service `postgres` di `docker-compose.yml`.
- Untuk skala 1 desa (~5.817 penduduk, puluhan–ratusan surat/bulan), **SQLite WAL sudah sangat memadai dan hemat biaya hosting**.

---

## 12. Roadmap Improvisasi Lanjutan

Fitur potensial untuk *sprint* berikutnya (tidak masuk cakupan MVP awal):

1. **Cetak Bukti Pengajuan & Draf Surat PDF** — tanda terima tiket untuk warga dan draf surat resmi berkop Desa Simpur (siap dicetak & ditandatangani fisik Kepala Desa).
2. **Manajemen Akun Perangkat Desa & Ganti Kata Sandi** — halaman profil ubah sandi, tambah/nonaktifkan operator desa oleh admin utama.
3. **Retensi & Penghapusan Berkas Otomatis (UU PDP)** — *background job* menghapus lampiran digital secara berkala (mis. 30–90 hari setelah status `Selesai`) sambil mempertahankan metadata arsip & log audit.
4. **Otomasi Backup SQLite** — perintah/jadwal `VACUUM INTO` harian untuk mencadangkan `simpur.db` dan folder `uploads/`.
5. **Notifikasi Status** — notifikasi *in-app* atau integrasi email/WhatsApp (jika desa menyetujui biaya layanan).
6. **Autentikasi 2FA (TOTP)** untuk akun perangkat desa sesuai rencana keamanan di Proposal Bab 4.2.
7. **Live Partial Swap (HTMX / `fetch`)** untuk pencarian/filter tabel dasbor tanpa muat ulang penuh.
8. **Ekstrak `X-Forwarded-For` tepercaya** pada `clientIP()` (`middleware.go`) jika dijalankan di balik *reverse proxy* agar *rate limiter* membaca IP asli klien, bukan IP proxy. *(Perhatian: hanya percayai header tersebut jika berasal dari proxy internal tepercaya!)*

---

## 13. Pengujian & Status Verifikasi

Jalankan seluruh pengujian sebelum *commit* atau *push*:

```powershell
cd simpur-melayani
go vet ./...
go test -v -count=1 ./...
go build -trimpath -ldflags="-s -w" -o simpur-melayani.exe ./cmd/server
```

### Yang Sudah Terverifikasi Otomatis
- `go vet ./...` — 0 *warning*.
- `internal/domain` (`lifecycle_test.go`): seluruh 6 transisi sah, tolak catatan kosong (`BR-06`/`AC-05`), tolak tanpa konfirmasi TTD (`BR-09`), tolak lompat tahap (`BR-08`/`AC-12`), `Selesai` *immutable* (`BR-11`/`AC-18`), validasi form dinamis (`BR-02`).
- `internal/security` (`security_test.go`): hash/verify Argon2id, *magic bytes* PDF/PNG, tolak HTML disamarkan jadi `.pdf`, tolak *mismatch* ekstensi, tolak *oversize*, blokir *path traversal* `SafeJoin`, *rate limiter*, sanitasi CSV.
- `internal/web` (`integration_test.go`): `/healthz` + *security headers*, akses publik `FR-05`, minimisasi data `/lacak`, blokir CSRF (`403`), upload PDF palsu (`422`) vs asli (`303`), *XSS auto-escape*, isolasi lintas warga (`AC-14` → `403` detail & lampiran), blokir admin mengajukan surat (`403`), siklus penuh `Diajukan` → `Perlu Perbaikan` → kirim ulang nomor sama → `Terverifikasi` → `Diproses` → `Siap Diambil` → `Selesai`, ekspor CSV (`FR-42`), registrasi warga memaksa role `resident` + *empty state* (`AC-16`).
- Audit CSP template: `0` atribut *inline* `style=` / `on*=`; sintaks `static/app.js` lulus `node --check`.

### Perlu Diuji Manual oleh Tim (UAT)
- Tampilan visual & responsivitas di browser nyata pada lebar **Desktop (1280 px)**, **Tablet (768 px)**, dan **Mobile (360 px)** (`AC-15`).
- Pengujian unggah & unduh file `.jpg` dan `.png` asli dari browser.
- Pengujian `docker compose up --build -d` dan persistensi volume `simpur_data` setelah *restart container*.
- Pengujian mode produksi (`DEMO_MODE=false`, `SECURE_COOKIE=true`) di balik HTTPS sebelum dipakai di lapangan.

---

## 14. Aturan Kolaborasi Git & Kepatuhan

- **Jangan pernah commit:** `data/` (`simpur.db*`, file unggahan), `.env`, atau *binary* hasil *build* (`simpur-melayani.exe`). Semuanya sudah tercantum di [`.gitignore`](./.gitignore).
- **Jangan pernah memakai data pribadi warga sungguhan** (NIK asli, KK, foto KTP, alamat detail, wajah warga) di kode, *seed data*, screenshot, maupun isu GitHub.
- **Konvensi *branch* yang disarankan:**
  - `main` — selalu stabil dan lulus `go test ./...`.
  - `feat/<nama-fitur>` — pengembangan fitur baru (mis. `feat/cetak-pdf-sku`).
  - `fix/<nama-bug>` — perbaikan bug (mis. `fix/filter-status-mobile`).
- **Checklist sebelum Pull Request:**
  - [ ] `go vet ./...` dan `go test -count=1 ./...` lulus.
  - [ ] Tidak ada atribut *inline* `style=` / `onclick=` di template HTML.
  - [ ] Setiap form `POST` baru memiliki `_csrf` hidden input dan guard RBAC.
  - [ ] Tidak ada data sensitif/kredensial/file `data/` yang ikut ter-*stage*.
  - [ ] Perbarui `DOKUMENTASI_SISTEM.md` ini jika menambah route, tabel, env var, atau mengubah arsitektur.
