# 12. Frontend (Nuxt)

Dashboard dibuat dengan **Nuxt (mode SPA)**, dibuild statis, lalu di-embed ke binary Go. Tidak ada server Node di produksi. Desain visual: `11_UI_DESIGN.md`. Kontrak data: `05_API.md`.

## 1. Keputusan dasar

| Hal | Pilihan | Alasan |
|---|---|---|
| Framework | **Nuxt 4** (`app/` srcDir) | Struktur dan toolchain terbaru |
| Rendering | `ssr: false` (SPA), `nuxt generate` | Dashboard di balik login, SEO tidak perlu, tanpa Node di server |
| UI kit | `@nuxt/ui` + Tailwind | Komponen aksesibel, tema dark mudah |
| Font | `@nuxt/fonts` (IBM Plex Sans/Mono, subset latin) | Self-host, bebas CDN, 108 KB total |
| Ikon | `@nuxt/icon` + `@iconify-json/lucide` (client bundle) | Tanpa panggilan Iconify API saat runtime |
| Brand | `public/logo*.svg`, `avatar.png`, `og-image.png` | Wordmark, favicon, avatar fallback, OG |
| i18n | `@nuxtjs/i18n` (default `en`, siap `id`) | Semua teks lewat kunci |
| Utilitas | `@vueuse/nuxt` | `useEventSource`, `useClipboard`, dll |
| State | Composables + `useState`; Pinia hanya bila perlu | Sederhana |
| Data | `$fetch` dengan wrapper `useApi` + cache kecil | Same-origin, cookie sesi |
| Tipe | TypeScript ketat; tipe API dihasilkan manual di `types/api.ts` mengikuti `05_API.md` | |

## 2. Konfigurasi

`nuxt.config.ts` (ringkas; sumber lengkap ada di repo):

```ts
export default defineNuxtConfig({
  ssr: false,
  modules: ['@nuxt/ui', '@nuxt/fonts', '@nuxtjs/i18n', '@vueuse/nuxt', '@nuxt/eslint'],
  devtools: { enabled: false },
  colorMode: { preference: 'dark', fallback: 'dark', classSuffix: '' },
  css: ['~/assets/css/main.css'],
  // Dashboard di-embed sebagai file statis: tidak ada server Nitro untuk
  // menyajikan ikon. Bungkus set Lucide ke client bundle.
  icon: {
    mode: 'svg',
    provider: 'none',
    clientBundle: {
      scan: { globInclude: ['app/**/*.{vue,ts}', 'node_modules/@nuxt/ui/dist/**'], globExclude: [] },
      icons: ['lucide:chevron-down', 'lucide:check', 'lucide:x', 'lucide:loader-circle', 'lucide:menu'],
    },
  },
  fonts: {
    families: [
      { name: 'IBM Plex Sans', provider: 'fontsource', weights: [400, 500, 600], subsets: ['latin'] },
      { name: 'IBM Plex Mono', provider: 'fontsource', weights: [400, 500], subsets: ['latin'] },
    ],
  },
  i18n: {
    defaultLocale: 'en', strategy: 'no_prefix',
    locales: [{ code: 'en', file: 'en.json' }, { code: 'id', file: 'id.json' }],
  },
  app: { head: { title: 'Stranos', htmlAttrs: { lang: 'en' }, meta: [/* OG, favicon, theme */] } },
  vite: {
    server: { proxy: { '/api': 'http://127.0.0.1:8080', '/auth': 'http://127.0.0.1:8080',
      '/github': 'http://127.0.0.1:8080', '/webhooks': 'http://127.0.0.1:8080' } },
  },
  typescript: { strict: true, typeCheck: false }, // typecheck dijalankan terpisah di CI
  // Import map entry Nuxt berupa inline script dan diblokir CSP `script-src 'self'`.
  experimental: { payloadExtraction: false, entryImportMap: false },
})
```

`app/app.config.ts`:

```ts
export default defineAppConfig({
  ui: { colors: { primary: 'blue', neutral: 'neutral' } }
})
```

`app/assets/css/main.css` memetakan token `11_UI_DESIGN.md` §2 ke variabel Tailwind/Nuxt UI dan memaksa latar `#000`. Di dark mode `--ui-text-inverted` di-override ke putih karena warna primer Stranos lebih gelap dari shade default Nuxt UI.

## 3. Struktur direktori

```
web/
├── nuxt.config.ts  package.json  tsconfig.json
├── app/
│   ├── app.vue  app.config.ts
│   ├── assets/css/main.css
│   ├── layouts/
│   │   ├── default.vue        # top bar + slot
│   │   └── auth.vue           # untuk /login
│   ├── middleware/
│   │   └── auth.global.ts     # redirect ke /login bila belum ada sesi
│   ├── pages/
│   │   ├── index.vue                              # Projects
│   │   ├── login.vue
│   │   ├── setup.vue
│   │   ├── projects/new.vue
│   │   ├── projects/[id]/index.vue                # Overview
│   │   ├── projects/[id]/deployments.vue
│   │   ├── projects/[id]/settings.vue
│   │   └── deployments/[rid].vue
│   ├── components/
│   │   ├── app/ (TopBar)
│   │   ├── project/ (ProjectCard, ProjectTabs, EnvEditor)
│   │   ├── release/ (ReleaseTable, ReleaseActions, DeployTimeline, LogPanel)
│   │   └── ui/ (StatusBadge, RelativeTime, EmptyState, ConfirmDialog, CopyButton)
│   ├── composables/
│   │   ├── useApi.ts          # $fetch + CSRF + error normalisasi
│   │   ├── useSession.ts      # user, csrf, login state
│   │   ├── useProjects.ts  useReleases.ts  useRepos.ts
│   │   ├── useSSE.ts          # EventSource + reconnect + fallback polling
│   │   └── useFormat.ts       # waktu relatif, ukuran, durasi (+ Vitest)
│   └── types/api.ts
├── i18n/locales/en.json  id.json
├── public/logo.svg logo-mark.svg logo-icon.svg logo-light.svg avatar.png og-image.png
├── scripts/externalize-inline.mjs   # inline script → file untuk CSP ketat
└── vitest.config.ts
```

## 4. Rute

| Rute | Halaman | Data utama |
|---|---|---|
| `/login` | Login | `GET /api/v1/system/info` |
| `/` | Projects | `GET /api/v1/projects` |
| `/projects/new` | Import → Configure | `GET /installations`, `GET /repos`, `POST /projects/detect`, `GET /slugs/check`, `POST /projects` |
| `/projects/:id` | Overview | `GET /projects/:id`, `GET /projects/:id/releases?limit=5`, SSE project |
| `/projects/:id/deployments` | Deployments | `GET /projects/:id/releases`, SSE project |
| `/projects/:id/settings` | Settings | `PATCH /projects/:id`, `/env`, `DELETE` |
| `/deployments/:rid` | Detail release | `GET /releases/:rid`, `/events`, SSE release (`logs=1`) |
| `/setup` | Wizard admin | `GET /api/v1/system/setup-status` (admin) |

`definePageMeta({ middleware: 'auth' })` bersifat global kecuali `/login`.

## 5. Klien API

`composables/useApi.ts`:

```ts
export function useApi() {
  const { csrf } = useSession()
  return $fetch.create({
    baseURL: '/',
    credentials: 'same-origin',
    onRequest({ options }) {
      const m = (options.method ?? 'GET').toUpperCase()
      if (m !== 'GET' && csrf.value) {
        options.headers = new Headers(options.headers)
        options.headers.set('X-CSRF-Token', csrf.value)
      }
    },
    onResponseError({ response }) {
      if (response.status === 401) navigateTo('/login')
      // normalisasi: lempar ApiError { code, message, details, requestId }
    }
  })
}
```

Aturan:
- Semua panggilan lewat `useApi`; tidak ada `fetch` langsung di komponen.
- `ApiError` dipetakan ke pesan i18n berdasarkan `error.code` (`errors.<code>`).
- 401 → arahkan ke `/login?next=<path>`; 429 → toast dengan `Retry-After`.

## 6. Realtime (SSE)

```ts
export function useSSE<T = unknown>(url: MaybeRefOrGetter<string | null>, handlers: Record<string, (d: T) => void>) {
  // EventSource same-origin; reconnect otomatis (browser) + Last-Event-ID bawaan.
  // Bila gagal 3x berturut-turut: fallback polling 5 detik ke endpoint REST yang setara
  // dan tampilkan banner "Reconnecting…". Tutup di onScopeDispose.
}
```

- Halaman project: `GET /projects/:id/stream` → event `release.updated`, `project.updated` memperbarui cache lokal (`useState`).
- Halaman release: `GET /releases/:rid/stream?logs=1` → `release.event` menambah timeline, `log` menambah ke `LogPanel`, `end` menutup stream.
- Batasi lima stream per user; tutup stream saat tab tidak terlihat > 60 detik (Page Visibility) dan buka lagi saat kembali.

## 7. Komponen kunci

**LogPanel**: baris disimpan di array non-reaktif + counter reaktif; render tervirtualisasi (`@tanstack/vue-virtual` atau komponen sederhana berbasis `IntersectionObserver`); auto-scroll aktif kecuali user menggulir ke atas; tombol Pause/Copy/Wrap/Download; parsing ANSI minimal (warna dasar); batas memori 50.000 baris (buang yang tertua dan beri tanda).

**DeployTimeline**: `props: events, status`; tahap tetap `queued → building → uploading → deploying → ready`; hitung durasi dari `deploy_events`; vertikal di mobile.

**EnvEditor**: tabel key/value, nilai disembunyikan, tombol tampil memanggil `/env/reveal`; impor `.env` via textarea (parsing sisi klien, validasi key); menandai perubahan belum disimpan; setelah simpan tampilkan "Restart now".

**ConfigureForm**: cek slug live (debounce 400 ms ke `/slugs/check`), pratinjau URL `https://<slug>.<apps_domain>` (dari `system/info`), accordion Build settings dan Env.

**ReleaseActions**: logika tampil menu berdasarkan status (`is_live`, `status`, `purged`), konfirmasi promote/rollback memakai `ConfirmDialog`.

## 8. Teks dan i18n

- Kunci bertingkat (`projects.empty.title`), tanpa string literal di template.
- Pesan error API: `errors.slug_taken`, `errors.release_not_deployable`, dst.
- Waktu relatif lewat `Intl.RelativeTimeFormat` sesuai locale.

## 9. Performa

- Rute dipecah otomatis; `LogPanel` dan `EnvEditor` di-lazy-load (`defineAsyncComponent`).
- Target bundle awal < 300 KB gzip (saat ini ~268 KB); font disubset latin (5 file, 108 KB) dan `font-display: swap`.
- Hindari library besar (tanpa moment/lodash penuh).
- Cache daftar di `useState` dengan invalidasi lewat SSE.

## 10. Build dan embed

```
cd web && npm ci && npm run generate   # → .output/public (script ikut externalize inline JS)
rm -rf ../internal/httpapi/webui/dist && cp -r .output/public ../internal/httpapi/webui/dist
cd .. && go build -trimpath -ldflags "-s -w" -o bin/stranos ./cmd/stranos
```

`scripts/externalize-inline.mjs` memindahkan semua inline script hasil generate (termasuk
`/login/index.html`) ke file `_nuxt/inline-*.js` agar `script-src 'self'` tetap ketat.
Satu-satunya pengecualian adalah script cleanup warna Nuxt UI; hash-nya
(`sha256-tYCc...`) diizinkan eksplisit di CSP Go dan Caddy.

Penyajian di Go:
- `GET /assets/*` dan `/_nuxt/*`: `Cache-Control: public, max-age=31536000, immutable`.
- `index.html` dan `200.html`/`404.html` bawaan generate: `Cache-Control: no-cache`.
- Rute selain `/api`, `/auth`, `/github`, `/webhooks`, `/healthz`, `/readyz`, `/internal`: fallback ke `index.html` (status 200).
- Header keamanan dasar ditambahkan Caddy (lihat `08` §5.1). CSP `script-src 'self'` + satu hash Nuxt UI; semua script lain dieksternalisasi saat build. `experimental.entryImportMap=false` menghindari inline `<script type="importmap">` yang akan diblokir CSP.

## 11. Pengembangan lokal

```
make dev
# terminal 1: air (Go) di :8080
# terminal 2: nuxt dev di :3000 dengan devProxy ke Go
```
Login GitHub saat dev memakai GitHub App terpisah (callback `http://localhost:3000/auth/github/callback`) atau mode `STRANOS_ENV=development` dengan `DEV_FAKE_LOGIN=true` (hanya dev, ditolak di produksi).

## 12. Testing frontend

- Vitest untuk composables (`useFormat` dan berikutnya); jalankan `npm run test:unit`.
- Playwright E2E (`e2e/`) memakai fixture `/api/v1/**` yang di-mock, server Go nyata untuk hosting SPA, dan Chromium sistem (lokal) atau bundel Playwright (CI). Cakupan: flow, QA responsif 360/768/1280, dan axe.
- `make test-e2e` menjalankan suite E2E; CI menjalankan MariaDB, unit test, dan job E2E terpisah.
- Lint: ESLint (`@nuxt/eslint`) dan `nuxi typecheck` wajib hijau di CI.
