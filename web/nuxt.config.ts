export default defineNuxtConfig({
  ssr: false,
  modules: ['@nuxt/ui', '@nuxt/fonts', '@nuxtjs/i18n', '@vueuse/nuxt', '@nuxt/eslint'],
  components: [{ path: '~/components', pathPrefix: false }],
  devtools: { enabled: false },
  colorMode: { preference: 'dark', fallback: 'dark', classSuffix: '' },
  // The dashboard is a static SPA embedded in the Go binary; there is no
  // Nitro server to serve icons or fonts at runtime. Bundle both locally.
  icon: {
    mode: 'svg',
    provider: 'none',
    clientBundle: {
      scan: {
        globInclude: ['app/**/*.{vue,ts}', 'node_modules/@nuxt/ui/dist/**'],
        globExclude: [],
      },
      icons: [
        'lucide:chevron-down',
        'lucide:chevron-up',
        'lucide:chevron-left',
        'lucide:chevron-right',
        'lucide:check',
        'lucide:x',
        'lucide:minus',
        'lucide:search',
        'lucide:loader-circle',
        'lucide:menu',
      ],
      sizeLimitKb: 512,
    },
  },
  css: ['~/assets/css/main.css'],
  fonts: {
    families: [
      { name: 'IBM Plex Sans', provider: 'fontsource', weights: [400, 500, 600], styles: ['normal'], subsets: ['latin'] },
      { name: 'IBM Plex Mono', provider: 'fontsource', weights: [400, 500], styles: ['normal'], subsets: ['latin'] },
    ],
  },
  i18n: {
    defaultLocale: 'en',
    strategy: 'no_prefix',
    locales: [
      { code: 'en', name: 'English', file: 'en.json' },
      { code: 'id', name: 'Bahasa Indonesia', file: 'id.json' },
    ],
    detectBrowserLanguage: { useCookie: true, cookieKey: 'stranos_locale', redirectOn: 'root' },
  },
  app: {
    head: {
      title: 'Stranos',
      htmlAttrs: { lang: 'en' },
      meta: [
        { name: 'color-scheme', content: 'dark' },
        { name: 'viewport', content: 'width=device-width, initial-scale=1' },
        { name: 'theme-color', content: '#000000' },
        { name: 'description', content: 'Deploy from GitHub to your own server. Builds on GitHub Actions, runs on systemd. No Docker.' },
        { property: 'og:title', content: 'Stranos' },
        { property: 'og:description', content: 'Deploy from GitHub to your own server. Builds on GitHub Actions, runs on systemd. No Docker.' },
        { property: 'og:image', content: '/og-image.png' },
        { property: 'og:type', content: 'website' },
        { name: 'twitter:card', content: 'summary_large_image' },
        { name: 'twitter:image', content: '/og-image.png' },
      ],
      link: [
        { rel: 'icon', type: 'image/svg+xml', href: '/logo-icon.svg' },
        { rel: 'apple-touch-icon', href: '/avatar.png' },
      ],
    },
  },
  vite: {
    server: {
      proxy: {
        '/api': { target: 'http://127.0.0.1:8080', changeOrigin: false },
        '/auth': { target: 'http://127.0.0.1:8080', changeOrigin: false },
        '/github': { target: 'http://127.0.0.1:8080', changeOrigin: false },
        '/webhooks': { target: 'http://127.0.0.1:8080', changeOrigin: false },
      },
    },
  },
  typescript: { strict: true, typeCheck: false },
  // Hash-stable entry import maps require an inline <script type="importmap">,
  // which a strict `script-src 'self'` CSP blocks. Ship normal chunk imports.
  experimental: { payloadExtraction: false, entryImportMap: false },
  devServer: { port: 3000 },
})
