# 01. Overview

## 1. Visi

Stranos membuat deploy dari GitHub semudah Vercel, tetapi berjalan di server milik sendiri dengan sumber daya sekecil mungkin. Pemilik server cukup memasang Stranos sekali. Pengguna cukup login GitHub, memilih repo, dan menekan Deploy.

## 2. Tujuan

| # | Tujuan | Ukuran keberhasilan |
|---|---|---|
| G1 | Satu kali auth | User tidak pernah mengisi token, SSH key, atau secret apa pun |
| G2 | Otomatis penuh | Dari klik Deploy sampai URL hidup tanpa langkah manual |
| G3 | Ringan | Platform idle < 100 MB RAM (di luar MariaDB), server 1 GB cukup |
| G4 | Terkontrol | Release bisa dipilih untuk production, rollback < 5 detik |
| G5 | Aman | Kode user terisolasi, upload hanya dari workflow resmi |
| G6 | Mudah dipantau | Status build/deploy live, log terlihat di dashboard |

## 3. Bukan tujuan (fase awal)

- Docker/Kubernetes sebagai runtime.
- Build di server (build selalu di GitHub Actions).
- Database terkelola untuk app user (user membawa database sendiri).
- Custom domain milik user (direncanakan fase 2).
- Multi-server/cluster (satu server dulu).
- Tim/organisasi dengan role rumit.

## 4. Pengguna

| Persona | Kebutuhan |
|---|---|
| **Pemilik platform** (admin) | Memasang Stranos, mengatur domain, membatasi siapa yang boleh memakai |
| **Developer** | Deploy repo GitHub, melihat status, pilih/rollback versi |

## 5. User journey utama

```
Login GitHub ─► Install GitHub App ─► New Project ─► Pilih repo ─► Konfigurasi (slug, branch, env)
      ─► Deploy ─► Stranos commit workflow ─► GitHub Actions build ─► Upload (OIDC)
      ─► Deploy ke systemd ─► https://<slug>.<APPS_DOMAIN> hidup
      ─► Push berikutnya = release baru ─► (auto) promote atau pilih manual ─► rollback kapan saja
```

Langkah rinci per layar ada di `11_UI_DESIGN.md`; alur teknis di `02_ARCHITECTURE.md` dan `07_BUILD_DEPLOY_PIPELINE.md`.

## 6. Fitur

### MVP (M1-M8)
- Login GitHub App, daftar repo, pencarian
- Deteksi framework: Next.js, Nuxt, Vite/static, Go
- Auto-generate workflow di repo user
- Monitoring build live + log
- Deploy otomatis via systemd, subdomain otomatis dengan HTTPS (on-demand atau wildcard)
- Daftar release, promote, rollback
- Environment variable runtime terenkripsi
- Dua domain (dashboard dan apps)
- Allowlist akun GitHub
- Dashboard dark responsif

### Fase 2
- Env var saat build, monorepo (root directory), preview untuk branch lain
- Custom domain user, runtime log di dashboard
- Status deployment ke GitHub (check/commit status), notifikasi
- Framework tambahan (SvelteKit, Astro SSR, Python, dll)
- Multi-user/team, kuota per user

## 7. Istilah

| Istilah | Arti |
|---|---|
| **Control plane** | Proses `stranos`: UI, API, webhook, verifikasi OIDC |
| **Agent** | Proses `stranos-agent` ber-root dengan API sempit untuk systemd, disk, Caddy |
| **Project** | Satu repo GitHub yang dideploy, punya slug dan satu domain otomatis |
| **Build** | Satu run GitHub Actions untuk satu commit |
| **Artifact** | `.tar.gz` hasil build + `manifest.json` |
| **Release** | Satu artefak tersimpan beserta metadatanya; immutable |
| **Production / live** | Release yang sedang melayani trafik (`projects.active_release_id`) |
| **Promote** | Menjadikan sebuah release sebagai production |
| **Rollback** | Promote ke release yang lebih lama |
| **Slug** | Nama subdomain project: `<slug>.<APPS_DOMAIN>` |
| **Dashboard domain** | Domain untuk UI/API Stranos |
| **Apps domain** | Domain terpisah khusus subdomain app user |
| **Workflow resmi** | Reusable workflow publik milik Stranos (`stranos-workflows`) |

## 8. Asumsi

- Server Linux (Ubuntu 22.04/24.04 atau Debian 12), systemd, akses root saat instalasi, IP publik.
- Dua domain yang DNS-nya dapat diatur; domain apps sebaiknya di provider dengan API DNS (disarankan Cloudflare).
- Repo user ada di GitHub dan GitHub Actions aktif.
- Repo workflow resmi bersifat **publik**.
