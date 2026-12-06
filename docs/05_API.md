# 05. Spesifikasi API

Dokumen ini adalah kontrak antara frontend, CI, GitHub, dan agent. Perubahan harus mengubah dokumen ini lebih dulu.

## 1. Konvensi

| Aspek | Aturan |
|---|---|
| Base URL | `https://DASHBOARD_DOMAIN` |
| Versi | Prefiks `/api/v1` untuk API JSON |
| Format | JSON UTF-8, `Content-Type: application/json` (kecuali upload dan SSE) |
| Nama field | `snake_case` |
| ID | ULID string (26 char) |
| Waktu | ISO 8601 UTC, mis. `2026-12-05T08:30:12.123Z` |
| Request ID | Header respons `X-Request-Id` (dibuat server bila tidak dikirim) |
| Kompresi | gzip/zstd dinegosiasi oleh Caddy |

### 1.1 Autentikasi per kelompok endpoint

| Kelompok | Prefiks | Mekanisme |
|---|---|---|
| Publik | `/healthz`, `/readyz`, `/auth/*`, `/github/installed` | Tidak perlu / alur OAuth |
| Dashboard API | `/api/v1/*` (selain `/ci`) | Cookie sesi `stranos_session` (HttpOnly, Secure, SameSite=Lax) + header `X-CSRF-Token` untuk `POST/PUT/PATCH/DELETE` |
| CI API | `/api/v1/ci/*` | `Authorization: Bearer <GitHub OIDC token>` (lihat `06_GITHUB_INTEGRATION.md` §6) |
| Webhook | `/webhooks/github` | Header `X-Hub-Signature-256` (HMAC-SHA256) |
| Agent API | unix socket `AGENT_SOCKET` | Izin file socket (0660, grup `stranos`) |

`X-CSRF-Token` nilainya diambil dari `GET /api/v1/me` (`csrf_token`) dan juga cookie `stranos_csrf` (double submit).

### 1.2 Format error

```json
{
  "error": {
    "code": "slug_taken",
    "message": "Slug 'blog' sudah dipakai.",
    "details": { "field": "slug" },
    "request_id": "01JF6Z6Q3X9T8K5V2M7N4P1R0S"
  }
}
```

| HTTP | `code` | Arti |
|---|---|---|
| 400 | `bad_request` | JSON/parameter tidak valid |
| 401 | `unauthorized` | Tidak ada/kedaluwarsa sesi |
| 401 | `oidc_invalid` | Token OIDC gagal verifikasi |
| 403 | `forbidden` | Tidak berhak (bukan pemilik, tidak di allowlist, CSRF salah) |
| 404 | `not_found` | Resource tidak ada atau bukan milik user |
| 409 | `slug_taken` / `conflict` | Bentrok data |
| 409 | `release_not_deployable` | Release tidak bisa di-promote |
| 413 | `payload_too_large` | Artefak melebihi batas |
| 422 | `validation_failed` | Validasi field (lihat `details`) |
| 422 | `slug_reserved` | Slug termasuk daftar reserved |
| 422 | `framework_unsupported` | Framework tidak terdeteksi/didukung |
| 422 | `artifact_invalid` | Arsip/manifest tidak valid |
| 422 | `limit_reached` | Batas project per user tercapai |
| 429 | `rate_limited` | Terlalu banyak request (`Retry-After` diset) |
| 502 | `github_error` | Kegagalan dari GitHub API |
| 503 | `unavailable` | DB/agent tidak tersedia |
| 500 | `internal` | Kesalahan server (detail hanya di log) |

### 1.3 Paginasi

Cursor-based: `?limit=20&cursor=<opaque>` (maks `limit` 100).

```json
{ "data": [ ... ], "next_cursor": "eyJpZCI6Li4ufQ" }
```

`next_cursor` bernilai `null` bila habis.

### 1.4 Rate limit

| Target | Batas |
|---|---|
| `/auth/*` | 10 req/menit/IP |
| Dashboard API | 120 req/menit/user |
| `POST /projects` | 10 req/jam/user |
| CI API | 60 req/menit/project |
| Upload artefak | 1 aktif per project |

## 2. Auth dan sesi

### `GET /auth/github/login`
Membuat `state` acak (cookie `stranos_oauth_state`, 10 menit) lalu redirect `302` ke halaman otorisasi GitHub. Query opsional `?next=/projects/new` (hanya path relatif).

### `GET /auth/github/callback?code=&state=`
Verifikasi `state`, tukar `code` ke token user, ambil `GET /user`, cek allowlist (`ALLOWED_GITHUB_LOGINS`), upsert user, buat sesi, set cookie, redirect ke `next` atau `/`.
Gagal: redirect ke `/login?error=<kode>` (`denied`, `not_allowed`, `state_mismatch`, `github_error`).

### `GET /github/installed?installation_id=&setup_action=`
Setup URL GitHub App. Menyinkronkan installation ke DB, mengaitkan dengan user, redirect ke `/projects/new`.

### `POST /auth/logout`
Hapus sesi dan cookie. `204`.

## 3. Sistem

### `GET /healthz` → `200 {"status":"ok"}` (proses hidup)
### `GET /readyz` → `200` bila DB dan agent dapat dijangkau, selain itu `503`
```json
{ "status": "ok", "checks": { "db": "ok", "agent": "ok" } }
```

### `GET /api/v1/system/info`
```json
{
  "version": "0.1.0",
  "dashboard_domain": "dash.contohmu.com",
  "apps_domain": "contohapp.dev",
  "github_app_slug": "stranos-app",
  "github_configured": true,
  "limits": { "max_projects": 10, "max_artifact_mb": 200 },
  "frameworks": ["nextjs", "nuxt", "static", "go"]
}
```

### `GET /api/v1/system/setup-status` (admin)
Dipakai halaman `/setup`.
```json
{ "checks": [
  { "id": "dns_dashboard", "ok": true },
  { "id": "dns_apps_wildcard", "ok": false, "hint": "Tambahkan record A * untuk contohapp.dev" },
  { "id": "tls", "ok": true }, { "id": "github_app", "ok": true },
  { "id": "db", "ok": true }, { "id": "agent", "ok": true }
] }
```

### `GET /internal/tls/ask?domain=<host>` (hanya `127.0.0.1`)
Dipakai Caddy untuk on-demand TLS (lihat `09` §3). `200` bila host adalah subdomain project yang ada atau domain custom terverifikasi, selain itu `404`.

### `GET /api/v1/setup/github-app`
Mengembalikan manifest GitHub App dan target form. Sebelum App ada, wajib menyertakan token bootstrap lewat header `X-Setup-Token` (atau query `token`) yang dicetak installer. Setelah App ada, wajib sesi admin.
```json
{
  "post_url": "https://github.com/settings/apps/new?state=...",
  "manifest": { "name": "Stranos", "redirect_url": "https://dash.contohmu.com/setup/github-app/callback", "...": "..." },
  "state": "nonce.expiry.signature",
  "bootstrap": true
}
```

### `POST /api/v1/setup/github-app`
Menukar `code` manifest dengan kredensial App (`POST /app-manifests/{code}/conversions`), menyimpannya terenkripsi, lalu mengonfigurasi klien GitHub tanpa restart. Body `{"code":"...","state":"..."}`. `state` membuktikan token bootstrap (sekali pakai) atau sesi admin + CSRF. Mengembalikan `{"slug":"stranos-app","install_url":"https://github.com/apps/.../installations/new"}`.

### `GET /metrics` (hanya `127.0.0.1`)
Metrik Prometheus (lihat `14` §6).

## 4. Pengguna dan GitHub

### `GET /api/v1/me`
```json
{
  "id": "01JF...", "login": "octocat", "name": "The Octocat",
  "avatar_url": "https://avatars.githubusercontent.com/u/1?v=4",
  "role": "admin", "csrf_token": "Zm9v..."
}
```

### `GET /api/v1/installations`
Installation GitHub App yang dapat diakses user.
```json
{ "data": [ { "id": "01JF...", "account_login": "octocat", "account_type": "User", "repository_selection": "selected" } ],
  "install_url": "https://github.com/apps/stranos-app/installations/new" }
```
Jika `data` kosong, UI menampilkan tombol ke `install_url`.

### `GET /api/v1/repos?installation_id=&q=&cursor=&limit=`
Repo yang diizinkan GitHub App (diambil lewat token user, `GET /user/installations/{id}/repositories`).
```json
{
  "data": [{
    "repo_id": 123456789, "full_name": "octocat/blog", "private": true,
    "default_branch": "main", "pushed_at": "2026-12-04T10:11:12Z",
    "owner_avatar_url": "https://...", "project_id": null
  }],
  "next_cursor": null
}
```
`project_id` terisi bila repo sudah menjadi project.

### `POST /api/v1/projects/detect`
Pratinjau deteksi tanpa membuat apa pun.
```json
// request
{ "repo_id": 123456789, "branch": "main" }
// response 200
{
  "framework": "nextjs", "runtime_kind": "node",
  "confidence": "high",
  "suggested": { "name": "blog", "slug": "blog", "node_version": "22", "package_manager": "pnpm",
                 "install_command": "pnpm install --frozen-lockfile", "build_command": "pnpm build" },
  "warnings": [ "next.config.js belum memakai output: 'standalone' (akan diatur otomatis saat build)" ]
}
```
Jika tidak dikenali: `422 framework_unsupported`.

### `GET /api/v1/slugs/check?slug=blog`
```json
{ "slug": "blog", "available": false, "reason": "taken", "suggestion": "blog-x4k2" }
```
`reason`: `taken`, `reserved`, `invalid`.

## 5. Projects

Objek project:
```json
{
  "id": "01JF...", "name": "blog", "slug": "blog",
  "url": "https://blog.contohapp.dev",
  "repo": { "id": 123456789, "full_name": "octocat/blog", "private": true },
  "framework": "nextjs", "runtime_kind": "node",
  "production_branch": "main", "auto_promote": true,
  "status": "active",
  "build_config": { "node_version": "22", "install_command": null, "build_command": null, "root_directory": "" },
  "active_release": { "id": "01JF...", "number": 7, "commit_sha": "a1b2c3d", "commit_message": "fix: header", "activated_at": "..." },
  "latest_release": { "id": "01JF...", "number": 8, "status": "building" },
  "created_at": "...", "updated_at": "..."
}
```

### `POST /api/v1/projects`
```json
// request
{
  "repo_id": 123456789, "name": "blog", "slug": "blog",
  "production_branch": "main", "framework": "nextjs",
  "build_config": { "node_version": "22" },
  "auto_promote": true,
  "env": [ { "key": "DATABASE_URL", "value": "mysql://...", "target": "runtime" } ]
}
// response 201: objek project (status "provisioning")
```
Efek: validasi (slug, limit, repo milik installation user, repo belum jadi project) → alokasi port → provision di agent → commit workflow → project `active` (atau `pending_merge` bila branch diproteksi dan PR dibuat). Respons segera setelah baris DB dibuat; kemajuan lewat SSE.

### `GET /api/v1/projects?cursor=&limit=&q=`
Daftar project milik user (objek ringkas + `active_release` dan `latest_release`).

### `GET /api/v1/projects/{id}`
Objek project lengkap.

### `PATCH /api/v1/projects/{id}`
Field yang boleh diubah: `name`, `production_branch`, `auto_promote`, `build_config`, `framework` (memicu pembaruan workflow). `slug` tidak dapat diubah di MVP.

### `DELETE /api/v1/projects/{id}`
Body `{"confirm":"blog"}` (harus sama dengan slug). Teardown: stop service, hapus unit/route/direktori/user sistem, hapus workflow dari repo (best-effort lewat PR/commit), hapus baris DB. `202` lalu SSE; `204` saat selesai.

### `POST /api/v1/projects/{id}/deploy`
Redeploy manual: memicu `workflow_dispatch` untuk branch production. `202 {"queued": true}`.

### `POST /api/v1/projects/{id}/pause` dan `/resume`
Stop/start service (static: route dinonaktifkan/diaktifkan). `204`.

## 6. Releases

Objek release:
```json
{
  "id": "01JF...", "project_id": "01JF...", "number": 8,
  "status": "ready", "is_live": false, "is_staged": true,
  "failure_stage": null, "failure_reason": null,
  "commit": { "sha": "a1b2c3d4e5f6...", "message": "fix: header", "author": "octocat" },
  "ref": "refs/heads/main",
  "run": { "id": 987654321, "attempt": 1, "url": "https://github.com/octocat/blog/actions/runs/987654321" },
  "artifact": { "size": 18234567, "sha256": "..." },
  "purged": false,
  "created_at": "...", "started_at": "...", "finished_at": "...", "activated_at": null,
  "durations": { "build_s": 72, "upload_s": 4, "deploy_s": 3 }
}
```

### `GET /api/v1/projects/{id}/releases?cursor=&limit=&status=`
Terbaru dulu.

### `GET /api/v1/releases/{rid}`
Objek release.

### `GET /api/v1/releases/{rid}/events?after=<event_id>`
Riwayat event (timeline).
```json
{ "data": [ { "id": 101, "stage": "build", "level": "info", "message": "Install dependencies", "created_at": "..." } ] }
```

### `GET /api/v1/releases/{rid}/logs?offset=0`
Isi log build (teks biasa, `text/plain`), header `X-Log-Offset` untuk melanjutkan. Untuk streaming gunakan SSE (§8).

### `POST /api/v1/projects/{id}/releases/{rid}/promote`
Menjadikan release live (juga dipakai untuk rollback).
`202 {"release_id":"...","status":"deploying"}`. Hasil akhir lewat SSE.
Error: `409 release_not_deployable` (artefak dipurge, status tidak sesuai, sudah live).

### `POST /api/v1/releases/{rid}/cancel`
Membatalkan build yang masih `queued/building` (memanggil GitHub `POST /actions/runs/{id}/cancel`). `202`.

## 7. Environment variable

Nilai tidak pernah dikembalikan dalam teks biasa kecuali lewat endpoint reveal.

### `GET /api/v1/projects/{id}/env`
```json
{ "data": [ { "key": "DATABASE_URL", "target": "runtime", "updated_at": "...", "value_preview": "mysql://••••" } ] }
```

### `PUT /api/v1/projects/{id}/env`
Mengganti/menambah banyak variabel sekaligus (upsert). Body: `{"set":[{"key":"A","value":"1","target":"runtime"}],"delete":["OLD"]}`. Validasi: key `^[A-Za-z_][A-Za-z0-9_]*$`, nilai ≤ 8 KB, tidak boleh diawali `STRANOS_` atau sama dengan `PORT`/`HOST`. Perubahan baru berlaku setelah **restart/redeploy**; respons menyertakan `"requires_restart": true`. Opsi `?apply=true` langsung me-restart service.

### `POST /api/v1/projects/{id}/env/reveal`
Body `{"key":"DATABASE_URL","target":"runtime"}` → `{"value":"..."}`. Dicatat di `audit_log`.

## 8. Realtime (SSE)

### `GET /api/v1/projects/{id}/stream`
### `GET /api/v1/releases/{rid}/stream?logs=1`

`Content-Type: text/event-stream`. Heartbeat komentar `: ping` tiap 15 detik. Klien dapat melanjutkan dengan header `Last-Event-ID` (id = `deploy_events.id`).

| `event` | `data` |
|---|---|
| `project.updated` | Objek project ringkas |
| `release.updated` | Objek release |
| `release.event` | Satu baris event timeline |
| `log` | `{"offset":1234,"lines":["...","..."]}` (hanya bila `logs=1`) |
| `end` | Release mencapai status final (stream release ditutup) |

```
id: 101
event: release.event
data: {"release_id":"01JF...","stage":"build","level":"info","message":"Install dependencies","created_at":"..."}
```

Otorisasi: user harus pemilik project. Maksimum 5 stream per user.

## 9. Webhook

### `POST /webhooks/github`
Header yang dipakai: `X-GitHub-Event`, `X-GitHub-Delivery`, `X-Hub-Signature-256`. Body maksimum 5 MB. Proses: verifikasi signature (compare waktu-konstan) → catat `delivery_id` (abaikan bila sudah ada) → balas `202` cepat → proses asinkron.

| Event | `action` | Perilaku |
|---|---|---|
| `workflow_run` | `requested`, `in_progress`, `completed` | Upsert release; `completed` dengan `failure`/`cancelled` menandai `failed`/`canceled` bila belum final |
| `installation` | `created`, `deleted`, `suspend`, `unsuspend` | Sinkronkan `installations`; `deleted` menandai project terkait `error` |
| `installation_repositories` | `added`, `removed` | Repo `removed` → project `error` (akses hilang) |
| `ping` | | `200` |

Hanya `workflow_run` untuk workflow bernama `Stranos` (path `.github/workflows/stranos.yml`) yang diproses.

## 10. CI API (OIDC)

Semua memakai `Authorization: Bearer <oidc>`. Token harus baru (diminta per langkah, kedaluwarsa singkat). Verifikasi lengkap di `06_GITHUB_INTEGRATION.md` §6.

### `POST /api/v1/ci/builds`
Mendaftarkan build (idempoten per `run_id+attempt`).
```json
// request
{
  "project_id": "01JF...",
  "run_id": 987654321, "run_attempt": 1,
  "run_url": "https://github.com/octocat/blog/actions/runs/987654321",
  "sha": "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2",
  "ref": "refs/heads/main",
  "commit_message": "fix: header", "commit_author": "octocat"
}
// response 201
{
  "release_id": "01JF...", "number": 8,
  "config": { "framework": "nextjs", "node_version": "22", "target_arch": "amd64" },
  "upload_url": "/api/v1/ci/builds/01JF.../artifact"
}
```
Gagal bila `ref` bukan branch production (`403 forbidden`).

### `POST /api/v1/ci/builds/{release_id}/events`
```json
{ "stage": "build", "level": "info", "message": "Install dependencies" }
```
`stage` ∈ `build|upload`; kegagalan: `{"stage":"build","level":"error","message":"npm run build failed","fatal":true}` → release `failed`. `204`.

### `POST /api/v1/ci/builds/{release_id}/logs`
```json
{ "lines": ["> next build", "Creating an optimized production build ..."] }
```
Maks 1000 baris/permintaan, 256 KB. Server menambahkan ke file log. `204`.

### `PUT /api/v1/ci/builds/{release_id}/artifact`
Body mentah `application/gzip` (stream, tanpa multipart). Header:

| Header | Isi |
|---|---|
| `Content-Length` | Wajib, ≤ `MAX_ARTIFACT_MB` |
| `X-Artifact-Sha256` | SHA-256 hex dari body |

Server: tulis ke staging sambil menghitung hash → cocokkan → validasi `manifest.json` → ekstrak aman → simpan → status `ready` atau lanjut `deploying` bila `auto_promote`.
`202 {"release_id":"...","status":"deploying"}` atau `"ready"`.
Error: `413`, `422 artifact_invalid`, `409` bila release sudah final.

Format artefak dan manifest: `07_BUILD_DEPLOY_PIPELINE.md` §5.

## 11. Agent API (unix socket)

HTTP/1.1 JSON di atas unix socket `AGENT_SOCKET`. Tidak ada autentikasi selain izin socket. Semua parameter divalidasi ulang (ID harus ULID, path dibangun dari ID, bukan dari input).

| Method + Path | Fungsi |
|---|---|
| `GET /v1/health` | Status agent, versi |
| `POST /v1/projects/{id}/provision` | Buat user sistem, direktori, unit, snippet route. Body: `{slug, runtime_kind, port, limits:{memory_mb,cpu_percent}}` |
| `POST /v1/projects/{id}/releases/{rid}/install` | Salin pohon staging (`staging_path`) ke `releases/<rid>`, chown ke user app, tolak symlink keluar |
| `POST /v1/projects/{id}/activate` | Body `{release_id, manifest, health}`. Ganti symlink, tulis unit sesuai manifest, restart, health check, rollback otomatis bila gagal |
| `PUT /v1/projects/{id}/env` | Tulis `/etc/stranos/env/<id>.env` atomik (0600). Body `{vars:{K:V}}` |
| `POST /v1/projects/{id}/start`, `/stop`, `/restart` | Kontrol service (static: aktif/nonaktifkan route) |
| `GET /v1/projects/{id}/status` | `active_state`, `sub_state`, `pid`, `memory`, `uptime`, release terpasang |
| `GET /v1/projects/{id}/logs?lines=200&follow=0` | Log runtime dari journald |
| `DELETE /v1/projects/{id}` | Teardown penuh |
| `DELETE /v1/projects/{id}/releases/{rid}` | Hapus direktori release (retensi) |
| `POST /v1/node/ensure` | Body `{version}`; pastikan Node versi itu tersedia di `/opt/stranos/node` |
| `POST /v1/caddy/reload` | `caddy validate` lalu reload graceful |

Contoh `activate`:
```json
// request
{ "release_id": "01JF...", "manifest": { "schema": 1, "runtime": { "kind": "node", "node": "22", "cmd": ["node","server.js"] } },
  "health": { "path": "/", "timeout_s": 30 } }
// response 200
{ "ok": true, "previous_release_id": "01JE...", "healthy": true, "took_ms": 2310 }
// response 409 (rollback terjadi)
{ "ok": false, "healthy": false, "rolled_back_to": "01JE...", "reason": "health check timeout after 30s" }
```

Detail operasional agent: `08_RUNTIME.md`.
