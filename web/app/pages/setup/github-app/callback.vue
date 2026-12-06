<script setup lang="ts">
const { t } = useI18n()
const route = useRoute()
const { user, csrf, loadMe } = useSession()
const state = ref<'working' | 'done' | 'failed'>('working')
const message = ref('')
const slug = ref('')

useHead({ title: () => `${t('setup.appCallback.title')} · Stranos` })

function fetchMessage(e: unknown): string {
  const err = e as { data?: { error?: { message?: string } }; message?: string }
  return err?.data?.error?.message || err?.message || 'Request failed'
}

onMounted(async () => {
  if (!user.value) await loadMe()
  const code = String(route.query.code || '')
  const setupState = String(route.query.state || '')
  if (!code || !setupState) {
    state.value = 'failed'
    message.value = t('setup.appCallback.missing')
    return
  }
  try {
    const headers: Record<string, string> = {}
    if (csrf.value) headers['X-CSRF-Token'] = csrf.value
    const res = await $fetch<{ slug: string }>('/api/v1/setup/github-app', {
      method: 'POST',
      body: { code, state: setupState },
      headers,
    })
    slug.value = res.slug
    state.value = 'done'
  } catch (e) {
    state.value = 'failed'
    message.value = fetchMessage(e)
  }
})
</script>

<template>
  <div class="mx-auto flex max-w-lg flex-col items-center py-16 text-center">
    <UIcon
      :name="state === 'working' ? 'i-lucide-loader-circle' : state === 'done' ? 'i-lucide-check-circle-2' : 'i-lucide-alert-triangle'"
      class="size-10"
      :class="{
        'animate-spin text-gray-400': state === 'working',
        'text-emerald-400': state === 'done',
        'text-amber-400': state === 'failed',
      }"
    />
    <h1 class="mt-4 text-xl font-semibold text-white">{{ t('setup.appCallback.title') }}</h1>
    <p class="mt-2 text-sm text-gray-400">
      {{ state === 'working' ? t('setup.appCallback.working') : state === 'done' ? t('setup.appCallback.done') : t('setup.appCallback.failed') }}
    </p>
    <p v-if="message" class="mt-2 break-words text-xs text-red-400">{{ message }}</p>
    <p v-if="state === 'done' && slug" class="mt-2 text-xs text-gray-500">{{ slug }}</p>
    <UButton
      v-if="state === 'done' && !user"
      :to="`/auth/github/login?next=${encodeURIComponent('/setup')}`"
      external
      class="mt-6"
      icon="i-lucide-github"
      :label="t('setup.appCallback.signIn')"
    />
    <UButton
      v-if="state !== 'working'"
      to="/setup"
      class="mt-6"
      color="neutral"
      variant="subtle"
      :label="t('setup.appCallback.back')"
    />
  </div>
</template>
