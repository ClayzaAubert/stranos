# Stranos

Platform deploy self-hosted yang ringan, ala Vercel. Login dengan GitHub, pilih repo, klik **Deploy**, dan app hidup di `https://<slug>.<APPS_DOMAIN>`. Tanpa Docker, build di GitHub Actions, berjalan di systemd.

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

Untuk AI agent: mulai dari [AGENTS.md](AGENTS.md) dan [PROMPT.md](PROMPT.md).

## Ringkasan stack

Go + MariaDB (backend), Nuxt SPA + Nuxt UI (dashboard, dark), systemd + Caddy (runtime), GitHub App + OIDC (auth), GitHub Actions (build).
