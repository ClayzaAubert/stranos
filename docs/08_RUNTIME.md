# 08. Runtime: systemd, Caddy, Agent

Bagian ini menjelaskan bagaimana hasil build dijalankan di server tanpa Docker.

## 1. Model eksekusi per project

| Runtime | Cara berjalan | Proses |
|---|---|---|
| `node` | Service systemd menjalankan `node` dari `/opt/stranos/node/<versi>/bin/node` | Ada, bind `127.0.0.1:<port>` |
| `binary` | Service systemd menjalankan binary di dalam release | Ada, bind `127.0.0.1:<port>` |
| `static` | Caddy `file_server` langsung dari folder release | Tidak ada proses app |

Satu project = satu user sistem `app-<project_id>` (tanpa shell, tanpa home) dan satu unit `app-<project_id>.service`. Hanya **satu release yang berjalan** per project (production); promote/rollback menukar release itu (lihat `16_DECISIONS.md` ADR-009).

## 2. Alokasi port

- Rentang `PORT_RANGE_START`-`PORT_RANGE_END` (default `20000-29999`).
- Dialokasikan saat project dibuat: ambil port terendah yang bebas dari kolom `projects.port` (UNIQUE), ulangi bila terjadi bentrok. Verifikasi juga port tidak sedang dipakai (`net.Listen` uji) di host.
- Port bersifat tetap selama project hidup, sehingga snippet Caddy tidak berubah antar release.
- App wajib membaca `PORT` dan `HOST` (atau varian framework). Bind ke `127.0.0.1` saja; Caddy yang membuka ke publik.

## 3. Unit systemd (template)

Dihasilkan oleh `internal/agent/systemd` dari template berikut dan **diuji dengan golden file**.

```ini
# /etc/systemd/system/app-<project_id>.service  (dibuat oleh stranos-agent, jangan edit manual)
[Unit]
Description=Stranos app <slug> (<project_id>)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=app-<project_id>
Group=app-<project_id>
WorkingDirectory=/srv/apps/<project_id>/current
EnvironmentFile=/etc/stranos/env/<project_id>.env
Environment=PORT=<port>
Environment=HOST=127.0.0.1
Environment=HOSTNAME=127.0.0.1
Environment=NODE_ENV=production
ExecStart=<cmd dari manifest, node diganti path absolut>
Restart=always
RestartSec=2
StartLimitIntervalSec=60
StartLimitBurst=5
TimeoutStopSec=15
KillMode=control-group
SyslogIdentifier=app-<project_id>

# Isolasi
NoNewPrivileges=true
PrivateTmp=true
PrivateDevices=true
ProtectSystem=strict
ProtectHome=true
ProtectProc=invisible
ProcSubset=pid
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictSUIDSGID=true
RestrictRealtime=true
RestrictNamespaces=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
LockPersonality=true
CapabilityBoundingSet=
AmbientCapabilities=
SystemCallArchitectures=native
SystemCallFilter=@system-service
SystemCallFilter=~@privileged @resources
UMask=0077
ReadWritePaths=/srv/apps/<project_id>/shared

# Batas sumber daya
MemoryHigh=<memory_mb*0.9>M
MemoryMax=<memory_mb>M
CPUQuota=<cpu_percent>%
TasksMax=256
LimitNOFILE=4096

[Install]
WantedBy=multi-user.target
```

Catatan:
- **Jangan** memakai `MemoryDenyWriteExecute=true` untuk Node (V8 JIT membutuhkan memori eksekusi tulis). Untuk binary Go statis boleh diaktifkan.
- Default batas: `memory_mb=512`, `cpu_percent=100`; dapat diubah admin per project.
- `EnvironmentFile` dibaca systemd sebagai root sebelum turun hak, sehingga file env boleh `0600 root:root`.
- Setelah menulis unit: `systemctl daemon-reload`, lalu `enable --now` (provision) atau `restart` (activate).
- Perintah `cmd[0] == "node"` diganti `/opt/stranos/node/<versi>/bin/node`. Binary relatif diperlakukan `/srv/apps/<id>/current/<path>`.

## 4. Direktori dan kepemilikan

| Path | Pemilik | Mode | Catatan |
|---|---|---|---|
| `/srv/apps/<id>/` | `root:app-<id>` | 0750 | |
| `/srv/apps/<id>/releases/<rid>/` | `root:app-<id>` | 0750 (read-only bagi app) | Isi **tidak bisa ditulis** oleh app |
| `/srv/apps/<id>/current` | symlink | | Diganti atomik |
| `/srv/apps/<id>/shared/` | `app-<id>:app-<id>` | 0700 | Satu-satunya tempat tulis app (di-bind via `ReadWritePaths`) |
| `/etc/stranos/env/<id>.env` | `root:root` | 0600 | |

Dengan release read-only, app yang disusupi tidak dapat mengubah kodenya sendiri secara persisten.

## 5. Caddy

### 5.1 Caddyfile utama (`deploy/Caddyfile.tmpl`)

```caddy
{
    email {$ACME_EMAIL}
    on_demand_tls {
        ask http://{$LISTEN_ADDR}/internal/tls/ask
    }
    # admin API hanya lokal (default 127.0.0.1:2019)
}

# Dashboard
{$DASHBOARD_DOMAIN} {
    encode zstd gzip
    header {
        Strict-Transport-Security "max-age=31536000; includeSubDomains"
        X-Content-Type-Options "nosniff"
        X-Frame-Options "DENY"
        Referrer-Policy "strict-origin-when-cross-origin"
        Content-Security-Policy "default-src 'self'; img-src 'self' https://avatars.githubusercontent.com data:; style-src 'self' 'unsafe-inline'; script-src 'self' 'sha256-tYCcUbFfjZ9QESuTWESGWrFg2SmiEdyD2MYUfRWUgK0='; connect-src 'self'; frame-ancestors 'none'"
    }
    @upload path /api/v1/ci/builds/*/artifact
    request_body @upload {
        max_size 220MB
    }
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1          # SSE tanpa buffering
        transport http {
            read_timeout 10m       # upload artefak
        }
    }
}

# Aset SPA, API, SSE, dan webhook dilayani oleh proses yang sama.
# Sertifikat dashboard diterbitkan otomatis oleh Caddy (HTTP/TLS-ALPN).

# Subdomain otomatis project
*.{$APPS_DOMAIN} {
    # Di-render installer: on_demand (default) atau DNS-01 wildcard.
    import /etc/caddy/stranos-apps-tls.caddy
    encode zstd gzip
    header -Server
    import /etc/caddy/apps.d/*.caddy
    handle {
        respond "Not found" 404
    }
}
```

### 5.2 Snippet per project (`/etc/caddy/apps.d/<project_id>.caddy`)

Node/binary:

```caddy
@p_<project_id> host <slug>.{$APPS_DOMAIN}
handle @p_<project_id> {
    reverse_proxy 127.0.0.1:<port>
}
```

Static:

```caddy
@p_<project_id> host <slug>.{$APPS_DOMAIN}
handle @p_<project_id> {
    root * /srv/apps/<project_id>/current
    # SPA: rute klien jatuh ke index.html
    try_files {path} {path}/ /index.html
    file_server
}
```

Project di-pause: snippet diganti respons `503 "This project is paused"`.

### 5.3 Reload

1. Agent menulis snippet ke file sementara lalu `rename` (atomik).
2. `caddy validate --config /etc/caddy/Caddyfile`. Jika gagal: hapus snippet baru, kembalikan yang lama, kembalikan error ke control plane.
3. `systemctl reload caddy` (reload graceful, koneksi aktif tidak putus).
4. Reload digabung (debounce 500 ms) bila banyak project berubah bersamaan.

Alternatif jangka panjang: memakai Caddy Admin API (`POST /load` / `PATCH /config/...`) agar tanpa file; ditunda hingga ada kebutuhan.

### 5.4 TLS

Sertifikat wildcard `*.APPS_DOMAIN` lewat DNS challenge (lihat `09_DNS_DOMAINS.md`). Satu sertifikat melayani semua subdomain, jadi tidak ada batasan rate Let's Encrypt per project dan subdomain baru langsung ber-HTTPS.

## 6. Node runtime

- Agent mengelola Node di `/opt/stranos/node/<versi-lengkap>/` (mis. `v22.12.0`).
- `POST /v1/node/ensure {version:"22"}`: resolve mayor ke rilis LTS terbaru dari `https://nodejs.org/dist/index.json` (cache 24 jam), unduh tarball resmi untuk arsitektur server, **verifikasi SHA-256 dari `SHASUMS256.txt`**, ekstrak, buat symlink mayor `/opt/stranos/node/22 -> v22.12.0`.
- Unit memakai symlink mayor sehingga pembaruan patch tidak mengubah unit; app mengambil patch baru saat restart.
- Hanya versi mayor yang didukung upstream (LTS aktif) yang diizinkan.
- Host membutuhkan akses keluar ke `nodejs.org` (jaringan install/upgrade saja, bukan runtime).

## 7. Agent (`stranos-agent`)

**Tugas**: provision, install release, activate, env, start/stop/restart, status, log, teardown, Node ensure, Caddy reload.
**Bukan tugas**: menerima perintah shell bebas, mengunduh artefak, berbicara ke internet (kecuali Node ensure).

Aturan implementasi:
- Mendengarkan `/run/stranos/agent.sock` (mode 0660, grup `stranos`); satu-satunya antarmuka.
- Semua path dibangun dari ID ber-format ULID yang divalidasi `^[0-9A-HJKMNP-TV-Z]{26}$`, tidak pernah dari input mentah.
- Nama user sistem dan unit diturunkan dari ID, bukan dari nama/slug.
- Operasi file memakai `openat`/`O_NOFOLLOW` dan verifikasi bahwa target berada di bawah `APPS_ROOT`.
- Tidak mengekstrak arsip. `install` hanya menyalin pohon staging yang sudah divalidasi, menolak symlink yang keluar dari akar release, dan mengatur kepemilikan.
- Serialisasi per project (mutex) agar tidak ada dua operasi tulis bersamaan.
- Log setiap perintah (tanpa isi env) ke journald dengan `SyslogIdentifier=stranos-agent`.
- Dijalankan oleh unit dengan hardening:

```ini
[Service]
ExecStart=/usr/local/bin/stranos-agent
User=root
RuntimeDirectory=stranos
RuntimeDirectoryMode=0750
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
NoNewPrivileges=true
ReadWritePaths=/srv/apps /etc/stranos/env /etc/caddy/apps.d /etc/systemd/system /opt/stranos /run/stranos
CapabilityBoundingSet=CAP_CHOWN CAP_FOWNER CAP_DAC_OVERRIDE CAP_SETUID CAP_SETGID CAP_KILL
Restart=on-failure
```

## 8. Siklus hidup project di runtime

| Peristiwa | Tindakan agent |
|---|---|
| Provision | Buat user+group, `/srv/apps/<id>/{releases,shared}`, env kosong, unit (belum start), snippet route |
| Install release | Salin pohon ke `releases/<rid>` |
| Activate | Unit sesuai manifest → symlink → restart → health check (rollback bila gagal) |
| Update env | Tulis env atomik; `restart` bila diminta |
| Pause | `systemctl stop` + nonaktifkan `enable`; route 503 |
| Resume | `enable --now`; route normal |
| Delete | stop, disable, hapus unit, snippet, env, direktori, user; reload daemon dan Caddy |
| Retensi | Hapus `releases/<rid>` lama (bukan yang `current`) |

## 9. Rekonsiliasi saat start

Saat `stranos` start: untuk setiap project `active`, bandingkan `active_release_id` dengan symlink `current` dan status unit dari agent; bila berbeda, catat peringatan dan (opsional, `RECONCILE=repair`) perbaiki. Release yang tertinggal `deploying` > 10 menit dinilai ulang: cek `status` agent lalu set `ready` atau `failed`.

## 10. Observabilitas runtime

- Status service: `GET /v1/projects/{id}/status`.
- Log app: `journalctl -u app-<id> -o json`; tampil di dashboard (fase 2) lewat endpoint agent `logs`, dibatasi 1000 baris per permintaan.
- Penggunaan sumber daya: baca `MemoryCurrent`, `CPUUsageNSec` dari systemd dan ditampilkan di halaman project.
