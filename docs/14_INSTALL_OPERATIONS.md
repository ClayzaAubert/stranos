# 14. Instalasi dan Operasional

## 1. Kebutuhan server

| Hal | Minimum | Disarankan |
|---|---|---|
| OS | Ubuntu 22.04/24.04 atau Debian 12 (systemd) | Ubuntu 24.04 |
| CPU/RAM | 1 vCPU / 1 GB | 2 vCPU / 2 GB (untuk beberapa app Node) |
| Disk | 20 GB | 40 GB+ (release + log) |
| Arsitektur | amd64 atau arm64 | Sama dengan `target_arch` build |
| Jaringan | IP publik, port 80/443 terbuka | IPv6 opsional |
| Akses | Root/sudo | |

Perkiraan RAM idle: stranos + agent < 100 MB, MariaDB (dituning) 100-150 MB, Caddy 30-50 MB. Sisanya untuk app user.

## 2. Prasyarat sebelum instalasi

1. Dua domain dan DNS sesuai `09_DNS_DOMAINS.md` (record A dashboard, wildcard apps).
2. Akun GitHub yang akan menjadi admin (untuk allowlist).
3. Repo publik `stranos-workflows` (fork/salin dari `workflows/`) dan tag `v1`.

Token DNS/Cloudflare **tidak diperlukan** pada mode default `on_demand`. Sediakan hanya bila memilih `--tls-mode dns` (wildcard certificate).

## 3. `install.sh`

Dijalankan sebagai root: `curl -fsSL https://.../install.sh | sudo bash` (atau unduh, periksa, jalankan). Skrip bersifat **idempoten** (aman dijalankan ulang) dan menampilkan ringkasan di akhir.

Langkah:

1. **Pemeriksaan**: root, OS didukung, arsitektur, RAM ≥ 1 GB, port 80/443 kosong atau milik Caddy.
2. **Input** (interaktif atau flag/env): empat nilai inti — `DASHBOARD_DOMAIN`, `APPS_DOMAIN`, `ACME_EMAIL`, dan login GitHub admin. `WORKFLOW_REPO` default `ClayzaAubert/stranos-workflows`. Mode TLS default `on_demand`; token DNS hanya ditanya bila `--tls-mode dns`.
3. **Pemeriksaan DNS**: resolusi dashboard dan wildcard cocok dengan IP publik. Bila gagal: cetak instruksi dan berhenti (opsi `--skip-dns-check`).
4. **Paket**: `apt install mariadb-server curl jq ufw` (dan plugin DNS bila mode `dns`).
5. **User dan grup**: `stranos`; direktori `/etc/stranos`, `/var/lib/stranos`, `/srv/apps`, `/etc/stranos/env`, `/etc/caddy/apps.d`, `/opt/stranos`, `/var/backups/stranos` dengan izin sesuai `08` §4.
6. **MariaDB**: terapkan `99-stranos.cnf` (`04` §7), restart, buat database `stranos` dan user `stranos` dengan password acak, izin hanya pada database itu.
7. **Caddy**: pasang Caddy (build plugin DNS hanya untuk mode `dns`), render `/etc/caddy/stranos-apps-tls.caddy` (`on_demand` atau `dns`), tulis `Caddyfile`, unit systemd Caddy.
8. **Binary**: unduh `stranos` dan `stranos-agent` untuk arsitektur server dari rilis, **verifikasi SHA-256**, pasang di `/usr/local/bin`.
9. **Rahasia**: buat `SESSION_SECRET`, `ENCRYPTION_KEY` (32 byte acak, base64), dan `SETUP_TOKEN` sekali pakai; tulis `/etc/stranos/stranos.env` (`0640 root:stranos`).
10. **Firewall**: `ufw` 22/80/443; nftables untuk pemblokiran app (`10` §3.5).
11. **Layanan**: pasang unit `stranos`, `stranos-agent`, timer backup; `enable --now`.
12. **GitHub App**: installer tidak meminta kredensial. Bila belum ada, ia mencetak URL bootstrap `https://DASHBOARD_DOMAIN/setup?token=...`.
13. **Ringkasan**: URL dashboard, lokasi berkas, cara melihat log, langkah berikutnya.

Opsi: `--yes` (non-interaktif), `--skip-dns-check`, `--version vX.Y.Z`, `--no-ufw`, `--arch`, `--listen-addr` (default `127.0.0.1:8080`), `--skip-mariadb-tuning` bila MariaDB dipakai bersama layanan lain, `--tls-mode on_demand|dns`, dan `--setup-token TOKEN` untuk menentukan token bootstrap sendiri.

Flag lama `--github-app-id`, `--github-app-slug`, `--github-client-id`, `--github-client-secret`, `--github-webhook-secret`, `--github-private-key` tetap didukung untuk instalasi otomatis, tetapi bukan jalur yang disarankan.

## 4. Setelah instalasi

1. Buka URL bootstrap yang dicetak installer (`/setup?token=...`).
2. Klik **Create GitHub App**. GitHub menampilkan halaman konfirmasi; selesaikan. Semua kredensial dikembalikan otomatis dan disimpan terenkripsi.
3. Setelah App dibuat, login dengan akun GitHub yang ada di allowlist, lalu selesaikan checklist `/setup`.
4. Klik **Install GitHub App** pada akun/organisasi, lalu coba New Project dengan repo contoh (Next.js minimal) dan pastikan URL hidup.

Token bootstrap tidak berlaku lagi setelah App dibuat. Bila URL bootstrap hilang, ambil `SETUP_TOKEN` dari `/etc/stranos/stranos.env` selama App belum ada; setelah itu tidak diperlukan.

## 5. Struktur layanan

| Unit | Fungsi |
|---|---|
| `stranos.service` | Control plane (user `stranos`) |
| `stranos-agent.service` | Agent (root) |
| `caddy.service` | Reverse proxy/TLS |
| `mariadb.service` | Database |
| `app-<project_id>.service` | App user (dibuat agent) |
| `stranos-backup.timer` | Dump DB harian |

Urutan start: `mariadb` → `stranos-agent` → `stranos` → `caddy` (unit memakai `After=`/`Wants=` yang sesuai).

## 6. Pemantauan

| Hal | Cara |
|---|---|
| Kesehatan | `GET /healthz`, `GET /readyz` (untuk monitor eksternal, mis. UptimeRobot) |
| Log control plane | `journalctl -u stranos -f` (JSON) |
| Log agent | `journalctl -u stranos-agent -f` |
| Log app | `journalctl -u app-<project_id> -f` atau dashboard (fase 2) |
| Log Caddy | `journalctl -u caddy -f` |
| Metrik | `GET /metrics` (Prometheus, hanya `127.0.0.1`): jumlah project, release per status, durasi deploy, error OIDC, antrean |
| Sumber daya | `systemctl status app-<id>` (Memory/CPU), `df -h /srv/apps` |

Peringatan yang disarankan: disk > 80%, RAM tersedia < 15%, `/readyz` gagal > 2 menit, sertifikat < 14 hari, backup gagal.

## 7. Upgrade

1. Baca catatan rilis (migrasi/perubahan konfigurasi).
2. Backup DB (`systemctl start stranos-backup`).
3. `stranos upgrade --version vX.Y.Z` (atau ulangi `install.sh --version`): unduh dan verifikasi binary, ganti, `systemctl restart stranos-agent stranos`. Migrasi DB berjalan otomatis saat start.
4. Cek `/readyz` dan satu deploy percobaan.
5. Rollback: pasang binary versi sebelumnya; migrasi bersifat maju-saja, jadi pulihkan backup DB bila skema berubah tidak kompatibel (dicatat di rilis).

App user tetap berjalan selama upgrade (hanya Caddy dan systemd yang menyajikan).

## 8. Backup dan restore

| Data | Cara | Frekuensi |
|---|---|---|
| Database | `mariadb-dump` via timer | Harian, simpan 7 hari |
| `/etc/stranos/` | Salin terenkripsi ke luar server (termasuk `ENCRYPTION_KEY`, private key) | Setiap perubahan |
| `/srv/apps/*/shared/` | Snapshot/rsync ke luar server | Harian (data persisten app) |
| Release | Tidak perlu dibackup (bisa dibuild ulang dari git) | |

Restore server baru: pasang Stranos via `install.sh`, hentikan layanan, pulihkan `/etc/stranos/` dan dump DB, jalankan ulang; agent akan merekonsiliasi project (unit/route dibuat ulang dari DB) dan meminta redeploy untuk project yang artefaknya hilang (`POST /projects/{id}/deploy`).

## 9. Pemeliharaan rutin

- Retensi release otomatis (job harian) dan pembersihan sesi/webhook.
- `stranos doctor`: periksa DNS, TLS, DB, agent, izin file, versi Caddy/Node, ruang disk, dan ketidaksesuaian `current` vs DB.
- Pembaruan OS otomatis (`unattended-upgrades`); reboot terjadwal aman karena unit app `enable`d.
- Rotasi: `stranos rotate-keys` (enkripsi), ganti private key GitHub App bila perlu.

## 10. Troubleshooting

| Gejala | Periksa | Solusi |
|---|---|---|
| Dashboard tidak bisa dibuka | `systemctl status caddy stranos`, DNS | Perbaiki DNS/restart |
| Sertifikat wildcard gagal | `journalctl -u caddy`, token DNS | `09` §9 |
| Akses pertama subdomain lambat | Mode `on_demand` menerbitkan sertifikat saat handshake pertama | Normal; request berikutnya cepat |
| Login GitHub gagal | Callback URL di GitHub App, `state_mismatch` | Samakan URL persis dengan `DASHBOARD_DOMAIN` |
| `not_allowed` saat login | `ALLOWED_GITHUB_LOGINS` | Tambah login, restart |
| Workflow tidak terbuat | Izin App (Workflows RW), Actions aktif | Perbarui izin; user menyetujui izin baru di GitHub |
| Build jalan tapi upload 401 | `OIDC_AUDIENCE`, jam server, `WORKFLOW_ALLOWED_REFS` | Samakan audience; sinkronkan waktu |
| Upload 403 | Ref bukan branch production/`job_workflow_ref` | Pastikan workflow resmi dan branch benar |
| Deploy gagal health check | `journalctl -u app-<id>` | Pastikan app membaca `PORT`, tidak crash |
| 502 dari Caddy | Service mati/port salah | `systemctl status app-<id>`, cek snippet |
| Disk penuh | `du -sh /srv/apps/*`, log | Kurangi `RELEASES_TO_KEEP`, bersihkan log |
| Agent tidak terjangkau | `systemctl status stranos-agent`, izin socket | Restart, cek grup `stranos` |
| `/readyz` 503 | Cek `checks` di body | Perbaiki DB/agent |

## 11. Uninstall

`stranos uninstall [--purge]`: hentikan dan hapus unit app (opsional), layanan Stranos, snippet Caddy; `--purge` juga menghapus database, `/srv/apps`, `/etc/stranos`. Selalu minta konfirmasi dengan mengetik nama domain dashboard.
