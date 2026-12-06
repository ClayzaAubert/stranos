# 02. Arsitektur

## 1. Komponen

```mermaid
flowchart LR
  U[Developer / Browser] -->|HTTPS| CD[Caddy<br/>dashboard block]
  V[Pengunjung] -->|HTTPS| CA[Caddy<br/>apps block + TLS]
  CD --> S[stranos<br/>control plane :8080]
  S --> DB[(MariaDB)]
  S -- unix socket --> AG[stranos-agent<br/>root, API sempit]
  AG --> SD[systemd<br/>app-PROJECT.service]
  AG --> FS[/srv/apps/.../releases/]
  AG -->|tulis snippet + reload| CA
  CA -->|reverse_proxy| SD
  CA -->|file_server| FS
  GH[GitHub] -->|webhook| CD
  GA[GitHub Actions<br/>reusable workflow] -->|upload + OIDC| CD
  S -->|App JWT / installation token| GH
```

| Komponen | Proses | Hak akses | Tugas |
|---|---|---|---|
| **stranos** | Go, user `stranos` | Non-root | UI, API, webhook, OIDC, state project/release |
| **stranos-agent** | Go, `root` | Root, socket 0660 grup `stranos` | Provision user app, tulis unit, symlink, start/stop, Caddy snippet, reload |
| **Caddy** | user `caddy` | Non-root | TLS, reverse proxy, file server |
| **MariaDB** | user `mysql` | Non-root | Database control plane |
| **App user** | systemd service | User sistem per project, sandbox | Menjalankan hasil build |

Pemisahan `stranos` (non-root) dan `stranos-agent` (root) memastikan bug di API publik tidak langsung memberi akses root.

## 2. Batas kepercayaan

| Zona | Dipercaya? | Catatan |
|---|---|---|
| Internet | Tidak | Semua input divalidasi |
| GitHub webhook | Setelah HMAC valid | Idempotensi via `delivery_id` |
| GitHub Actions upload | Setelah OIDC valid | Artefak tetap dianggap berbahaya (isi dari kode user) |
| Artefak user | **Tidak** | Diekstrak aman, dijalankan sebagai user terisolasi |
| stranos → agent | Dipercaya sebagian | Agent tetap memvalidasi semua parameter |

## 3. Alur utama: Create project dan deploy pertama

```mermaid
sequenceDiagram
  autonumber
  participant D as Developer
  participant S as stranos
  participant GH as GitHub API
  participant GA as GitHub Actions
  participant AG as stranos-agent
  D->>S: POST /api/v1/projects {repo_id, slug, branch}
  S->>GH: baca file repo (deteksi framework)
  S->>S: buat project (status pending), alokasi port
  S->>AG: provision project (user, dir, unit, route)
  S->>GH: PUT contents .github/workflows/stranos.yml
  GH-->>GA: push memicu workflow
  GA->>S: POST /ci/builds (OIDC) -> release_id
  GA->>GA: install, build, package
  GA->>S: PUT /ci/builds/{id}/artifact (OIDC)
  S->>S: validasi + ekstrak aman ke staging
  S->>AG: install + activate release
  AG->>AG: symlink current, restart, health check
  AG-->>S: ok
  S-->>D: SSE: release ready
```

## 4. Alur: push berikutnya

1. Push ke branch production memicu workflow yang sudah ada.
2. CI mendaftarkan build, build, upload artefak.
3. Jika `auto_promote = true` (default): release langsung diaktifkan. Jika `false`: release berstatus `ready` (staged) dan menunggu Promote dari dashboard.
4. Aktivasi gagal (service tidak sehat): symlink kembali ke release sebelumnya otomatis, release ditandai `failed` dengan `failure_stage = deploy`.

## 5. Alur: promote / rollback

`POST /api/v1/projects/{id}/releases/{rid}/promote` → validasi artefak masih ada → agent: ganti symlink, restart, health check → update `projects.active_release_id` dalam transaksi → SSE.

## 6. Status dari dua sumber

CI adalah sumber utama; webhook melengkapi.

| Sumber | Kegunaan |
|---|---|
| `POST /ci/builds` dan `.../events` (OIDC) | Mendaftarkan build, tahap `building`, `uploading`, kegagalan yang diketahui workflow |
| Webhook `workflow_run` | Status `queued`, build yang gagal/dibatalkan sebelum CI sempat melapor, tautan run |

Keduanya meng-upsert release dengan kunci `(project_id, gh_run_id, gh_run_attempt)` sehingga tidak terjadi duplikat.

## 7. Tata letak disk

```
/usr/local/bin/stranos, stranos-agent
/etc/stranos/stranos.env                  # konfigurasi (0640 root:stranos)
/etc/stranos/stranos.env                   # env platform (0640 root:stranos)
# Kredensial GitHub App hasil manifest disimpan terenkripsi di tabel `settings`.
# /etc/stranos/github-app.pem hanya untuk override manual.
/etc/stranos/env/<project_id>.env         # env app (0600 root:root)
/etc/caddy/Caddyfile
/etc/caddy/apps.d/<project_id>.caddy      # snippet route per project
/etc/systemd/system/app-<project_id>.service
/var/lib/stranos/staging/                 # ekstraksi sementara (stranos)
/var/lib/stranos/logs/<release_id>.log[.gz]
/var/lib/mysql/                           # data MariaDB
/var/backups/stranos/                     # dump terjadwal
/opt/stranos/node/<versi>/                # runtime Node per versi
/srv/apps/<project_id>/releases/<release_id>/   # immutable
/srv/apps/<project_id>/current -> releases/<release_id>
/srv/apps/<project_id>/shared/            # data persisten (writable oleh app)
/run/stranos/agent.sock                   # unix socket agent
```

## 8. Konkurensi dan konsistensi

- Satu operasi deploy aktif per project (mutex per `project_id` via `GET_LOCK('deploy:<id>', 0)`).
- Aktivasi adalah operasi idempoten: menjalankan ulang aktivasi untuk release yang sama aman.
- State release berubah hanya lewat fungsi state machine (lihat `04_DATABASE.md` §4), tidak lewat UPDATE bebas.
- Agent menulis file secara atomik (tulis ke temp, `rename`).

## 9. Kegagalan dan pemulihan

| Kegagalan | Perilaku |
|---|---|
| Build gagal | Release `failed` (stage `build`), live release tidak berubah |
| Upload gagal/terpotong | Hash tidak cocok → `failed` (stage `upload`) |
| Service tidak sehat | Rollback otomatis ke release sebelumnya, `failed` (stage `deploy`) |
| Agent tidak tersedia | Deploy ditunda dan dicoba ulang (backoff), alert di log |
| stranos restart saat deploy | Saat start, rekonsiliasi: release `deploying` dicek ulang ke agent |
| MariaDB down | `/readyz` gagal, API mengembalikan 503, app user tetap berjalan |

App user tidak bergantung pada control plane atau MariaDB saat berjalan; hanya Caddy dan systemd.

## 10. Skalabilitas

Satu server. Batas praktis ditentukan RAM (jumlah app Node berjalan) dan CPU. Port app dialokasikan dari rentang `20000-29999`. Multi-server tidak termasuk fase awal; lapisan `agentclient` dibuat sebagai interface agar kelak dapat menunjuk ke agent di server lain.
