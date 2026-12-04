# 12. Frontend (Nuxt)

Dashboard dibuat dengan **Nuxt (mode SPA)**, dibuild statis, lalu di-embed ke binary Go. Tidak ada server Node di produksi. Desain visual: `11_UI_DESIGN.md`. Kontrak data: `05_API.md`.

## 1. Keputusan dasar

| Hal | Pilihan | Alasan |
|---|---|---|
| Rendering | `ssr: false` (SPA), `nuxt generate` | Dashboard di balik login, SEO tidak perlu, tanpa Node di server |
| UI kit | `@nuxt/ui` + Tailwind | Komponen aksesibel, tema dark mudah |
| Font | `@nuxt/fonts` (Geist) | Self-host, bebas CDN |
| Ikon | `@nuxt/icon` (set Lucide) | Ringan, di-bundle sesuai pemakaian |
| i18n | `@nuxtjs/i18n` (default `en`, siap `id`) | Semua teks lewat kunci |
| Utilitas | `@vueuse/nuxt` | `useEventSource`, `useClipboard`, dll |
| State | Composables + `useState`; Pinia hanya bila perlu | Sederhana |
| Data | `$fetch` dengan wrapper `useApi` + cache kecil | Same-origin, cookie sesi |
| Tipe | TypeScript ketat; tipe API dihasilkan manual di `types/api.ts` mengikuti `05_API.md` | |

## 2. Konfigurasi

`nuxt.config.ts`:

```ts
export default defineNuxtConfig({
  ssr: false,
  modules: ['@nuxt/ui', '@nuxt/fonts', '@nuxt/icon', '@nuxtjs/i18n', '@vueuse/nuxt'],
  devtools: { enabled: false },
  colorMode: { preference: 'dark', fallback: 'dark', classSuffix: '' },
  css: ['~/assets/css/main.css'],
  fonts: { families: [{ name: 'Geist', provider: 'fontsource' }, { name: 'Geist Mono', provider: 'fontsource' }] },
  i18n: { defaultLocale: 'en', strategy: 'no_prefix', locales: [{ code: 'en', file: 'en.json' }, { code: 'id', file: 'id.json' }] },
  app: { head: { title: 'Stranos', meta: [{ name: 'color-scheme', content: 'dark' }] } },
  nitro: {
    devProxy: {
      '/api':      { target: 'http://127.0.0.1:8080/api',      changeOrigin: false },
      '/auth':     { target: 'http://127.0.0.1:8080/auth',     changeOrigin: false },
      '/github':   { target: 'http://127.0.0.1:8080/github',   changeOrigin: false }
    }
  },
  typescript: { strict: true, typeCheck: true },
  experimental: { payloadExtraction: false }
})
```

`app.config.ts`:

```ts
export default defineAppConfig({
  ui: { colors: { primary: 'blue', neutral: 'neutral' } }
})
```

`assets/css/main.css` memetakan token `11_UI_DESIGN.md` §2 ke variabel Tailwind/Nuxt UI dan memaksa latar `#000`.

## 3. Struktur direktori

```
web/
├── nuxt.config.ts  app.config.ts  package.json  tsconfig.json
├── app.vue
├── assets/css/main.css
├── layouts/
│   ├── default.vue        # top bar + slot
│   └── auth.vue           # untuk /login
├── middleware/
│   └── auth.global.ts     # redirect ke /login bila belum ada sesi
├── pages/
│   ├── index.vue                              # Projects
│   ├── login.vue
│   ├── setup.vue
│   ├── projects/new.vue
│   ├── projects/[id]/index.vue                # Overview
│   ├── projects/[id]/deployments.vue
│   ├── projects/[id]/settings.vue
│   └── deployments/[rid].vue
├── components/
│   ├── app/ (TopBar, UserMenu, MobileMenu)
│   ├── project/ (ProjectCard, ProductionCard, ConfigureForm, EnvEditor)
│   ├── repo/ (RepoList, RepoRow)
│   ├── release/ (ReleaseTable, ReleaseCard, ReleaseActions, DeployTimeline, LogPanel)
│   └── ui/ (StatusBadge, EnvBadge, FrameworkBadge, RelativeTime, EmptyState, ErrorState, ConfirmDialog, CopyButton)
├── composables/
│   ├── useApi.ts          # $fetch + CSRF + error normalisasi
│   ├── useSession.ts      # user, csrf, login state
│   ├── useProjects.ts  useReleases.ts  useRepos.ts
│   ├── useSSE.ts          # EventSource + reconnect + fallback polling
│   └── useFormat.ts       # waktu relatif, ukuran, durasi
├── types/api.ts
├── i18n/locales/en.json  id.json
└── tests/ (Vitest)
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
- Target bundle awal < 250 KB gzip; font disubset (latin) dan `font-display: swap`.
- Hindari library besar (tanpa moment/lodash penuh).
- Cache daftar di `useState` dengan invalidasi lewat SSE.

## 10. Build dan embed

```
cd web && npm ci --no-audit --no-fund && npm run generate   # → .output/public
rm -rf ../internal/httpapi/webui/dist && cp -r .output/public ../internal/httpapi/webui/dist
cd .. && go build -trimpath -ldflags "-s -w" -o bin/stranos ./cmd/stranos
```

Penyajian di Go:
- `GET /assets/*` dan `/_nuxt/*`: `Cache-Control: public, max-age=31536000, immutable`.
- `index.html` dan `200.html`/`404.html` bawaan generate: `Cache-Control: no-cache`.
- Rute selain `/api`, `/auth`, `/github`, `/webhooks`, `/healthz`, `/readyz`, `/internal`: fallback ke `index.html` (status 200).
- Header keamanan dasar ditambahkan Caddy (lihat `08` §5.1); CSP `script-src 'self'` mengharuskan tidak ada inline script (Nuxt generate dikonfigurasi agar tidak menyisipkan; bila perlu pakai nonce/hash).

## 11. Pengembangan lokal

```
make dev
# terminal 1: air (Go) di :8080
# terminal 2: nuxt dev di :3000 dengan devProxy ke Go
```
Login GitHub saat dev memakai GitHub App terpisah (callback `http://localhost:3000/auth/github/callback`) atau mode `STRANOS_ENV=development` dengan `DEV_FAKE_LOGIN=true` (hanya dev, ditolak di produksi).

## 12. Testing frontend

- Vitest + Vue Test Utils untuk composables (`useApi`, `useSSE`, `useFormat`) dan komponen (`StatusBadge`, `DeployTimeline`, `EnvEditor`).
- Playwright (E2E, M8) dengan GitHub dan agent palsu: login → import → deploy → promote.
- Lint: ESLint (`@nuxt/eslint`) dan `nuxi typecheck` wajib hijau di CI.
