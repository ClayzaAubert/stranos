<script setup lang="ts">
definePageMeta({ layout: 'auth' })
const { t } = useI18n()
const route = useRoute()
const { loadInfo, loadMe, user, loginURL } = useSession()
const info = await loadInfo()

useHead({ title: () => `${t('login.title')} · Stranos` })

if (user.value) {
  await navigateTo(safeNext(route.query.next))
}

const errorKey = computed(() => {
  const e = String(route.query.error || '')
  return ['denied', 'not_allowed', 'state_mismatch', 'github_error'].includes(e) ? e : ''
})

function safeNext(value: unknown): string {
  const next = typeof value === 'string' ? value : '/'
  return next.startsWith('/') && !next.startsWith('//') ? next : '/'
}

onMounted(() => { void loadMe(true) })
</script>

<template>
  <div class="w-full max-w-sm">
    <div class="mb-8 text-center">
      <div class="mx-auto mb-4 grid size-12 place-items-center rounded-xl bg-blue-600 text-xl font-semibold text-white">S</div>
      <h1 class="text-2xl font-semibold tracking-tight text-white">{{ t('login.title') }}</h1>
      <p class="mt-2 text-sm text-gray-400">{{ t('login.subtitle') }}</p>
    </div>

    <UAlert
      v-if="errorKey"
      color="error"
      variant="subtle"
      class="mb-4"
      :title="t(`login.errors.${errorKey}`)"
    />

    <div class="rounded-xl border border-white/10 bg-white/[0.03] p-5">
      <UButton
        :to="loginURL(safeNext(route.query.next))"
        external
        size="lg"
        block
        icon="i-lucide-github"
        :label="t('login.button')"
      />
      <p class="mt-4 text-xs leading-relaxed text-gray-500">{{ t('login.security') }}</p>
    </div>

    <p class="mt-6 text-center text-xs text-gray-600">
      {{ info?.dashboard_domain || 'Stranos' }}<span v-if="info?.version"> · v{{ info.version }}</span>
    </p>
  </div>
</template>
