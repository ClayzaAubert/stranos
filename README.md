<h1 align="center">Stranos</h1>

<p align="center">
  Platform deploy self-hosted yang ringan, ala Vercel.<br>
  Login GitHub, pilih repo, klik <b>Deploy</b>. Tanpa Docker.
</p>

<p align="center">
  <img alt="Status" src="https://img.shields.io/badge/status-pre--alpha%20(docs--first)-orange">
  <img alt="License" src="https://img.shields.io/badge/license-MIT-blue">
  <img alt="Go" src="https://img.shields.io/badge/backend-Go-00ADD8?logo=go&logoColor=white">
  <img alt="Nuxt" src="https://img.shields.io/badge/dashboard-Nuxt-00DC82?logo=nuxt&logoColor=white">
  <img alt="MariaDB" src="https://img.shields.io/badge/db-MariaDB-003545?logo=mariadb&logoColor=white">
</p>

> **Status:** tahap perancangan. Spesifikasi lengkap ada di [`docs/`](docs/) dan implementasi dikerjakan bertahap sesuai [roadmap](docs/15_ROADMAP.md). Belum siap dipakai di produksi.

## Apa itu Stranos

Stranos mengubah satu server kecil (1 GB RAM cukup) menjadi platform deploy:

1. Login dengan GitHub (sekali, lewat GitHub App).
2. Pilih repo biasa, tanpa perlu menulis GitHub Actions.
3. Stranos mendeteksi framework (Next.js, Nuxt, Vite/static, Go) dan membuat workflow build sendiri.
4. Build berjalan di GitHub Actions, hasilnya dikirim ke server lewat OIDC (tanpa SSH key atau secret).
5. App berjalan sebagai service **systemd** di belakang **Caddy**, otomatis di `https://<slug>.<domain-apps>`.
6. Pilih versi mana yang production dan rollback dalam hitungan detik dari dashboard dark yang responsif.

## Fitur utama

- Tanpa Docker: systemd + Caddy, hemat RAM
- Build di GitHub Actions, server hanya menjalankan hasilnya
- Satu kali auth GitHub, tanpa token atau SSH key manual
- Dua domain terpisah: dashboard dan subdomain app (aman untuk cookie)
- HTTPS otomatis per subdomain (on-demand); wildcard DNS-01 opsional
- Release immutable, promote dan rollback instan
- Status build dan log live (SSE)
- Env var terenkripsi, app terisolasi per user sistem

## Tautan

- Repo: https://github.com/ClayzaAubert/stranos
- Keamanan: [SECURITY.md](SECURITY.md)
- Kontribusi: [CONTRIBUTING.md](CONTRIBUTING.md)
- Lisensi: [MIT](LICENSE)

## Peta dokumentasi

Baca berurutan. Dokumen bernomor lebih kecil menjadi dasar bagi yang lebih besar.

| # | Dokumen | Isi |
|---|---|---|
| 01 | [OVERVIEW](docs/01_OVERVIEW.md) | Visi, tujuan, user journey, istilah, ruang lingkup |
| 02 | [ARCHITECTURE](docs/02_ARCHITECTURE.md) | Komponen, batas kepercayaan, diagram alur, tata letak disk |
| 03 | [TECH_STACK](docs/03_TECH_STACK.md) | Stack, struktur repo, konvensi kode, testing, CI |
| 04 | [DATABASE](docs/04_DATABASE.md) | Skema MariaDB lengkap, state machine, tuning, backup |
| 05 | [API](docs/05_API.md) | Seluruh endpoint (user, CI, webhook, agent), error, SSE |
| 06 | [GITHUB_INTEGRATION](docs/06_GITHUB_INTEGRATION.md) | GitHub App, login, instalasi, webhook, OIDC |
| 07 | [BUILD_DEPLOY_PIPELINE](docs/07_BUILD_DEPLOY_PIPELINE.md) | Deteksi framework, workflow, artefak, deploy, rollback |
| 08 | [RUNTIME](docs/08_RUNTIME.md) | systemd, Caddy, agent, port, env, Node |
| 09 | [DNS_DOMAINS](docs/09_DNS_DOMAINS.md) | Panduan DNS dua domain, wildcard TLS, slug |
| 10 | [SECURITY](docs/10_SECURITY.md) | Threat model, kontrol, checklist |
| 11 | [UI_DESIGN](docs/11_UI_DESIGN.md) | Design system, wireframe, state, aksesibilitas |
| 12 | [FRONTEND_NUXT](docs/12_FRONTEND_NUXT.md) | Implementasi Nuxt, routing, composables, embed |
| 13 | [CONFIGURATION](docs/13_CONFIGURATION.md) | Semua environment variable dan file konfigurasi |
| 14 | [INSTALL_OPERATIONS](docs/14_INSTALL_OPERATIONS.md) | Instalasi, upgrade, backup, monitoring, troubleshooting |
| 15 | [ROADMAP](docs/15_ROADMAP.md) | Milestone + kriteria selesai, fase berikutnya |
| 16 | [DECISIONS](docs/16_DECISIONS.md) | Catatan keputusan arsitektur (ADR) |
| 17 | [REPO_SETUP](docs/17_REPO_SETUP.md) | Deskripsi, topics, label, proteksi branch, rilis, lisensi |

Untuk AI agent: mulai dari [AGENTS.md](AGENTS.md) dan [PROMPT.md](PROMPT.md).

## Ringkasan stack

Go + MariaDB (backend), Nuxt SPA + Nuxt UI (dashboard, dark), systemd + Caddy (runtime), GitHub App + OIDC (auth), GitHub Actions (build).

## Kontribusi dan keamanan

Lihat [CONTRIBUTING.md](CONTRIBUTING.md) dan [SECURITY.md](SECURITY.md). Kerentanan dilaporkan secara privat, bukan lewat issue publik.

## Lisensi

Belum ditetapkan. Tambahkan berkas `LICENSE` sebelum repo dipublikasikan (lihat `docs/17_REPO_SETUP.md` §7).
