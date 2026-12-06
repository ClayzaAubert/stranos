# 11. Desain UI Dashboard

Referensi: dashboard developer yang padat (Vercel/Linear), bukan template SaaS generik. Prinsip: padat tapi lega, kontras tinggi, sedikit warna, status selalu jelas. **Tema dark adalah default dan satu-satunya di MVP**; token dibuat agar light mode mudah ditambah. Implementasi teknis ada di `12_FRONTEND_NUXT.md`.

## 1. Prinsip

1. **Status dulu**: user harus tahu dalam sekilas apakah project sehat dan release mana yang live.
2. **Satu aksi utama per layar**: tombol primer tunggal (Deploy, Import, Promote).
3. **Hemat warna**: hitam/abu untuk struktur; biru untuk aksi; hijau/kuning/merah hanya untuk status.
4. **Mobile-first**: dirancang dari 360px; tidak ada scroll horizontal.
5. **Selalu ada feedback**: skeleton saat memuat, toast saat aksi, error yang menjelaskan solusi.
6. **Aksi destruktif butuh konfirmasi** (promote/rollback dialog, hapus project ketik slug).

## 2. Design tokens

```css
:root {
  --bg:            #000000;
  --surface:       #0a0a0a;   /* kartu, panel */
  --surface-2:     #111111;   /* hover, input */
  --surface-3:     #1a1a1a;   /* pressed, code */
  --border:        #262626;
  --border-strong: #404040;
  --text:          #ededed;
  --text-muted:    #a1a1a1;
  --text-subtle:   #9ca3af;   /* minimal 4.5:1 di atas #000 */
  --accent:        #0070f3;
  --accent-hover:  #3291ff;
  --accent-text:   #ffffff;
  --success:       #00c853;
  --warning:       #f5a623;
  --danger:        #ff4d4f;
  --focus-ring:    #3291ff;

  --radius:        8px;
  --radius-lg:     12px;
  --shadow:        0 0 0 1px var(--border);   /* garis, bukan bayangan */

  --font-sans: "IBM Plex Sans", ui-sans-serif, system-ui, sans-serif;
  --font-mono: "IBM Plex Mono", ui-monospace, SFMono-Regular, monospace;
}
```

| Aspek | Nilai |
|---|---|
| Skala teks | 12 / 14 (default) / 16 / 20 / 24 / 32 px |
| Bobot | 400 isi, 500 label, 600 judul |
| Spasi | Kelipatan 4 (4, 8, 12, 16, 24, 32, 48) |
| Border | 1px solid `--border`; kartu hover `--border-strong` |
| Kontras | Teks utama dan latar minimal WCAG AA (4.5:1) |
| Gerak | 120-200 ms, `ease-out`; matikan bila `prefers-reduced-motion` |

## 3. Breakpoint dan layout

| Nama | Lebar | Perilaku |
|---|---|---|
| `base` | 360-639 | 1 kolom; top bar ringkas; menu di slide-over; tab scroll horizontal; tabel jadi kartu |
| `sm` | ≥ 640 | Padding lebih besar |
| `md` | ≥ 768 | Grid project 2 kolom; tabel mulai tampil |
| `lg` | ≥ 1024 | Top bar penuh; grid 3 kolom; konten max-width 1200px |
| `xl` | ≥ 1280 | Ruang tambahan pada halaman detail (panel samping) |

- **Top bar** (tinggi 56px, sticky): logo Stranos, breadcrumb (`Projects / blog`), tombol pencarian `⌘K` (desktop), avatar menu (profil, logout).
- Target sentuh minimal 44×44px. Hormati `env(safe-area-inset-*)`.
- Konten rata tengah, padding horizontal 16px (mobile) / 24px (desktop).

## 4. Peta halaman

```
/login
/                         Projects (daftar)
/projects/new             Import repo → Configure
/projects/:id             Overview
/projects/:id/deployments
/projects/:id/settings    (tab: General, Environment, Domains, Danger)
/deployments/:rid         Detail release (timeline + log)
/settings                 Akun (opsional)
/setup                    Wizard admin (hanya saat belum dikonfigurasi)
```

## 5. Halaman dan wireframe

### 5.1 Login (`/login`)
```
┌────────────────────────────────┐
│            ▲ Stranos           │
│   Deploy from GitHub, simply.  │
│                                │
│  [  Continue with GitHub  ]    │
│  Kami hanya meminta akses ke   │
│  repo yang Anda pilih.         │
└────────────────────────────────┘
```
Error query `?error=not_allowed` → pesan "Akun belum diizinkan oleh admin".

### 5.2 Projects (`/`)
```
Projects                              [ Search... ]  [ + New Project ]
┌────────────────────┐ ┌────────────────────┐ ┌────────────────────┐
│ blog           ●   │ │ api-service    ●   │ │ landing        ●   │
│ blog.contohapp.dev │ │ api.contohapp.dev  │ │ landing.contoh...  │
│ ⌥ octocat/blog     │ │ ⌥ octocat/api      │ │ ⌥ octocat/landing  │
│ [Next.js]          │ │ [Go]               │ │ [Static]           │
│ fix: header · 3m   │ │ feat: auth · 2d    │ │ init · 5d          │
└────────────────────┘ └────────────────────┘ └────────────────────┘
```
Kartu: nama, URL, repo, badge framework, titik status (hijau/kuning/merah), pesan commit + waktu relatif. Empty state: ikon, "Belum ada project", tombol **New Project**.

### 5.3 New Project: Import (`/projects/new`)
```
Import Git Repository                    Installation: [ octocat ▾ ]
[ Search repositories... ]
┌──────────────────────────────────────────────────────────────┐
│ (av) octocat/blog        🔒 · updated 2d            [ Import ]│
│ (av) octocat/api-service      · updated 5d          [ Import ]│
└──────────────────────────────────────────────────────────────┘
Repo tidak terlihat?  [ Configure GitHub App ]
```
Repo yang sudah menjadi project menampilkan "Imported" (nonaktif). Daftar infinite scroll/paginasi cursor.

### 5.4 New Project: Configure
```
Configure octocat/blog
Project name   [ blog            ]
URL            https://[ blog ].contohapp.dev     ✓ tersedia   (cek live)
Production branch [ main ▾ ]
Framework      [ Next.js ▾ ]  (terdeteksi)
 ▸ Build settings (Node 22, pnpm, perintah)        ← accordion, opsional
 ▸ Environment variables  [ Paste .env ]            ← accordion, opsional
☑ Auto-promote setiap push ke production branch
                                         [ Deploy ]
```
Setelah **Deploy**: loading state di tombol → pindah ke `/deployments/:rid` (atau halaman project bila release belum terdaftar).

### 5.5 Project overview (`/projects/:id`)
```
blog   ● Ready        [ Visit ↗ ]  [ Redeploy ]
Overview │ Deployments │ Settings
┌ Production Deployment ─────────────────────────────────────┐
│ https://blog.contohapp.dev                                  │
│ #7 · a1b2c3d fix: header · main · octocat · 3 menit lalu    │
│ Status ● Ready    Durasi build 1m12s    Mem 142MB  CPU 3%   │
└─────────────────────────────────────────────────────────────┘
Recent Deployments
 #8 ◐ Building  fix: cache      main   1m                [ ⋯ ]
 #7 ● Ready  Production  fix: header  main  3m            [ ⋯ ]
 #6 ● Ready  chore: deps      main   1d                  [ ⋯ ]
```

### 5.6 Deployments (`/projects/:id/deployments`)
Desktop: tabel `Status | Release | Commit | Branch | Waktu | Durasi | Aksi`. Mobile: setiap baris menjadi kartu (status + nomor di atas, commit di tengah, aksi di kanan). Filter status (All/Ready/Failed). Release live berbadge **Production**; release `ready` bukan live berbadge **Staged**.
Menu aksi (`⋯`): **Promote to Production** (untuk non-live ready), **Rollback to this** (untuk release lebih lama dari yang live), **View build**, **Open on GitHub**, **Redeploy commit**.
Dialog konfirmasi promote: "Jadikan #6 sebagai production? #7 akan dinonaktifkan." tombol **Promote**.

### 5.7 Deployment detail (`/deployments/:rid`)
```
← blog · #8                                 ◐ Building     [ Cancel ]
fix: cache · a1b2c3d · main · octocat

Queued ✓ ── Building ◐ 0:42 ── Uploading ○ ── Deploying ○ ── Ready ○

┌ Logs ───────────────────────── [Pause] [Copy] [Wrap] [Download] ┐
│ 10:21:03  > pnpm install --frozen-lockfile                      │
│ 10:21:19  > next build                                          │
│ ...                                                             │
└──────────────────────────────────────────────────────────────────┘
[ View on GitHub Actions ↗ ]
```
Gagal: banner merah di atas log dengan `failure_reason`, saran perbaikan (lihat `07` §10), dan tombol **Redeploy**.
Selesai: banner hijau "Deployed to https://blog.contohapp.dev" + **Visit**.

### 5.8 Settings
- **General**: nama, production branch, auto-promote (toggle), framework, build settings, tombol Simpan.
- **Environment**: tabel `Key | Value (••••, tombol tampil) | Aksi`, tambah satu/banyak (paste `.env`), catatan "Perubahan berlaku setelah restart" + tombol **Restart now**.
- **Domains**: domain otomatis (read-only, salin URL); kartu "Custom domain, segera hadir".
- **Danger zone**: Pause project, Delete project (dialog, ketik slug).

### 5.9 Setup admin (`/setup`)
Checklist dengan status: DNS dashboard, DNS wildcard apps, TLS (on-demand/DNS), GitHub App, koneksi DB, agent. Tiap item ✓/✗ dengan petunjuk. Tombol **Create GitHub App** (manifest flow, `06` §8); sebelum App ada, halaman menerima token bootstrap dari installer.

## 6. Komponen

| Komponen | Catatan |
|---|---|
| `StatusBadge` | Titik berwarna + label. Queued abu, Building/Uploading/Deploying kuning berdenyut, Ready hijau, Failed merah, Canceled abu |
| `EnvBadge` | **Production** (biru muda), **Staged** (abu) |
| `FrameworkBadge` | Ikon kecil + nama |
| `ProjectCard` | §5.2 |
| `RepoRow` | §5.3 |
| `DeployTimeline` | Langkah horizontal (desktop) / vertikal (mobile), durasi per tahap |
| `LogPanel` | Mono, auto-scroll, pause/copy/wrap, virtualisasi, ANSI warna sederhana |
| `ReleaseTable`/`ReleaseCard` | Responsif |
| `ConfirmDialog` | Fokus terjebak, `Esc` menutup, teks aksi eksplisit |
| `CopyButton`, `RelativeTime` (tooltip waktu absolut), `EmptyState`, `ErrorState`, `Skeleton*` | |

## 7. State yang wajib ada

Untuk setiap daftar/halaman data: **loading** (skeleton), **empty** (ikon + CTA), **error** (pesan + Coba lagi), dan **offline** bila SSE terputus (banner kecil "Reconnecting...").

## 8. Microcopy

- Bahasa UI default Inggris, semua string lewat i18n (Indonesia menyusul).
- Nada: singkat, jelas, tanpa jargon. Error menyebut penyebab dan langkah berikutnya.
- Contoh: "Build failed at step 'Install dependencies'. Check the log below or open the run on GitHub."

## 9. Aksesibilitas

- Semua interaksi dapat dilakukan dengan keyboard; urutan fokus logis; fokus terlihat (ring `--focus-ring` 2px).
- Dialog menjebak fokus dan mengembalikannya saat tutup.
- `aria-live="polite"` untuk perubahan status dan toast.
- Ikon bermakna punya label teks; warna tidak menjadi satu-satunya penanda status (selalu ada ikon/teks).
- Hormati `prefers-reduced-motion`.
- Label form terhubung ke input; error form dibacakan.

## 10. Checklist QA UI

- [ ] 360px, 768px, 1280px tanpa layout rusak atau scroll horizontal
- [ ] Kontras teks lolos AA di dark
- [ ] Navigasi keyboard penuh, fokus terlihat
- [ ] Skeleton, empty, error ada di setiap daftar
- [ ] Log panel lancar dengan 10.000 baris
- [ ] SSE putus-sambung tidak merusak tampilan
- [ ] Bundle awal < 250 KB gzip, font disubset, LCP < 2 dtk di jaringan menengah
- [ ] Tidak ada alert/confirm bawaan browser
