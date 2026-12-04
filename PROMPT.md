# Prompt untuk AI coding agent

Taruh `README.md`, `AGENTS.md`, dan folder `docs/` di root repo, lalu salin isi di bawah garis ke agent (Claude Code, Cursor, dll).

---

Kamu adalah senior engineer. Bangun **Stranos**, platform deploy self-hosted ringan ala Vercel.

Sebelum menulis kode, baca `AGENTS.md` lalu seluruh `docs/01` sampai `docs/16` (setidaknya 01, 02, 03, 04, 05, 10 dan dokumen yang relevan dengan milestone aktif). Dokumen itu adalah spesifikasi. Jika ada celah, pilih opsi paling sederhana yang sesuai prinsip di `AGENTS.md` dan catat di `docs/16_DECISIONS.md` sebagai ADR baru.

## Ringkasan produk

1. User login GitHub (GitHub App, sekali).
2. Dashboard: tombol **New Project** membuka daftar repo, ada pencarian.
3. User memilih repo biasa. Stranos mendeteksi framework (Next.js, Nuxt, Vite/static, Go) dan meng-commit `.github/workflows/stranos.yml` yang memanggil reusable workflow milik Stranos.
4. Build jalan di GitHub Actions. Dashboard memantau status live dan log.
5. Hasil build dikirim ke server (OIDC, tanpa SSH key/secret), dijalankan sebagai service systemd, dan otomatis mendapat `https://<slug>.<APPS_DOMAIN>`.
6. Setiap deploy adalah release. User bisa promote versi tertentu ke production dan rollback instan.
7. Dua domain: `DASHBOARD_DOMAIN` (dashboard, API, webhook) dan `APPS_DOMAIN` (wildcard untuk project).

## Batasan wajib

- Go + MariaDB, Nuxt SPA (`nuxt generate`) + Nuxt UI + Tailwind di-embed ke binary. Tanpa Docker dan tanpa Node di produksi.
- UI dark, responsif 360px sampai desktop, gaya Vercel/Geist (`docs/11_UI_DESIGN.md`, `docs/12_FRONTEND_NUXT.md`).
- Platform idle < 100 MB RAM di luar MariaDB.
- Keamanan sesuai `docs/10_SECURITY.md`.

## Cara kerja

Kerjakan per milestone sesuai `docs/15_ROADMAP.md` (M1 sampai M8), berurutan. Setiap milestone punya daftar tugas dan kriteria selesai. Setelah tiap milestone:

1. Jalankan `make test` dan `make lint` sampai hijau.
2. Perbarui dokumen yang terdampak.
3. Tulis ringkasan singkat: apa yang dibuat, apa yang belum, keputusan baru.
4. Lanjut ke milestone berikutnya tanpa menunggu, kecuali benar-benar buntu.

Commit kecil dan sering dengan pesan jelas (conventional commits).

## Kriteria selesai keseluruhan

- Dari server kosong: jalankan `install.sh`, buka dashboard, login, pilih repo Next.js sederhana, klik Deploy, dan app hidup di `https://<slug>.<APPS_DOMAIN>` tanpa langkah manual lain.
- Rollback ke release sebelumnya < 5 detik.
- Dua domain bekerja sesuai `docs/09_DNS_DOMAINS.md`.
- Semua test hijau; UI lolos checklist QA di `docs/11_UI_DESIGN.md`.

Mulai dari Milestone 1.
