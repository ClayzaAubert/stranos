# 06. Integrasi GitHub

Satu **GitHub App** milik platform dipakai untuk: login user, akses repo yang diizinkan, commit workflow, menerima webhook. Build mengirim hasil ke Stranos dengan **OIDC**, sehingga tidak ada secret yang disimpan di repo user.

## 1. Membuat GitHub App (sekali, oleh pemilik platform)

Jalur normal: **manifest flow** dari halaman `/setup` (§8). Installer mencetak URL bootstrap `https://DASHBOARD_DOMAIN/setup?token=...`; admin klik **Create GitHub App**, GitHub menampilkan konfirmasi, lalu seluruh kredensial dikembalikan otomatis dan disimpan terenkripsi. Tidak ada field yang perlu disalin manual.

Bila ingin membuat App manual (mis. otomasi atau GitHub Enterprise), gunakan Settings → Developer settings → GitHub Apps → New GitHub App dengan nilai berikut.

| Field | Nilai |
|---|---|
| Name | `Stranos` (harus unik di GitHub) |
| Homepage URL | `https://DASHBOARD_DOMAIN` |
| Callback URL | `https://DASHBOARD_DOMAIN/auth/github/callback` |
| Expire user authorization tokens | Aktif (token user 8 jam + refresh token) |
| Request user authorization (OAuth) during installation | Aktif |
| Setup URL | `https://DASHBOARD_DOMAIN/github/installed` |
| Redirect on update | Aktif |
| Webhook URL | `https://DASHBOARD_DOMAIN/webhooks/github` |
| Webhook secret | Acak ≥ 32 byte (`GITHUB_WEBHOOK_SECRET`) |
| Where can this app be installed | "Any account" bila publik, "Only on this account" bila pribadi |

**Repository permissions**

| Izin | Level | Dipakai untuk |
|---|---|---|
| Contents | Read & write | Membaca file (deteksi) dan commit workflow |
| Workflows | Read & write | Wajib untuk menulis `.github/workflows/*` |
| Actions | Read & write | Baca status run, `workflow_dispatch`, cancel |
| Pull requests | Read & write | Fallback PR bila branch diproteksi |
| Metadata | Read | Otomatis |

**Account permissions**: Email addresses (Read) opsional.

**Subscribe to events**: `Workflow run`, `Installation` (otomatis), `Installation repositories` (otomatis).

Setelah dibuat manual: catat App ID, Client ID, buat **Client secret**, dan **Generate a private key** (`.pem`). Simpan di `/etc/stranos/` dan env (`13_CONFIGURATION.md`). Nilai environment menang atas kredensial tersimpan.

## 2. Login user (user-to-server OAuth)

```mermaid
sequenceDiagram
  participant B as Browser
  participant S as stranos
  participant GH as GitHub
  B->>S: GET /auth/github/login
  S-->>B: 302 github.com/login/oauth/authorize?client_id&state
  B->>GH: user menyetujui
  GH-->>B: 302 /auth/github/callback?code&state
  B->>S: callback
  S->>GH: POST login/oauth/access_token (code)
  GH-->>S: access_token (+ refresh_token, expires_in)
  S->>GH: GET /user
  S->>S: cek allowlist, upsert user, buat sesi, simpan token terenkripsi
  S-->>B: Set-Cookie stranos_session, 302 /
```

- `state`: 32 byte acak di cookie HttpOnly 10 menit, wajib cocok.
- Token user disimpan terenkripsi di `sessions`, dan dipakai hanya untuk memanggil API "atas nama user" (daftar installation dan repo). Bila kedaluwarsa, refresh dengan `refresh_token`; bila gagal, minta login ulang.
- Allowlist: `ALLOWED_GITHUB_LOGINS` (koma). Di produksi wajib diisi kecuali `ALLOW_PUBLIC_SIGNUP=true`. Login pertama dari akun di allowlist menjadi `admin`.

## 3. Instalasi App

1. UI memanggil `GET /api/v1/installations`. Bila kosong, tampilkan tombol ke `https://github.com/apps/<slug>/installations/new`.
2. User memilih akun dan repo (semua atau terpilih), lalu GitHub mengalihkan ke **Setup URL** `/github/installed?installation_id=...&setup_action=install`.
3. Stranos memanggil `GET /user/installations` (token user) untuk memastikan user memang memiliki installation itu, lalu upsert ke `installations` dan `user_installations`.
4. Webhook `installation`/`installation_repositories` menjaga data tetap sinkron.

## 4. Token yang dipakai

| Token | Cara | Umur | Dipakai untuk |
|---|---|---|---|
| **App JWT** | Tanda tangan RS256 dengan private key, `iss = App ID`, `iat = now-60s`, `exp = now+9m` | ≤ 10 menit | Meminta installation token |
| **Installation token** | `POST /app/installations/{id}/access_tokens` | 1 jam | Baca contents, commit workflow, dispatch, cancel, PR |
| **User token** | OAuth | 8 jam + refresh | Daftar installation dan repo milik user |

Cache installation token di memori per installation, perbarui 5 menit sebelum kedaluwarsa. Jangan pernah mencatatnya di log atau DB.

## 5. Membaca repo dan commit workflow

**Membaca**: `GET /repos/{owner}/{repo}/contents/{path}?ref={branch}` untuk `package.json`, `go.mod`, lockfile, `nuxt.config.*`, `next.config.*`. Aturan deteksi: `07_BUILD_DEPLOY_PIPELINE.md` §1.

**Pra-pemeriksaan** sebelum commit:
- `GET /repos/{o}/{r}/actions/permissions` → Actions harus `enabled`; jika tidak, project `error` dengan pesan "Aktifkan GitHub Actions di repo".
- Jika organisasi membatasi allowed actions, pesan panduan untuk mengizinkan `<WORKFLOW_REPO>` dan `actions/*`.

**Commit workflow**: `PUT /repos/{o}/{r}/contents/.github/workflows/stranos.yml`

```json
{
  "message": "chore: add Stranos deploy workflow",
  "content": "<base64 isi workflow>",
  "branch": "main",
  "sha": "<sha file lama bila ada>",
  "committer": { "name": "Stranos[bot]", "email": "..." }
}
```

- Commit ke `production_branch`. Push ini memicu workflow **pertama otomatis**.
- Jangan memakai `[skip ci]` pada pesan commit.
- Bila `409`/`403` karena proteksi branch: buat branch `stranos/setup`, commit di sana, buka PR "Add Stranos deploy workflow". Project `pending_merge` sampai webhook `workflow_run` pertama atau `push` ke production branch masuk.
- Simpan `workflow_sha` di project. Saat konfigurasi berubah (framework, node_version), perbarui file dengan `sha` terakhir.
- Pengguna boleh mengubah file; bila `workflow_sha` tidak cocok saat Stranos memperbarui, tampilkan peringatan "workflow diubah manual" dan jangan menimpa tanpa konfirmasi.

**Redeploy**: `POST /repos/{o}/{r}/actions/workflows/stranos.yml/dispatches` `{"ref": "main"}`.
**Cancel**: `POST /repos/{o}/{r}/actions/runs/{run_id}/cancel`.

## 6. Verifikasi OIDC (CI → Stranos)

Workflow meminta token dengan audience khusus:

```
GET $ACTIONS_ID_TOKEN_REQUEST_URL&audience=<OIDC_AUDIENCE>
Authorization: Bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN
```

(Caller wajib punya `permissions: id-token: write`.)

Klaim penting pada token:

| Klaim | Contoh | Dipakai |
|---|---|---|
| `iss` | `https://token.actions.githubusercontent.com` | Wajib sama |
| `aud` | `https://dash.contohmu.com` | Wajib sama dengan `OIDC_AUDIENCE` |
| `exp`, `nbf`, `iat` | | Masa berlaku (toleransi 30 detik) |
| `repository_id` | `"123456789"` | Wajib cocok `projects.repo_id` |
| `repository` | `octocat/blog` | Log |
| `ref` | `refs/heads/main` | Harus = `refs/heads/<production_branch>` |
| `sha` | `a1b2...` | Harus sama dengan `sha` di body |
| `run_id`, `run_attempt` | | Harus sama dengan body |
| `job_workflow_ref` | `ClayzaAubert/stranos-workflows/.github/workflows/build.yml@refs/tags/v1` | **Wajib** diawali `WORKFLOW_REPO/.github/workflows/WORKFLOW_FILE@` dan ref cocok `WORKFLOW_ALLOWED_REFS` |
| `event_name` | `push`, `workflow_dispatch` | Hanya dua ini |

Pseudo-kode (Go):

```go
func (v *Verifier) Verify(ctx context.Context, raw string, want Expect) (*Claims, error) {
    tok, err := jwt.ParseWithClaims(raw, &Claims{}, v.jwks.Keyfunc,
        jwt.WithValidMethods([]string{"RS256"}),
        jwt.WithIssuer("https://token.actions.githubusercontent.com"),
        jwt.WithAudience(v.audience),
        jwt.WithLeeway(30*time.Second),
        jwt.WithExpirationRequired())
    if err != nil { return nil, ErrOIDCInvalid.Wrap(err) }
    c := tok.Claims.(*Claims)
    switch {
    case c.RepositoryID != want.RepoID:            return nil, ErrOIDCInvalid
    case c.Ref != "refs/heads/"+want.Branch:       return nil, ErrOIDCInvalid
    case !v.workflowRefOK(c.JobWorkflowRef):       return nil, ErrOIDCInvalid
    case c.EventName != "push" && c.EventName != "workflow_dispatch": return nil, ErrOIDCInvalid
    }
    return c, nil
}
```

JWKS: `https://token.actions.githubusercontent.com/.well-known/jwks`, di-cache dengan refresh bila `kid` tidak dikenal (dibatasi agar tidak bisa dipakai untuk flood).

Mengapa `job_workflow_ref` penting: tanpa itu, siapa pun yang memiliki repo terdaftar bisa menulis workflow sendiri yang meminta token lalu mengunggah artefak apa saja. Dengan cek ini hanya workflow resmi yang diterima. Meski begitu, **isi artefak tetap dianggap tidak tepercaya** karena berasal dari kode user.

## 7. Webhook

- Verifikasi `X-Hub-Signature-256` = `sha256=` + HMAC-SHA256(body, `GITHUB_WEBHOOK_SECRET`), bandingkan dengan `hmac.Equal`.
- Idempotensi lewat `webhook_deliveries.delivery_id`.
- Balas `202` segera, proses di goroutine dengan antrean terbatas.
- Tabel perilaku event ada di `05_API.md` §9.

## 8. Manifest flow (setup satu klik untuk admin)

Alur yang dipakai installer:

1. Installer membuat `SETUP_TOKEN` acak dan mencetak `https://DASHBOARD_DOMAIN/setup?token=...`.
2. Halaman `/setup` (bisa diakses tanpa sesi selama App belum ada) meminta manifest ke `GET /api/v1/setup/github-app` dengan header `X-Setup-Token` atau query `token`. Server mengembalikan manifest dan `state` bertanda tangan yang berlaku 15 menit.
3. Browser melakukan form POST ke `https://github.com/settings/apps/new?state=...` dengan field `manifest`. GitHub membuat App dengan izin, webhook, callback, dan setup URL yang benar.
4. GitHub mengalihkan kembali ke `/setup/github-app/callback?code=...&state=...`. Server memverifikasi `state` (terikat token bootstrap atau sesi admin), menukar `code` lewat `POST /app-manifests/{code}/conversions`, lalu menyimpan `id`, `slug`, `client_id`, `client_secret`, `webhook_secret`, dan `pem` secara terenkripsi di tabel `settings`.
5. Klien GitHub di proses yang sama dikonfigurasi ulang tanpa restart. Token bootstrap langsung tidak berlaku.
6. Admin login lewat GitHub (App sudah bisa dipakai), lalu mengklik **Install GitHub App**.

Manifest meminta izin `contents`, `workflows`, `actions`, `pull_requests` (write), `metadata` dan `emails` (read), serta event `workflow_run`. App dibuat `public` agar bisa diinstal di akun organisasi; akses dashboard tetap dibatasi `ALLOWED_GITHUB_LOGINS`.

Bila App sudah ada dan admin ingin membuat ulang, endpoint yang sama menerima sesi admin + CSRF, bukan token bootstrap.

## 9. Batasan dan perilaku GitHub yang perlu diketahui

- Repo workflow resmi harus publik agar repo privat user bisa memanggilnya.
- Menit GitHub Actions untuk repo privat akun free terbatas; tampilkan peringatan di UI.
- Fork PR tidak diproses (hanya `push` dan `workflow_dispatch`).
- Rate limit GitHub API: gunakan cache, `If-None-Match` untuk daftar repo, dan hormati `Retry-After`.
- Token OIDC berumur singkat; workflow meminta token baru untuk setiap panggilan CI.
