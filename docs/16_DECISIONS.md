# 16. Catatan Keputusan Arsitektur (ADR)

Format: **Konteks → Keputusan → Konsekuensi**. Tambah ADR baru di bagian bawah dengan nomor berurutan. Jangan menghapus ADR lama; tandai `Digantikan oleh ADR-N` bila berubah.

---

## ADR-001: Tanpa Docker, runtime systemd
- **Konteks**: Target server kecil (≥ 1 GB) dan pemilik ingin sesedikit mungkin lapisan.
- **Keputusan**: App dijalankan sebagai service systemd dengan user terpisah dan sandbox; Caddy sebagai proxy.
- **Konsekuensi**: Hemat RAM dan sederhana, tetapi isolasi lebih lemah dibanding container; kompensasi lewat hardening unit (`08`, `10`). Dependensi sistem app (selain Node/Go) tidak tersedia; ditangani fase 2.

## ADR-002: Build di GitHub Actions, bukan di server
- **Konteks**: Build memakan CPU/RAM besar dan tidak boleh mengganggu app berjalan.
- **Keputusan**: Server hanya menerima artefak jadi.
- **Konsekuensi**: Server bisa kecil; butuh Actions aktif dan menit gratis cukup. Build tidak berjalan bila GitHub bermasalah.

## ADR-003: GitHub App + OIDC, bukan OAuth App/PAT/SSH key
- **Konteks**: Tujuan "sekali auth", tanpa secret di repo user.
- **Keputusan**: GitHub App untuk login, akses repo, commit workflow, webhook; OIDC untuk autentikasi upload.
- **Konsekuensi**: Tidak ada secret yang disimpan di repo user; wajib memverifikasi `job_workflow_ref` dan `repository_id`; izin App luas (Contents/Workflows RW) sehingga perlu penanganan private key yang ketat.

## ADR-004: Dua domain terpisah (dashboard dan apps)
- **Konteks**: Kode user berjalan di bawah domain platform.
- **Keputusan**: `DASHBOARD_DOMAIN` dan `APPS_DOMAIN` wajib berbeda, tidak saling induk.
- **Konsekuensi**: Isolasi origin/cookie; butuh dua domain dan wildcard TLS via DNS challenge.

## ADR-005: Dashboard Nuxt SPA yang di-embed ke binary Go
- **Konteks**: Pemilik memilih Nuxt; server tidak boleh membutuhkan Node di produksi.
- **Keputusan**: `ssr: false`, `nuxt generate`, aset di-embed via `go:embed`.
- **Konsekuensi**: Satu binary, same-origin (cookie sederhana, tanpa CORS); tidak ada SSR/SEO (tidak dibutuhkan); build web wajib sebelum build Go.

## ADR-006: MariaDB sebagai database
- **Konteks**: Pilihan pemilik; sebelumnya dipertimbangkan SQLite.
- **Keputusan**: MariaDB 10.11+ lewat unix socket, dituning hemat RAM, `skip-networking`.
- **Konsekuensi**: Tambahan ±100 MB RAM dan satu service yang dijaga; akses dari app user harus dicegah (socket + izin). Lapisan `store` diberi interface agar penggantian mungkin.

## ADR-007: Agent root terpisah dengan API sempit
- **Konteks**: Mengelola systemd, user, dan Caddy membutuhkan root; API publik tidak boleh berjalan sebagai root.
- **Keputusan**: `stranos` non-root berbicara ke `stranos-agent` lewat unix socket dengan API terbatas dan validasi ketat.
- **Konsekuensi**: Permukaan serangan root kecil dan teruji; ada komponen tambahan dan kontrak API internal (`05` §11).

## ADR-008: Routing Caddy lewat snippet file + reload graceful
- **Konteks**: Route harus dinamis per project.
- **Keputusan**: Satu file snippet per project di `apps.d/`, di-import dalam blok wildcard; validasi lalu `reload`.
- **Konsekuensi**: Sederhana, bisa diinspeksi manual, aman dari kegagalan parsial (validasi sebelum reload). Reload sering perlu di-debounce. Opsi Admin API ditunda.

## ADR-009: Satu release berjalan per project (tanpa preview runtime)
- **Konteks**: Menjalankan banyak release/preview bersamaan boros RAM.
- **Keputusan**: Hanya release production yang berjalan; release lain tersimpan sebagai artefak dan dapat di-promote/rollback.
- **Konsekuensi**: Hemat sumber daya; tidak ada URL preview per commit di MVP (kandidat fase 2 untuk static).

## ADR-010: SSE untuk realtime
- **Konteks**: Kebutuhan satu arah (status, log).
- **Keputusan**: Server-Sent Events dengan `Last-Event-ID` dan fallback polling.
- **Konsekuensi**: Sederhana melewati Caddy (`flush_interval -1`); komunikasi dua arah tidak tersedia (tidak dibutuhkan).

## ADR-011: ID publik berupa ULID
- **Konteks**: Perlu ID yang tidak bisa ditebak berurutan, sortable, aman untuk path dan nama unit.
- **Keputusan**: `CHAR(26)` ULID; nama user/unit/direktori diturunkan dari ID, bukan slug.
- **Konsekuensi**: Aman untuk validasi di agent (`^[0-9A-HJKMNP-TV-Z]{26}$`); URL internal kurang ramah dibaca.

## ADR-012: CI sebagai sumber kebenaran status build, webhook sebagai pelengkap
- **Konteks**: Webhook bisa terlambat/hilang; CI mengetahui tahap secara langsung.
- **Keputusan**: Workflow mendaftarkan build dan melapor tahap lewat OIDC; webhook `workflow_run` mengisi celah (queued, gagal sebelum CI lapor). Upsert dengan kunci `(project_id, gh_run_id, gh_run_attempt)`.
- **Konsekuensi**: Status akurat dan tahan kehilangan webhook; logika upsert harus idempoten.

## ADR-013: Artefak berupa `tar.gz` dengan `manifest.json`
- **Konteks**: Perlu format tunggal untuk Node, Go, dan static.
- **Keputusan**: Arsip dengan manifest schema 1 (runtime, cmd, health, build info).
- **Konsekuensi**: Server tidak perlu tahu detail framework saat deploy; perubahan format memakai `schema` baru.

## ADR-014: Hanya satu cookie sesi, token disimpan sebagai hash
- **Konteks**: Mengurangi dampak kebocoran DB.
- **Keputusan**: Token acak 32 byte; DB menyimpan SHA-256; token GitHub user terenkripsi AES-GCM.
- **Konsekuensi**: Kebocoran DB tidak langsung membocorkan sesi; revokasi mudah (hapus baris).

## ADR-015: npm untuk dashboard
- **Konteks**: Repo hanya memakai satu package manager untuk dashboard; pnpm menambah dependensi global dan langkah CI.
- **Keputusan**: Dashboard memakai `npm` dengan `package-lock.json`; CI dan rilis memakai `npm ci`.
- **Konsekuensi**: Reproducible di runner, tanpa Corepack. Project user tetap mendukung pnpm/yarn/bun lewat input workflow.

## ADR-016: CSP ketat dengan skrip inline dieksternalisasi
- **Konteks**: Nuxt menghasilkan skrip inline untuk payload SPA; `script-src 'self'` tanpa `unsafe-inline` akan memblokirnya.
- **Keputusan**: Setelah `nuxt generate`, `web/scripts/externalize-inline.mjs` memindahkan setiap skrip inline ke `/_nuxt/inline-<hash>.js` dan menulis tag `src` biasa.
- **Konsekuensi**: CSP dashboard tetap `script-src 'self'`; build statis menambah satu langkah pasca-generate yang wajib dijalankan sebelum embed.

## ADR-017: Kredensial GitHub App diberikan saat install (digantikan ADR-028)
- **Konteks**: Manifest flow membutuhkan endpoint publik, state, dan penulisan secret sebelum dashboard hidup; ini menambah permukaan serangan di tahap instalasi.
- **Keputusan**: `install.sh` meminta `GITHUB_APP_ID`, slug, client ID/secret, webhook secret, dan private key. `/setup` hanya memverifikasi status.
- **Konsekuensi**: Instalasi manual beberapa field, tetapi tidak ada endpoint pembuat App yang terbuka. Manifest flow dapat ditambahkan nanti sebagai opsi.

## ADR-018: Aset dashboard di-embed dari `internal/httpapi/webui/dist`
- **Konteks**: Binary tunggal harus membawa SPA tanpa server Node.
- **Keputusan**: `make build` menyalin `web/.output/public` ke `internal/httpapi/webui/dist`; paket `webui` memakai `//go:embed all:dist`. File `README` placeholder disimpan agar `go build` tetap jalan sebelum aset dibuat.
- **Konsekuensi**: `go build` dari checkout bersih berhasil; UI menampilkan 404 sampai `make build` dijalankan. Aset hasil generate tidak di-commit.


## ADR-019: Skrip build/package diambil dari repo workflow
- **Konteks**: `07` menaruh logika build per framework di repo `stranos-workflows`, bukan di repo user, agar pembaruan workflow tidak menyentuh repo user.
- **Keputusan**: Workflow mem-parse `GITHUB_WORKFLOW_REF`, mengambil repo dan ref yang sama, lalu checkout ke `.stranos/` dan menjalankan `.stranos/scripts/build-<framework>.sh` serta `package-<framework>.sh`.
- **Konsekuensi**: Satu sumber skrip, pin tag tetap menentukan kode; checkout tambahan menambah beberapa detik. Workflow harus publik agar checkout berhasil.
## ADR-020: CLI operasional di binary `stranos`
- **Konteks**: `14` membutuhkan `migrate`, `doctor`, `upgrade`, `uninstall`, dan `rotate-keys` tanpa binary terpisah.
- **Keputusan**: Binary yang sama memakai subcommand; migrasi, pemeriksaan konfigurasi/DB/agent/DNS/disk, unduhan rilis dengan verifikasi SHA-256, uninstall berbasis konfirmasi domain, dan rotasi AES-GCM dengan transaksi DB serta pembaruan env file.
- **Konsekuensi**: Tidak ada binary tambahan; perintah destruktif tetap butuh root dan konfirmasi. Rotasi kunci menulis `ENCRYPTION_KEY_PREV` dan me-restart layanan.
## ADR-021: Caddy dengan plugin DNS dibangun terpisah (dipersempit ADR-029)
- **Konteks**: Wildcard TLS memerlukan modul DNS yang tidak ada di paket Caddy distro.
- **Keputusan**: `install.sh` mengunduh build resmi yang sudah memuat `github.com/caddy-dns/<provider>` dari `caddyserver.com/api/download`; bila gagal, installer memakai binary yang ada atau menyuruh operator memakai `deploy/build-caddy.sh` (xcaddy).
- **Konsekuensi**: Build dari sumber tidak dijalankan otomatis di server 1 GB. Template Caddyfile tetap memakai `{$DNS_PROVIDER}` dan memvalidasi bahwa modul DNS benar-benar ada.
## ADR-022: Rilis binary dibangun CI
- **Konteks**: Server tidak boleh menjadi tempat build dan rilis harus dapat diverifikasi.
- **Keputusan**: Workflow `.github/workflows/release.yml` membangun dashboard, meng-embed aset, lalu menghasilkan tarball `stranos`/`stranos-agent` untuk amd64 dan arm64 beserta `checksums.txt` pada tag `v*`.
- **Konsekuensi**: `install.sh` dan `stranos upgrade` memakai nama `{binary}_{version}_linux_{arch}.tar.gz`; checksum wajib cocok sebelum binary dipasang.

## ADR-023: Validasi konfigurasi produksi vs development (diamandemen ADR-028)
- **Konteks**: `13` menandai `PUBLIC_IP`, kredensial GitHub App, dan `WORKFLOW_REPO` wajib, tetapi pengembangan lokal dan uji UI tidak selalu memilikinya.
- **Keputusan**: Field tersebut wajib hanya saat `STRANOS_ENV=production`; mode development tetap memvalidasi domain terpisah, secret, database, dan allowlist (atau `DEV_FAKE_LOGIN`).
- **Konsekuensi**: Server produksi tetap menolak start tanpa kredensial lengkap, sedangkan pengembangan tidak memerlukan GitHub App. Tidak ada jalur produksi yang melemah.

## ADR-024: Nuxt 4 dengan struktur `app/`
- **Konteks**: Dashboard masih Nuxt 3; pemilik meminta Nuxt 4 dan toolchain terbaru.
- **Keputusan**: Migrasi ke Nuxt 4 (`nuxt@4.x`, `app/` srcDir, `vue-router` 5). Komponen, halaman, layout, composable, dan CSS dipindah ke `app/`; `i18n/` dan `public/` tetap di root.
- **Konsekuensi**: Mengikuti struktur resmi Nuxt 4 dan `tsconfig` references baru; modul pihak ketiga harus kompatibel (Nuxt UI 3, i18n 10, fonts 1). Typecheck dijalankan terpisah (`nuxt typecheck`) agar build lebih cepat.

## ADR-025: Ikon dan font dibundel lokal untuk CSP ketat
- **Konteks**: Dashboard SPA di-embed di binary; tidak ada server Nitro yang bisa melayani Iconify API atau font. CSP `script-src 'self'` (ADR-016) memblokir inline script, termasuk import map entry Nuxt.
- **Keputusan**: `icon.mode: 'svg'`, `provider: 'none'`, `clientBundle` memindai `app/**` dan runtime Nuxt UI. `experimental.entryImportMap: false`. `scripts/externalize-inline.mjs` memindahkan inline script hasil generate (termasuk `/login`) ke file. Satu inline script cleanup Nuxt UI diizinkan lewat hash eksplisit di CSP Go + Caddy.
- **Konsekuensi**: Tidak ada request runtime ke CDN ikon/font; CSP tetap ketat. Hash harus disinkronkan bila Nuxt UI mengganti script cleanup; E2E akan menangkap error CSP.

## ADR-026: IBM Plex Sans/Mono, subset latin
- **Konteks**: Font harus self-host, enak dibaca di UI padat, dan tidak membengkakkan binary.
- **Keputusan**: `@nuxt/fonts` mengambil IBM Plex Sans (400/500/600) dan IBM Plex Mono (400/500), hanya subset `latin`.
- **Konsekuensi**: Lima file WOFF2 (~108 KB) di-embed; tidak ada layout shift besar karena fallback disesuaikan otomatis oleh `@nuxt/fonts`.

## ADR-027: Integrasi MariaDB dan E2E Playwright di CI
- **Konteks**: Test store dan otorisasi membutuhkan MariaDB nyata; E2E butuh server Go nyata untuk menyajikan SPA.
- **Keputusan**: `TEST_DB_DSN` mengaktifkan test integrasi (skip bila kosong). CI menyediakan service MariaDB untuk job Go dan E2E. Playwright mem-mock `/api/v1/**` tetapi memakai server Go dan Chromium nyata; lokal memakai Chromium sistem, CI memakai bundel Playwright.
- **Konsekuensi**: Test default tetap jalan tanpa DB; CI menangkap regresi SQL/otorisasi dan UI. E2E tidak membutuhkan GitHub App/kredensial.

## ADR-028: GitHub App dibuat lewat manifest flow dan disimpan terenkripsi
- **Konteks**: Meminta App ID, client secret, webhook secret, dan private key saat install rawan salah salin dan membuat pemilik harus paham banyak field. Namun endpoint pembuat App juga tidak boleh terbuka tanpa batas.
- **Keputusan**: Installer membuat `SETUP_TOKEN` acak dan mencetak `/setup?token=...`. Halaman setup (bisa diakses tanpa sesi selama App belum ada) meminta manifest bertanda tangan, browser POST ke GitHub, lalu callback menukar `code` lewat `POST /app-manifests/{code}/conversions`. Kredensial disimpan terenkripsi (AES-256-GCM, AAD `setting:<name>`) di tabel `settings`, dan klien GitHub dikonfigurasi ulang tanpa restart. Token bootstrap bersifat sekali pakai; setelah App ada, pembuatan ulang butuh sesi admin + CSRF. Nilai environment tetap didukung dan menang atas nilai tersimpan.
- **Konsekuensi**: Installer hanya menanyakan empat nilai inti dan kredensial GitHub tidak lagi wajib saat start. Permukaan serangan endpoint setup dibatasi allowlist login, token bootstrap, state HMAC berumur 15 menit, dan rate limit. `docs/13`, `14`, `05`, dan `06` mengikuti alur ini.

## ADR-029: On-demand TLS sebagai mode default
- **Konteks**: Wildcard certificate memaksa token DNS dan build Caddy dengan plugin, padahal satu record wildcard `*` sudah cukup untuk semua subdomain project.
- **Keputusan**: Default `TLS_MODE=on_demand`; Caddy meminta sertifikat per host saat handshake pertama dan bertanya ke `GET /internal/tls/ask` (loopback). `TLS_MODE=dns` tetap tersedia untuk wildcard/volume besar dan mewajibkan `DNS_API_TOKEN`. Installer merender `/etc/caddy/stranos-apps-tls.caddy` dan hanya memasang plugin DNS pada mode `dns`.
- **Konsekuensi**: Setup tanpa kredensial pihak ketiga; akses pertama subdomain baru beberapa detik lebih lambat dan dibatasi kuota Let's Encrypt per domain. Mode `dns` tidak berubah.

<!-- Tambah ADR baru di bawah ini -->
