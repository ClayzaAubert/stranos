# 07. Pipeline Build dan Deploy

## 1. Deteksi framework

Paket `internal/detect` menerima daftar file/isi yang dibaca dari repo dan mengembalikan `Detection`. Prioritas dari atas ke bawah; yang pertama cocok menang.

| Prioritas | Kondisi | Framework | Runtime |
|---|---|---|---|
| 1 | `go.mod` ada | `go` | `binary` |
| 2 | `package.json` memiliki dependensi `next` | `nextjs` | `node` |
| 3 | `package.json` memiliki dependensi `nuxt` | `nuxt` | `node` (default) atau `static` bila `ssr: false` + `generate` dipilih user |
| 4 | `package.json` memiliki `vite`, `astro` (tanpa adapter SSR), `react-scripts`, `@vue/cli-service` | `static` | `static` |
| 5 | `index.html` di root dan tanpa `package.json` | `static` | `static` (tanpa build) |
| - | Lainnya | tidak didukung | `422 framework_unsupported` |

**Package manager**: `pnpm-lock.yaml` → pnpm; `yarn.lock` → yarn; `bun.lockb`/`bun.lock` → bun; `package-lock.json` atau tidak ada → npm. Field `packageManager` di `package.json` diutamakan.

**Versi Node**: urutan `build_config.node_version` → `.nvmrc`/`.node-version` → `engines.node` → default LTS (22). Hanya mayor yang dipakai.

**Versi Go**: dari `go.mod` (`go` directive), `setup-go` dengan `go-version-file: go.mod`.

**Perintah default**

| Framework | Install | Build | Keluaran |
|---|---|---|---|
| nextjs | `<pm> install --frozen-lockfile` | `<pm> run build` (dengan `output: 'standalone'`) | `.next/standalone`, `.next/static`, `public` |
| nuxt (node) | sama | `<pm> run build` (`NITRO_PRESET=node-server`) | `.output` |
| static | sama | `<pm> run build` | `dist` (atau `build`, `out`, `.output/public`) |
| go | `go mod download` | `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o app .` | `app` |

`build_config` dapat menimpa `install_command`, `build_command`, `output_dir`, `node_version`, `root_directory` (fase 2 untuk monorepo penuh).

Hasil `detect` juga mengembalikan `warnings` (mis. Next tanpa `standalone`, Go dengan beberapa `main`).

## 2. Workflow yang di-commit ke repo user

`.github/workflows/stranos.yml` (nilai dalam `{{ }}` diisi Stranos saat membuat file):

```yaml
# Managed by Stranos. Edit lewat dashboard bila memungkinkan.
name: Stranos
on:
  push:
    branches: [ "{{production_branch}}" ]
  workflow_dispatch:
concurrency:
  group: stranos-${{ github.ref }}
  cancel-in-progress: true
permissions:
  contents: read
  id-token: write
jobs:
  deploy:
    uses: {{WORKFLOW_REPO}}/.github/workflows/build.yml@{{WORKFLOW_VERSION}}   # mis. v1
    with:
      project_id: "{{project_id}}"
      api_url: "https://{{DASHBOARD_DOMAIN}}"
      framework: "{{framework}}"
      node_version: "{{node_version}}"
      package_manager: "{{package_manager}}"
      target_arch: "{{target_arch}}"
```

Nama workflow harus `Stranos` agar webhook dapat memfilter.

## 3. Reusable workflow (repo publik `stranos-workflows`)

`.github/workflows/build.yml` (referensi implementasi):

```yaml
name: Stranos Build
on:
  workflow_call:
    inputs:
      project_id:      { type: string, required: true }
      api_url:         { type: string, required: true }
      framework:       { type: string, required: true }
      node_version:    { type: string, default: "22" }
      package_manager: { type: string, default: "npm" }
      target_arch:     { type: string, default: "amd64" }
      install_command: { type: string, default: "" }
      build_command:   { type: string, default: "" }
      output_dir:      { type: string, default: "" }

jobs:
  build:
    runs-on: ${{ inputs.target_arch == 'arm64' && 'ubuntu-24.04-arm' || 'ubuntu-24.04' }}
    timeout-minutes: 20
    permissions:
      contents: read
      id-token: write
    env:
      API_URL: ${{ inputs.api_url }}
      PROJECT_ID: ${{ inputs.project_id }}
      FRAMEWORK: ${{ inputs.framework }}
      INSTALL_COMMAND: ${{ inputs.install_command }}
      BUILD_COMMAND: ${{ inputs.build_command }}
      OUTPUT_DIR: ${{ inputs.output_dir }}
    steps:
      - uses: actions/checkout@v4

      - name: Prepare helper
        run: |
          cat > "$RUNNER_TEMP/stranos.sh" <<'SH'
          set -euo pipefail
          aud="${STRANOS_AUDIENCE:-$API_URL}"
          token() { curl -sSf -H "Authorization: Bearer $ACTIONS_ID_TOKEN_REQUEST_TOKEN" \
              "$ACTIONS_ID_TOKEN_REQUEST_URL&audience=$aud" | jq -r .value; }
          api()   { curl -sSf -X "$1" -H "Authorization: Bearer $(token)" \
              -H "Content-Type: application/json" "$API_URL$2" ${3:+-d "$3"}; }
          event() { api POST "/api/v1/ci/builds/$RELEASE_ID/events" \
              "$(jq -nc --arg s "$1" --arg m "$2" '{stage:$s,level:"info",message:$m}')" >/dev/null || true; }
          fail()  { api POST "/api/v1/ci/builds/$RELEASE_ID/events" \
              "$(jq -nc --arg s "$1" --arg m "$2" '{stage:$s,level:"error",message:$m,fatal:true}')" >/dev/null || true; }
          SH

      - name: Register build
        id: reg
        run: |
          source "$RUNNER_TEMP/stranos.sh"
          body=$(jq -nc --arg p "$PROJECT_ID" --argjson rid "$GITHUB_RUN_ID" --argjson att "$GITHUB_RUN_ATTEMPT" \
            --arg url "$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID" \
            --arg sha "$GITHUB_SHA" --arg ref "$GITHUB_REF" \
            --arg msg "$(git log -1 --pretty=%s)" --arg au "$(git log -1 --pretty=%an)" \
            '{project_id:$p,run_id:$rid,run_attempt:$att,run_url:$url,sha:$sha,ref:$ref,commit_message:$msg,commit_author:$au}')
          res=$(api POST /api/v1/ci/builds "$body")
          echo "RELEASE_ID=$(echo "$res" | jq -r .release_id)" >> "$GITHUB_ENV"

      - uses: actions/setup-node@v4
        if: inputs.framework != 'go'
        with: { node-version: "${{ inputs.node_version }}" }

      - uses: actions/setup-go@v5
        if: inputs.framework == 'go'
        with: { go-version-file: go.mod }

      - name: Fetch scripts
        run: |
          wf="$GITHUB_WORKFLOW_REF"; ref="${wf##*@}"; repo="${wf%%/.github/workflows/*}"
          git init -q .stranos
          git -C .stranos remote add origin "https://github.com/$repo"
          git -C .stranos fetch -q --depth 1 origin "$ref"
          git -C .stranos checkout -q FETCH_HEAD

      - name: Build
        run: |
          source "$RUNNER_TEMP/stranos.sh"
          event build "Install dependencies and build"
          bash ".stranos/scripts/build-${FRAMEWORK}.sh" 2>&1 | tee build.log \
            || { fail build "Build gagal"; exit 1; }

      - name: Package
        run: |
          source "$RUNNER_TEMP/stranos.sh"
          event upload "Packaging artifact"
          bash ".stranos/scripts/package-${FRAMEWORK}.sh"
          tar -C out -czf artifact.tar.gz .

      - name: Upload
        run: |
          source "$RUNNER_TEMP/stranos.sh"
          sha=$(sha256sum artifact.tar.gz | cut -d' ' -f1)
          curl -sSf -X PUT "$API_URL/api/v1/ci/builds/$RELEASE_ID/artifact" \
            -H "Authorization: Bearer $(token)" -H "Content-Type: application/gzip" \
            -H "X-Artifact-Sha256: $sha" --data-binary @artifact.tar.gz

      - name: Report failure
        if: failure()
        run: |
          source "$RUNNER_TEMP/stranos.sh" || exit 0
          [ -n "${RELEASE_ID:-}" ] && fail build "Workflow gagal, lihat log di GitHub Actions" || true
```

Catatan implementasi:
- Log build dikirim berkala ke `/ci/builds/{id}/logs` (loop kecil yang membaca `build.log`, batch ≤ 1000 baris).
- Skrip `build-*.sh` dan `package-*.sh` hidup di repo workflow (bukan di repo user). Workflow mem-parse `GITHUB_WORKFLOW_REF` menjadi `owner/repo@ref`, lalu `git fetch --depth 1` ref tersebut ke `.stranos/` dan menjalankannya dari sana. Ini memastikan skrip selalu cocok dengan workflow yang dipanggil. Skrip menerima `INSTALL_COMMAND`, `BUILD_COMMAND`, dan `OUTPUT_DIR` dari input workflow; nilai kosong memakai default per framework.
- Pin ke tag (`@v1`) yang diperbarui hati-hati. Perubahan non-kompatibel memakai tag mayor baru dan `WORKFLOW_ALLOWED_REFS` diperbarui.
- Workflow tidak pernah membaca secret repo; satu-satunya kredensial adalah OIDC.

## 4. Build env dan secret

Fase 1: hanya env **runtime** (disimpan di Stranos, dipakai saat service jalan). Next.js `NEXT_PUBLIC_*` dan variabel build lain: fase 2. Mekanismenya: workflow memanggil `GET /api/v1/ci/builds/{id}/build-env` (OIDC) dan mengekspornya ke langkah build, sehingga secret build tidak pernah ditulis ke repo.

## 5. Format artefak

`artifact.tar.gz` berisi, di root, isi aplikasi siap jalan plus `manifest.json`.

```
manifest.json
server.js            # contoh Next standalone
.next/static/...
public/...
node_modules/...     # hanya yang dibutuhkan standalone
```

**manifest.json (schema 1)**

```json
{
  "schema": 1,
  "framework": "nextjs",
  "runtime": {
    "kind": "node",
    "node": "22",
    "cmd": ["node", "server.js"]
  },
  "static": null,
  "health": { "path": "/", "timeout_s": 30 },
  "build": { "sha": "a1b2c3...", "ref": "refs/heads/main", "built_at": "2026-12-05T08:30:00Z", "arch": "amd64" }
}
```

| `runtime.kind` | Field wajib | Contoh `cmd` |
|---|---|---|
| `node` | `node`, `cmd` | Next: `["node","server.js"]`; Nuxt: `["node","server/index.mjs"]` |
| `binary` | `cmd` | `["./app"]` |
| `static` | `static: {"dir": ".", "spa": true}` | (tanpa `cmd`) |

Aturan validasi (`archive` + `pipeline`):
- `manifest.json` wajib di root, `schema == 1`, ukuran < 64 KB.
- `cmd[0]` harus `node` (diganti path Node terpasang) atau path relatif di dalam arsip (`./app`); tidak boleh path absolut atau `..`.
- `arch` harus sama dengan `TARGET_ARCH` server.
- Ukuran total terekstrak ≤ `MAX_EXTRACTED_MB` (default 1024), jumlah file ≤ 100.000, kedalaman path ≤ 64, nama file ≤ 255.
- Tolak entri: path absolut, mengandung `..`, tipe selain file/direktori/symlink, symlink yang menunjuk keluar akar (diperiksa setelah resolusi), hardlink.
- Izin file dinormalisasi (file 0644/0755 bila executable, direktori 0755); setuid/setgid dibuang.

## 6. Pipeline deploy di server

1. **Receive**: stream ke `STAGING_DIR/<release_id>.tar.gz` sambil menghitung SHA-256; hentikan bila melebihi `MAX_ARTIFACT_MB`. Cocokkan dengan `X-Artifact-Sha256`.
2. **Validate**: ekstrak ke `STAGING_DIR/<release_id>/` oleh user `stranos` (bukan root), validasi manifest, hapus arsip.
3. **Install**: agent `install` memindahkan/menyalin pohon ke `/srv/apps/<project>/releases/<release_id>/` dan `chown -R app-<project>`.
4. **Env**: tulis `/etc/stranos/env/<project>.env` dari `env_vars` (dekripsi di control plane, kirim ke agent).
5. **Activate**: agent menulis unit sesuai manifest, mengganti symlink `current` secara atomik (`ln -s` ke nama sementara lalu `rename`), `systemctl restart`, health check.
6. **Commit state**: transaksi DB: `releases.status='ready'`, `activated_at`, `projects.active_release_id`. SSE `release.updated`.
7. **Route**: bila ini deploy pertama, agent menulis snippet Caddy dan reload (project static: route file_server).
8. **Retensi**: hapus release lama melebihi `RELEASES_TO_KEEP` (kecuali live), set `purged_at`.

Health check: `GET http://127.0.0.1:<port><health.path>` tiap 500 ms sampai `timeout_s`; sukses bila status < 500 dan koneksi berhasil. Static: cek file `index.html` ada.

## 7. Rollback dan promote

- **Promote/rollback** memakai langkah 4-6 untuk release terpilih (artefak harus ada; langkah 1-3 dilewati).
- **Rollback otomatis**: bila langkah 5 gagal, agent mengembalikan symlink ke release sebelumnya, `restart`, dan mengembalikan `ok:false`. Release baru ditandai `failed (deploy)` dan release lama tetap live.
- Target waktu rollback manual < 5 detik (ganti symlink + restart).

## 8. Perilaku Next.js dan Nuxt yang perlu diperhatikan

- Next standalone: salin `.next/static` ke `.next/standalone/.next/static` dan `public` ke `.next/standalone/public`; jalankan dengan `HOSTNAME=127.0.0.1 PORT=<port>`.
- Nuxt Nitro: gunakan `PORT`/`HOST` (atau `NITRO_PORT`/`NITRO_HOST`).
- Dependency native (mis. `sharp`) dibuild di runner dengan OS dan arsitektur sama dengan server (`target_arch`).
- Gambar Next (`next/image`) membutuhkan `sharp` di standalone; didokumentasikan sebagai prasyarat dan dideteksi di `warnings`.

## 9. Status yang dilihat user

| Status internal | Label UI | Warna |
|---|---|---|
| `queued` | Queued | Abu |
| `building` | Building | Kuning (berdenyut) |
| `uploading` | Uploading | Kuning |
| `deploying` | Deploying | Kuning |
| `ready` + live | Ready, badge **Production** | Hijau |
| `ready` + bukan live | Ready, badge **Staged** | Abu terang |
| `failed` | Failed | Merah |
| `canceled` | Canceled | Abu |

## 10. Penanganan kegagalan umum

| Gejala | Pesan di UI | Saran |
|---|---|---|
| Actions nonaktif | "GitHub Actions nonaktif di repo ini" | Aktifkan di Settings → Actions |
| Build gagal | "Build failed" + tautan run + log | Perbaiki kode/dependency |
| Hash tidak cocok | "Upload corrupted, retry" | Re-run workflow |
| Arsitektur salah | "Artifact built for arm64, server is amd64" | Periksa `target_arch` |
| Health check gagal | "App didn't respond on port N within 30s" | Pastikan app membaca `PORT` dan bind `0.0.0.0`/`127.0.0.1` |
| Branch diproteksi | "Merge PR untuk mengaktifkan deploy" | Merge PR workflow |
