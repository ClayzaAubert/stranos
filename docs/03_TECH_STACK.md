# 03. Tech Stack dan Struktur Repo

## 1. Stack

| Lapisan | Pilihan | Alasan |
|---|---|---|
| Bahasa backend | **Go 1.23+** | Satu binary, RAM kecil, library GitHub/SSH/systemd matang |
| HTTP | `net/http` + `go-chi/chi` | Ringan, middleware jelas |
| Database | **MariaDB 10.11+** | Pilihan pemilik; InnoDB, JSON, `GET_LOCK` |
| Driver DB | `go-sql-driver/mysql` | Standar, mendukung unix socket |
| Migrasi | `pressly/goose` | SQL murni, bisa di-embed |
| JWT/OIDC | `golang-jwt/jwt/v5` + `MicahParks/keyfunc` | Verifikasi JWKS dengan cache |
| GitHub | `google/go-github` + klien tipis sendiri untuk App auth | Tipe lengkap |
| Systemd | `coreos/go-systemd/v22/dbus` (fallback exec `systemctl`) | Kontrol unit tanpa shell |
| Log | `log/slog` JSON | Bawaan |
| Frontend | **Nuxt 3/4, mode SPA (`ssr: false`)** + TypeScript | Pilihan pemilik; dibuild statis lalu di-embed |
| UI kit | **Nuxt UI** + Tailwind | Komponen siap, tema dark mudah |
| Font | Geist Sans/Mono via `@nuxt/fonts` | Mirip Vercel |
| Realtime | Server-Sent Events | Satu arah, sederhana, lewat Caddy tanpa konfigurasi khusus |
| Reverse proxy | **Caddy** (build dengan plugin DNS) | TLS wildcard otomatis |
| Process manager | **systemd** | Tanpa Docker |
| CI | GitHub Actions (reusable workflow) | Build tidak membebani server |

Prinsip memilih dependency: pilih yang kecil, aktif dipelihara, dan tidak membawa runtime tambahan. Tambah dependency baru harus disertai catatan di `16_DECISIONS.md`.

## 2. Struktur repo

```
stranos/
├── README.md
├── AGENTS.md
├── PROMPT.md
├── Makefile
├── go.mod
├── cmd/
│   ├── stranos/main.go             # control plane
│   └── stranos-agent/main.go       # agent
├── internal/
│   ├── config/                     # parse env, validasi
│   ├── store/                      # akses DB, migrasi embed
│   │   └── migrations/             # 0001_init.sql, ...
│   ├── httpapi/                    # router, middleware, handler, SSE
│   ├── auth/                       # sesi, CSRF, allowlist, OAuth GitHub
│   ├── github/                     # app JWT, installation token, repos, contents, webhook
│   ├── oidc/                       # verifikasi token GitHub Actions
│   ├── detect/                     # deteksi framework
│   ├── projects/                   # logika project, slug, port
│   ├── releases/                   # state machine release, retensi
│   ├── pipeline/                   # terima build, artefak, orkestrasi deploy
│   ├── archive/                    # ekstraksi tar.gz aman
│   ├── events/                     # event bus + penyimpanan deploy_events
│   ├── crypto/                     # AES-GCM, random, hash
│   ├── agentclient/                # klien unix socket (interface Agent)
│   └── agent/                      # implementasi agent (dipakai cmd/stranos-agent)
│       ├── systemd/  caddy/  node/  users/
├── web/                            # Nuxt (lihat 12_FRONTEND_NUXT.md)
├── workflows/                      # sumber reusable workflow + skrip
│   └── .github/workflows/build.yml
├── deploy/
│   ├── Caddyfile.tmpl
│   ├── stranos.service
│   ├── stranos-agent.service
│   ├── mariadb-stranos.cnf
│   ├── stranos-backup.service / .timer
│   └── install.sh
└── docs/
```

## 3. Embed UI ke binary

`web/` dibuild dengan `nuxt generate` ke `web/.output/public`. Paket `internal/httpapi/webui` melakukan:

```go
//go:embed all:dist
var distFS embed.FS
```

`make build` menyalin `web/.output/public` ke `internal/httpapi/webui/dist` sebelum `go build`. Server menyajikan file statis dan fallback ke `index.html` untuk rute selain `/api`, `/auth`, `/webhooks`, `/healthz`, `/readyz`. Aset berhash diberi `Cache-Control: public, max-age=31536000, immutable`; `index.html` diberi `no-cache`.

## 4. Makefile (kontrak)

```
make dev        # air + nuxt dev
make test       # go test ./... -race -count=1
make lint       # golangci-lint run; (cd web && npm run lint && npm run typecheck)
make build      # web build + go build -trimpath -ldflags "-s -w" ke ./bin
make migrate    # goose up (DB_DSN dari env)
make release    # build linux amd64+arm64, checksum SHA256
```

## 5. Konvensi

**Go**
- Paket kecil dengan tanggung jawab tunggal; dependensi lewat interface di sisi pemakai (`type AgentClient interface {...}`).
- Error: bungkus dengan `%w`; tipe error domain di `internal/apperr` dipetakan ke kode API di `05_API.md`.
- Context dan timeout: setiap panggilan eksternal (GitHub, agent, DB) memakai context dengan batas waktu.
- Konfigurasi hanya dari env/file (`13_CONFIGURATION.md`); tidak ada global mutable state.
- Log: field baku `request_id`, `user_id`, `project_id`, `release_id`. Dilarang mencatat token, header Authorization, isi env.

**SQL**: file migrasi bernomor, maju saja (`-- +goose Up` dan `Down` boleh), tanpa mengubah migrasi yang sudah dirilis.

**Frontend**: lihat `12_FRONTEND_NUXT.md`.

**Git**: conventional commits (`feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`). Cabang `main` selalu hijau.

## 6. Testing

| Tingkat | Cakupan | Alat |
|---|---|---|
| Unit | detect, slug, state machine, crypto, unit-file generator, archive, OIDC, branch/render workflow, snippet Caddy | `go test` tabel-driven |
| Integrasi | store + MariaDB nyata, API end-to-end dengan GitHub palsu | belum diotomasi; dijalankan manual dengan MariaDB lokal |
| Kontrak | Respons API sesuai `05_API.md` | belum ada snapshot JSON |
| Agent | Dijalankan terhadap direktori sementara; systemd/Caddy lewat fake | interface + fake |
| Frontend | Unit composables, komponen kunci | belum ada Vitest |
| E2E (milestone akhir) | Login palsu → deploy contoh Next.js | Playwright + GitHub mock |
| Manual | Server uji nyata | Checklist `15_ROADMAP.md` |

Kasus OIDC yang wajib diuji: signature salah, `aud` salah, token kedaluwarsa, `repository_id` tidak cocok, `job_workflow_ref` palsu, `ref` bukan branch production.

## 7. CI repo ini

GitHub Actions (`ci.yml`): `go test -race`, `go build ./...`, `go vet`, `golangci-lint`, lalu lint + typecheck + generate web. `release.yml`: matrix amd64/arm64 dan unggah artefak + checksum saat tag `v*`. Tes integrasi dengan MariaDB belum dijalankan di CI.
