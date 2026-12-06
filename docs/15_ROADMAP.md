# 15. Roadmap dan Milestone

Dikerjakan berurutan. Setiap milestone punya tugas dan **kriteria selesai** yang dapat diuji. Tandai `[x]` saat selesai. Sebuah milestone selesai bila semua kriteria terpenuhi dan `make test` serta `make lint` hijau.

> **Status verifikasi (2026-12-05).** Kerangka M1-M7 sudah diimplementasikan dan diuji lokal: `go test ./... -race`, Vitest, Playwright (flow + QA 360/768/1280 + axe), integrasi MariaDB (`store`, `httpapi` authz), dan build binary. CI memuat job Go + MariaDB, web, dan E2E. Yang **belum** diverifikasi adalah hal yang butuh lingkungan eksternal: deploy nyata lewat GitHub App/repo, wildcard DNS/TLS nyata, agent/systemd di host bersih, dan `install.sh` pada Ubuntu 24.04 1 GB. Checklist di bawah sengaja tidak dicentang sampai bukti eksternal itu ada.

## M1. Fondasi
Dokumen: `03`, `04`, `13`.

- [ ] Skeleton repo sesuai `03` §2, `Makefile`, CI repo (lint, test, build)
- [ ] Parser konfigurasi + validasi start (`13`)
- [ ] Koneksi MariaDB, migrasi `goose` embed (`0001_init.sql` dari `04`), `GET_LOCK`
- [ ] Server HTTP `chi`: middleware (request id, log, recover, timeout), `/healthz`, `/readyz`
- [ ] Format error baku dan paket `apperr`
- [ ] Proyek Nuxt kosong (SPA) yang dibuild dan di-embed, fallback SPA
- [ ] Modul `crypto` (AES-GCM, hash, random, ULID)

**Selesai bila**: `make build` menghasilkan satu binary; `stranos` start dengan konfigurasi valid, migrasi berjalan, halaman kosong terbuka, `/readyz` hijau; tes unit crypto dan config lulus.

## M2. Auth dan daftar repo
Dokumen: `05` §2-4, `06` §1-4, `11` §5.1-5.3.

- [ ] Login GitHub App (state, callback, sesi, CSRF, allowlist, refresh token)
- [ ] Sinkronisasi installation (`/github/installed`, webhook `installation*`)
- [ ] Klien GitHub: App JWT, installation token + cache, daftar repo via token user
- [ ] Endpoint `me`, `installations`, `repos`, `system/info`
- [ ] UI: Login, layout + top bar, Projects (kosong), New Project → Import (list + search)
- [ ] Manifest flow `/setup` untuk membuat GitHub App (nilai tambah)

**Selesai bila**: admin login, melihat tombol install App, setelah install terlihat daftar repo yang diizinkan dengan pencarian; akun di luar allowlist ditolak; tes sesi/CSRF lulus.

## M3. Deteksi framework dan generate workflow
Dokumen: `07` §1-3, §5, `06` §5.

- [ ] Paket `detect` (Next, Nuxt, Static, Go; package manager, versi Node/Go) + tes tabel
- [ ] `POST /projects/detect`, `GET /slugs/check` (validasi + reserved)
- [ ] `POST /projects`: validasi, alokasi port, commit workflow (fallback PR), status `pending_merge`
- [ ] Repo `stranos-workflows` (workflow + skrip build/package per framework, tag `v1`)
- [ ] UI: Configure form (slug live, branch, framework, env opsional)

**Selesai bila**: memilih repo Next.js sederhana membuat project, file `.github/workflows/stranos.yml` ter-commit, dan run pertama GitHub Actions berjalan serta menghasilkan `artifact.tar.gz` valid (belum diterima server).

## M4. Terima build (OIDC)
Dokumen: `05` §9-10, `06` §6-7, `07` §5-6, `10` §3.2.

- [ ] Verifikasi OIDC lengkap + semua tes negatif (`03` §6)
- [ ] `POST /ci/builds`, `/events`, `/logs`, `PUT /artifact` (stream, hash, batas ukuran)
- [ ] Ekstraksi aman + validasi manifest + fuzz test
- [ ] Webhook `workflow_run` (HMAC, idempotensi, upsert release)
- [ ] State machine release (`04` §4) dan `deploy_events`
- [ ] SSE project/release

**Selesai bila**: workflow dari M3 berhasil mengunggah, release tercatat `ready`, event dan log tersimpan, artefak jahat (traversal, symlink, bom) ditolak oleh tes.

## M5. Runtime
Dokumen: `08`, `10` §3.3-3.4, `05` §11.

- [ ] `stranos-agent` (socket, validasi ID/path, serialisasi per project)
- [ ] Provision user/dir/unit, generator unit systemd (golden test)
- [ ] Install release, aktivasi atomik (symlink), health check, rollback otomatis
- [ ] Node ensure (unduh + verifikasi SHA-256)
- [ ] Env file dari `env_vars` terenkripsi
- [ ] Rekonsiliasi saat start; retensi release

**Selesai bila**: release `ready` otomatis aktif dan melayani di `127.0.0.1:<port>`; kegagalan health check mengembalikan release lama; rollback manual < 5 detik.

## M6. Domain dan HTTPS
Dokumen: `08` §5, `09`.

- [ ] Template Caddyfile dua domain, build Caddy dengan plugin DNS
- [ ] Snippet route per project (proxy dan static), validasi + reload graceful (debounce)
- [ ] Validasi domain saat start (`APPS_DOMAIN` terpisah)
- [ ] Pemeriksaan DNS/TLS (library untuk `/setup` dan `install.sh`)
- [ ] Mode pause (503)

**Selesai bila**: `https://<slug>.<APPS_DOMAIN>` melayani app dengan sertifikat valid (on-demand default atau wildcard pilihan); subdomain baru langsung aktif tanpa ubah DNS; app static disajikan Caddy tanpa proses.

## M7. Dashboard lengkap
Dokumen: `11`, `12`, `05` §5-8.

- [ ] Projects, Project overview, Deployments (tabel + kartu mobile), Deployment detail (timeline + log live)
- [ ] Promote/rollback (dialog), cancel, redeploy
- [ ] Settings: General, Environment (terenkripsi, reveal), Danger (pause, delete)
- [ ] State loading/empty/error di semua halaman; SSE reconnect + fallback polling
- [ ] i18n (en, id), checklist QA UI `11` §10

**Selesai bila**: seluruh alur user journey (`01` §5) dapat dilakukan dari UI di 360px, 768px, 1280px; checklist QA UI hijau.

## M8. Hardening dan rilis
Dokumen: `10`, `14`.

- [ ] Rate limit, audit log, pembersihan sesi/webhook, metrik `/metrics`
- [ ] `nftables` pemblokiran app, review checklist keamanan `10` §9
- [ ] `install.sh` idempoten, `stranos doctor`, `upgrade`, `uninstall`, backup timer
- [ ] E2E (Playwright) dan uji pada server bersih (Ubuntu 24.04, 1 GB)
- [ ] Rilis binary amd64/arm64 + checksum; `SECURITY.md`

**Selesai bila**: dari server kosong, `install.sh` → login → deploy repo Next.js → URL hidup tanpa langkah manual; semua tes hijau; memori idle sesuai target.

---

## Fase 2 (setelah MVP)

| Fitur | Catatan |
|---|---|
| Build env variables | Ambil dari Stranos via OIDC saat build (`07` §4) |
| Monorepo / root directory | Deteksi per direktori, filter path trigger |
| Preview untuk branch/PR | Awalnya static saja (URL per release); runtime butuh banyak proses |
| Custom domain | CNAME + TXT verifikasi, on-demand TLS dengan `ask` |
| Runtime log di dashboard | Endpoint agent `logs`, streaming |
| Status deployment ke GitHub | Commit status/check, komentar PR |
| Notifikasi | Webhook/Slack/email saat gagal/sukses |
| Framework tambahan | SvelteKit, Astro SSR, Remix, Python (uvicorn), PHP |
| Isolasi jaringan app | nftables per-UID atau network namespace |
| Kuota | Disk (XFS project quota), bandwidth, jumlah release |
| Multi-user/tim | Role, project bersama |
| Multi-server | `agentclient` menunjuk beberapa agent |
| Cron/worker | Unit tambahan per project |
