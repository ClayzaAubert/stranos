# 13. Konfigurasi

Semua konfigurasi dari environment variable, biasanya dimuat dari `/etc/stranos/stranos.env` oleh systemd (`EnvironmentFile`). Aplikasi memvalidasi saat start dan **menolak start** bila ada yang wajib namun kosong atau tidak valid, dengan pesan jelas.

## 1. Umum

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `STRANOS_ENV` | Tidak | `production` | `production` atau `development` |
| `LISTEN_ADDR` | Tidak | `127.0.0.1:8080` | Alamat control plane; installer dapat mengubahnya lewat `--listen-addr` bila port 8080 sudah dipakai |
| `LOG_LEVEL` | Tidak | `info` | `debug`, `info`, `warn`, `error` |
| `DATA_DIR` | Tidak | `/var/lib/stranos` | Staging dan log build |
| `STAGING_DIR` | Tidak | `$DATA_DIR/staging` | |
| `BUILD_LOG_DIR` | Tidak | `$DATA_DIR/logs` | |

## 2. Domain

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `DASHBOARD_DOMAIN` | Ya | | Mis. `dash.contohmu.com` |
| `APPS_DOMAIN` | Ya | | Mis. `contohapp.dev`; tidak boleh berada di bawah/sama dengan dashboard |
| `PUBLIC_IP` | Ya | | IPv4 server (untuk pemeriksaan DNS) |
| `PUBLIC_IPV6` | Tidak | | |
| `ACME_EMAIL` | Ya | | Email akun sertifikat |
| `DNS_PROVIDER` | Ya | `cloudflare` | Nama plugin `caddy-dns` |
| `DNS_API_TOKEN` | Ya | | Token DNS untuk zona `APPS_DOMAIN` |
| `RESERVED_SLUGS_EXTRA` | Tidak | | Tambahan slug reserved (koma) |

## 3. Database

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `DB_DSN` | Ya | | `stranos:PASS@unix(/run/mysqld/mysqld.sock)/stranos?parseTime=true&loc=UTC&charset=utf8mb4&timeout=5s` |
| `DB_MAX_OPEN` | Tidak | `20` | |
| `DB_MAX_IDLE` | Tidak | `5` | |
| `DB_AUTO_MIGRATE` | Tidak | `true` | Jalankan `goose up` saat start |

## 4. Keamanan dan akses

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `SESSION_SECRET` | Ya | | ≥ 32 byte, base64; penandatanganan cookie/CSRF |
| `ENCRYPTION_KEY` | Ya | | 32 byte, base64; enkripsi env var dan token |
| `ENCRYPTION_KEY_PREV` | Tidak | | Kunci lama untuk rotasi |
| `ALLOWED_GITHUB_LOGINS` | Ya* | | Daftar login (koma). *Wajib kecuali `ALLOW_PUBLIC_SIGNUP=true` |
| `ALLOW_PUBLIC_SIGNUP` | Tidak | `false` | Izinkan siapa pun login |
| `ADMIN_GITHUB_LOGINS` | Tidak | login pertama di allowlist | Admin |
| `SESSION_TTL_HOURS` | Tidak | `168` | |
| `DEV_FAKE_LOGIN` | Tidak | `false` | Hanya `development` |

## 5. GitHub

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `GITHUB_APP_ID` | Ya | | |
| `GITHUB_APP_SLUG` | Ya | | Dipakai untuk URL instalasi |
| `GITHUB_CLIENT_ID` | Ya | | |
| `GITHUB_CLIENT_SECRET` | Ya | | |
| `GITHUB_PRIVATE_KEY_PATH` | Ya | `/etc/stranos/github-app.pem` | |
| `GITHUB_WEBHOOK_SECRET` | Ya | | |
| `OIDC_AUDIENCE` | Ya | `https://$DASHBOARD_DOMAIN` | Audience token OIDC |
| `WORKFLOW_REPO` | Ya | | Mis. `ClayzaAubert/stranos-workflows` |
| `WORKFLOW_FILE` | Tidak | `build.yml` | |
| `WORKFLOW_VERSION` | Tidak | `v1` | Ref yang ditulis ke workflow user |
| `WORKFLOW_ALLOWED_REFS` | Tidak | `^refs/tags/v1(\.[0-9]+){0,2}$` | Regex ref `job_workflow_ref` yang diterima |

## 6. Pipeline dan runtime

| Variabel | Wajib | Default | Keterangan |
|---|---|---|---|
| `AGENT_SOCKET` | Tidak | `/run/stranos/agent.sock` | |
| `APPS_ROOT` | Tidak | `/srv/apps` | |
| `ENV_DIR` | Tidak | `/etc/stranos/env` | |
| `CADDY_SNIPPETS_DIR` | Tidak | `/etc/caddy/apps.d` | |
| `NODE_DIR` | Tidak | `/opt/stranos/node` | |
| `TARGET_ARCH` | Tidak | otomatis | `amd64` atau `arm64` |
| `PORT_RANGE_START` / `PORT_RANGE_END` | Tidak | `20000` / `29999` | |
| `MAX_ARTIFACT_MB` | Tidak | `200` | Ukuran `.tar.gz` |
| `MAX_EXTRACTED_MB` | Tidak | `1024` | Ukuran terekstrak |
| `MAX_FILES` | Tidak | `100000` | |
| `RELEASES_TO_KEEP` | Tidak | `5` | Per project |
| `MAX_PROJECTS_PER_USER` | Tidak | `10` | |
| `DEFAULT_MEMORY_MB` | Tidak | `512` | Batas per app |
| `DEFAULT_CPU_PERCENT` | Tidak | `100` | |
| `HEALTHCHECK_TIMEOUT_S` | Tidak | `30` | |
| `RECONCILE` | Tidak | `report` | `off`, `report`, `repair` |
| `BACKUP_DIR` | Tidak | `/var/backups/stranos` | |

## 7. Berkas konfigurasi

```
/etc/stranos/stranos.env       # 0640 root:stranos
/etc/stranos/github-app.pem    # 0640 root:stranos
/etc/stranos/env/<id>.env      # 0600 root:root (dibuat agent)
/etc/caddy/Caddyfile           # dari deploy/Caddyfile.tmpl
```

Contoh `stranos.env` (nilai dummy):

```
STRANOS_ENV=production
DASHBOARD_DOMAIN=dash.contohmu.com
APPS_DOMAIN=contohapp.dev
PUBLIC_IP=203.0.113.10
ACME_EMAIL=admin@contohmu.com
DNS_PROVIDER=cloudflare
DNS_API_TOKEN=cf_xxxxxxxxx

DB_DSN=stranos:CHANGEME@unix(/run/mysqld/mysqld.sock)/stranos?parseTime=true&loc=UTC&charset=utf8mb4&timeout=5s
SESSION_SECRET=base64-32-bytes
ENCRYPTION_KEY=base64-32-bytes
ALLOWED_GITHUB_LOGINS=octocat

GITHUB_APP_ID=123456
GITHUB_APP_SLUG=stranos-app
GITHUB_CLIENT_ID=Iv1.xxxxxxxx
GITHUB_CLIENT_SECRET=xxxxxxxx
GITHUB_PRIVATE_KEY_PATH=/etc/stranos/github-app.pem
GITHUB_WEBHOOK_SECRET=xxxxxxxx
OIDC_AUDIENCE=https://dash.contohmu.com
WORKFLOW_REPO=ClayzaAubert/stranos-workflows
```

## 8. Validasi saat start (ringkas)

- Domain tidak tumpang tindih; format hostname valid.
- `SESSION_SECRET`/`ENCRYPTION_KEY` panjang benar.
- File private key ada dan dapat diparse.
- Koneksi DB berhasil dan migrasi sesuai versi.
- Socket agent dapat dijangkau (peringatan, bukan fatal, agar UI `/setup` tetap hidup).
- `STRANOS_ENV=production` menolak `DEV_FAKE_LOGIN=true`.
