export default defineNuxtConfig({
  ssr: false,
  modules: ['@nuxt/ui', '@nuxt/fonts', '@nuxtjs/i18n', '@vueuse/nuxt', '@nuxt/eslint'],
  components: [{ path: '~/components', pathPrefix: false }],
  devtools: { enabled: false },
  colorMode: { preference: 'dark', fallback: 'dark', classSuffix: '' },
  css: ['~/assets/css/main.css'],
  fonts: {
    families: [
      { name: 'Geist', provider: 'fontsource' },
      { name: 'Geist Mono', provider: 'fontsource' },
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
      meta: [
        { name: 'color-scheme', content: 'dark' },
        { name: 'viewport', content: 'width=device-width, initial-scale=1' },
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
  experimental: { payloadExtraction: false },
  devServer: { port: 3000 },
})
