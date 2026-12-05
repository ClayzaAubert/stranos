# AGENTS.md

Panduan untuk AI coding agent di repo **Stranos**. Baca file ini, lalu dokumen di `docs/` sesuai urutan di bawah. Dokumen `docs/` adalah sumber kebenaran; jika kode dan dokumen berbeda, perbaiki salah satunya dan catat di `docs/16_DECISIONS.md`.

## Urutan baca

1. `docs/01_OVERVIEW.md` dan `docs/02_ARCHITECTURE.md` (wajib, sebelum menulis kode)
2. `docs/03_TECH_STACK.md`, `docs/04_DATABASE.md`, `docs/05_API.md`
3. Sesuai tugas: `06` (GitHub), `07` (pipeline), `08` (runtime), `09` (domain), `11`/`12` (UI)
4. `docs/10_SECURITY.md` sebelum menyentuh auth, upload, agent, atau systemd
5. `docs/15_ROADMAP.md` untuk tahu milestone aktif

## Apa ini

Stranos: platform deploy self-hosted ringan ala Vercel. User login GitHub, pilih repo biasa tanpa Actions, platform meng-commit workflow build sendiri, memantau build di dashboard, lalu menjalankan hasilnya lewat systemd dengan subdomain otomatis.

## Prinsip (jangan dilanggar)

1. **Tanpa Docker.** Runtime: systemd + Caddy. Build hanya di GitHub Actions.
2. **Ringan.** Platform (control plane + agent) idle < 100 MB RAM, di luar MariaDB (dituning ~100-150 MB).
3. **Sekali auth.** User hanya login + install GitHub App. Dilarang meminta SSH key, PAT, atau secret manual.
4. **Dua domain terpisah.** `DASHBOARD_DOMAIN` untuk dashboard/API, `APPS_DOMAIN` untuk app user. App user tidak boleh disajikan di dashboard domain.
5. **Keamanan di atas fitur.** Kita menjalankan kode pihak lain.
6. **Release immutable.** `current` hanya symlink; rollback < 5 detik.
7. **CI adalah sumber kebenaran build.** Status build berasal dari panggilan CI (OIDC) dan dilengkapi webhook.

## Stack singkat

Go 1.23+ (`chi`, `database/sql`, `goose`), MariaDB 10.11+, Nuxt (SPA, `ssr: false`) + Nuxt UI + Tailwind di-embed ke binary, SSE untuk realtime, Caddy, systemd. Detail: `docs/03_TECH_STACK.md`.

## Struktur repo

```
cmd/stranos/          control plane (API, webhook, UI embed)
cmd/stranos-agent/    helper ber-root via unix socket
internal/             auth github oidc projects releases pipeline detect store events config agentclient
web/                  Nuxt app
workflows/            sumber reusable workflow (dipublish ke repo publik stranos-workflows)
deploy/               Caddyfile, unit systemd, install.sh, tuning MariaDB
docs/                 dokumentasi bernomor (01-17)
```

## Perintah

```
make dev      # air (Go) + nuxt dev (proxy /api /auth /webhooks ke Go)
make test     # go test ./... -race
make lint     # golangci-lint + eslint + nuxi typecheck
make build    # nuxt generate lalu go build semua binary
make migrate  # goose up
```

Tugas belum selesai jika `make test` dan `make lint` belum hijau.

## Konvensi kode

- Go: error dibungkus konteks (`fmt.Errorf("verify oidc: %w", err)`), `context.Context` argumen pertama, semua I/O punya timeout, tanpa `panic` di jalur request, log `slog` JSON, tidak pernah log token/secret/isi env.
- SQL: parameter `?`, tanpa string concat, transaksi untuk operasi multi-tabel, waktu UTC `DATETIME(3)`.
- ID publik memakai ULID (`CHAR(26)`).
- Secret/env user dienkripsi AES-256-GCM (lihat `docs/04_DATABASE.md`).
- Response API mengikuti format di `docs/05_API.md` (kode error baku).
- Frontend: Vue `<script setup lang="ts">`, komponen kecil, semua teks lewat i18n, tema dark, responsif 360px ke atas.
- Test tabel-driven. **Wajib ada test** untuk: verifikasi OIDC, deteksi framework, generator unit systemd, ekstraksi arsip aman, validasi slug, state machine release.

## Aturan keamanan inti

- Upload hanya diterima bila OIDC lolos: signature JWKS, `iss`, `aud`, `exp`, `repository_id` cocok, `job_workflow_ref` = reusable workflow resmi, `ref` sesuai.
- Ekstrak arsip: tolak path traversal, symlink keluar, device file, batasi ukuran dan jumlah file.
- Agent hanya menerima API sempit lewat unix socket. Dilarang menerima perintah shell bebas.
- App user: user sistem terpisah, unit ter-hardening, batas memori/CPU. Dilarang berjalan sebagai root.
- Slug tervalidasi regex dan daftar reserved (`docs/09_DNS_DOMAINS.md`).

## Definition of Done

- Fitur berjalan end-to-end (test integrasi atau server nyata).
- Test baru lulus, tidak ada regresi.
- UI dicek di 360px, 768px, 1280px, dark, navigasi keyboard.
- Dokumen terkait di `docs/` diperbarui.

## Jangan

- Menambah dependency berat tanpa alasan (cek RAM dan ukuran).
- Menyimpan atau me-log token GitHub, OIDC token, isi env.
- Menjadikan Docker/Kubernetes syarat runtime.
- Mengubah kontrak API atau skema tanpa memperbarui `05_API.md` / `04_DATABASE.md`.
- Menjalankan ekstraksi arsip user sebagai root.
