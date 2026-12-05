# 17. Setup Repo GitHub

Panduan membuat dan mengatur repo Stranos. Ada **dua repo**: repo utama dan repo workflow (wajib publik).

## 1. Repo utama: `stranos`

| Field | Isi |
|---|---|
| Name | `stranos` |
| Visibility | Public (disarankan) atau Private selama pengembangan awal |
| Default branch | `main` |

**Description** (About, maks 350 karakter):

```
Lightweight self-hosted deployment platform, like Vercel without Docker. Sign in with GitHub, pick a repo, and Stranos builds it on GitHub Actions and runs it on systemd with automatic subdomains and HTTPS.
```

Versi Indonesia:

```
Platform deploy self-hosted yang ringan, ala Vercel tanpa Docker. Login GitHub, pilih repo, Stranos build lewat GitHub Actions lalu menjalankannya di systemd dengan subdomain dan HTTPS otomatis.
```

**Website**: `https://dash.contohmu.com` (isi setelah dashboard hidup).

**Topics**:

```
self-hosted  paas  deployment  vercel-alternative  heroku-alternative  github-app
github-actions  oidc  systemd  caddy  golang  nuxt  mariadb  devops  ci-cd  no-docker
```

**Social preview** (gambar 1280×640, latar hitam, wordmark Stranos): logo Stranos + tagline "Deploy from GitHub. Without Docker."

**Fitur repo**: aktifkan Issues dan Discussions; matikan Wiki dan Projects bila tidak dipakai. Aktifkan *Private vulnerability reporting* (Settings → Code security), *Dependabot alerts*, dan *Secret scanning*.

## 2. Repo workflow: `stranos-workflows`

**Harus publik** agar repo privat user dapat memanggil reusable workflow-nya.

**Description**:

```
Official reusable GitHub Actions workflows for Stranos. Builds Next.js, Nuxt, static and Go projects and uploads the artifact to your Stranos server using GitHub OIDC.
```

**Topics**: `github-actions`, `reusable-workflows`, `oidc`, `stranos`, `ci-cd`

Isi: `.github/workflows/build.yml`, `scripts/build-*.sh`, `scripts/package-*.sh`, README singkat, `LICENSE`.

Pengaturan wajib:
- Proteksi branch `main`: wajib PR dan review; blokir force push.
- **Tag ruleset**: tag `v*` tidak boleh dihapus atau dipindahkan oleh siapa pun selain pemilik (tag mayor `v1` hanya digeser lewat proses rilis yang disengaja).
- Wajib commit bertanda tangan (disarankan).
- Rilis memakai tag semver (`v1.0.0`) dan tag mayor bergerak `v1`. `WORKFLOW_ALLOWED_REFS` di server harus cocok.

README starter untuk repo ini:

```markdown
# stranos-workflows

Reusable GitHub Actions workflows used by [Stranos](https://github.com/OWNER/stranos).
You normally never edit these: Stranos commits `.github/workflows/stranos.yml` into your repo,
which calls `build.yml` here.

- Supported: Next.js (standalone), Nuxt (node-server), Vite/static, Go
- Auth: GitHub OIDC only. No secrets are stored in your repository.
- Versioning: pin to a major tag (`@v1`).

See the Stranos docs for the artifact format and security model.
```

## 3. Proteksi branch repo utama

Settings → Rules → Rulesets untuk `main`:

- [ ] Require a pull request before merging (1 approval bila tim; boleh 0 bila solo)
- [ ] Require status checks: `lint`, `test`, `build`
- [ ] Block force pushes dan deletions
- [ ] Require linear history (opsional)
- [ ] Require signed commits (opsional)

## 4. Labels

| Label | Warna | Dipakai untuk |
|---|---|---|
| `type: bug` | `#d73a4a` | Kesalahan |
| `type: feature` | `#0e8a16` | Fitur baru |
| `type: docs` | `#0075ca` | Dokumentasi |
| `type: security` | `#b60205` | Isu keamanan non-sensitif |
| `type: chore` | `#cfd3d7` | Perawatan |
| `area: api` | `#1d76db` | Backend/API |
| `area: ui` | `#5319e7` | Dashboard Nuxt |
| `area: agent` | `#fbca04` | stranos-agent |
| `area: pipeline` | `#c5def5` | Workflow, build, artefak |
| `area: runtime` | `#bfdadc` | systemd, Caddy |
| `area: dns` | `#d4c5f9` | Domain/TLS |
| `milestone: M1`..`M8` | `#ededed` | Sesuai `15_ROADMAP.md` |
| `good first issue` | `#7057ff` | Pemula |
| `help wanted` | `#008672` | Butuh bantuan |
| `blocked` | `#e11d21` | Menunggu hal lain |

## 5. Milestone dan issue awal

Buat GitHub Milestone `M1` sampai `M8` dari `15_ROADMAP.md`, satu issue per butir checklist, diberi label `milestone: Mx` dan `area: *`.

## 6. Branch dan rilis

- Branch: `main` + cabang fitur `feat/...`, `fix/...`, `docs/...`.
- Commit: conventional commits.
- Versi: semver. Sebelum MVP selesai gunakan `0.x` (tanpa jaminan kompatibilitas).
- Rilis: tag `vX.Y.Z` memicu build binary amd64 dan arm64 + `checksums.txt`.

Template catatan rilis:

```markdown
## Highlights
-

## Upgrade notes
- Migrasi DB: ya/tidak
- Perubahan konfigurasi:

## Changes
- feat:
- fix:

## Checksums
Lihat `checksums.txt` (SHA-256).
```

## 7. Lisensi

Pilih sebelum repo dipublikasikan; saya tidak menetapkannya untuk Anda.

| Lisensi | Cocok bila |
|---|---|
| MIT / Apache-2.0 | Ingin dipakai dan dimodifikasi bebas, termasuk oleh layanan komersial tertutup |
| AGPL-3.0 | Ingin perubahan yang dijalankan sebagai layanan jaringan tetap terbuka |
| Source-available (mis. BSL) | Ingin membatasi penggunaan komersial |

Repo `stranos-workflows` sebaiknya MIT/Apache-2.0 agar mudah dipakai di repo user.

## 8. Checklist sebelum push pertama

- [ ] Letakkan seluruh isi folder ini di root repo (README, AGENTS, PROMPT, docs, .github, .gitignore, SECURITY, CONTRIBUTING)
- [ ] Pilih dan tambahkan `LICENSE`
- [ ] Isi About: description, topics, website
- [ ] Aktifkan private vulnerability reporting, Dependabot, secret scanning
- [ ] Buat ruleset `main`
- [ ] Buat label dan milestone
- [ ] Buat repo `stranos-workflows` (publik) dan tag awal `v1`
- [ ] Pastikan tidak ada secret (`.env`, `.pem`) yang ter-commit
