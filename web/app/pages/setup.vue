<script setup lang="ts">
import type { SetupCheck } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const { t } = useI18n()
const route = useRoute()
const { user, loadMe, info, loadInfo } = useSession()
const checks = ref<SetupCheck[]>([])
const loading = ref(true)
const errorMessage = ref('')
const creatingApp = ref(false)
const appError = ref('')
const token = ref(String(route.query.token || ''))

const admin = computed(() => user.value?.role === 'admin')
const bootstrapMode = computed(() => !user.value && info.value?.github_configured === false)
const needsLogin = computed(() => !user.value && info.value?.github_configured === true)
const githubReady = computed(() => checks.value.some(c => c.id === 'github_app' && c.ok))
const installURL = computed(() => info.value?.github_app_slug
  ? `https://github.com/apps/${info.value.github_app_slug}/installations/new`
  : '')

useHead({ title: () => `${t('setup.title')} · Stranos` })

async function load() {
  loading.value = true
  errorMessage.value = ''
  try {
    const res = await useApi()<{ checks: SetupCheck[] }>('/api/v1/system/setup-status')
    checks.value = res.checks
  } catch (e) {
    errorMessage.value = e instanceof ApiError && e.status === 403 ? t('setup.adminOnly') : (e as Error).message
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  await loadInfo()
  if (!user.value) await loadMe()
  if (admin.value) {
    await load()
  } else {
    loading.value = false
    if (user.value) errorMessage.value = t('setup.adminOnly')
  }
})

function fetchMessage(e: unknown): string {
  const err = e as { data?: { error?: { message?: string } }; message?: string }
  return err?.data?.error?.message || err?.message || 'Request failed'
}

// Build a real form POST: the manifest must be sent to github.com, so a
// cross-origin fetch would be blocked by CORS and CSP.
async function createGitHubApp() {
  if (!admin.value && !token.value) {
    appError.value = t('setup.githubApp.tokenRequired')
    return
  }
  creatingApp.value = true
  appError.value = ''
  try {
    const headers: Record<string, string> = {}
    if (!admin.value && token.value) headers['X-Setup-Token'] = token.value
    const res = await $fetch<{ post_url: string; manifest: unknown }>('/api/v1/setup/github-app', { headers })
    const form = document.createElement('form')
    form.method = 'POST'
    form.action = res.post_url
    const input = document.createElement('input')
    input.type = 'hidden'
    input.name = 'manifest'
    input.value = JSON.stringify(res.manifest)
    form.appendChild(input)
    document.body.appendChild(form)
    form.submit()
  } catch (e) {
    appError.value = fetchMessage(e)
    creatingApp.value = false
  }
}

function label(id: string): string {
  const key = `setup.checks.${id}`
  const msg = t(key)
  return msg === key ? id : msg
}
</script>

<template>
  <div class="mx-auto max-w-3xl">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="text-2xl font-semibold tracking-tight text-white">{{ t('setup.title') }}</h1>
        <p class="mt-1 text-sm text-gray-400">{{ t('setup.subtitle') }}</p>
      </div>
      <UButton
        v-if="admin"
        size="sm"
        color="neutral"
        variant="subtle"
        icon="i-lucide-refresh"
        :loading="loading"
        :label="t('setup.refresh')"
        @click="load"
      />
    </div>

    <UAlert v-if="errorMessage" color="warning" variant="subtle" class="mt-6" :title="errorMessage" />

    <div v-if="needsLogin" class="mt-6 rounded-2xl border border-gray-800 bg-gray-900/40 p-6 text-center">
      <UIcon name="i-lucide-github" class="mx-auto size-8 text-gray-400" />
      <p class="mt-3 text-sm text-gray-300">{{ t('setup.githubApp.signIn') }}</p>
      <UButton
        :to="`/auth/github/login?next=${encodeURIComponent('/setup')}`"
        external
        size="md"
        class="mt-4"
        icon="i-lucide-github"
        :label="t('login.button')"
      />
    </div>

    <div v-else-if="bootstrapMode" class="mt-6 rounded-2xl border border-gray-800 bg-gray-900/40 p-5 sm:p-6">
      <h2 class="text-sm font-semibold text-gray-100">{{ t('setup.githubApp.title') }}</h2>
      <p class="mt-1 text-xs leading-relaxed text-gray-400">{{ t('setup.githubApp.pending') }}</p>
      <label v-if="!token" class="mt-4 block text-xs font-medium text-gray-300" for="setup-token">
        {{ t('setup.githubApp.tokenLabel') }}
      </label>
      <UInput
        v-if="!token"
        id="setup-token"
        v-model="token"
        class="mt-2 max-w-sm"
        :placeholder="t('setup.githubApp.tokenPlaceholder')"
        autocomplete="off"
      />
      <p v-if="!token" class="mt-1 text-xs text-gray-500">{{ t('setup.githubApp.tokenHint') }}</p>
      <UButton
        class="mt-4"
        color="primary"
        icon="i-lucide-github"
        :loading="creatingApp"
        :label="creatingApp ? t('setup.githubApp.creating') : t('setup.githubApp.create')"
        @click="createGitHubApp"
      />
      <p v-if="appError" class="mt-2 break-words text-xs text-red-400">{{ appError }}</p>
    </div>

    <template v-else-if="admin">
      <div class="mt-6 rounded-xl border border-gray-800 bg-gray-900/40 p-4 sm:p-5">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-gray-100">{{ t('setup.githubApp.title') }}</h2>
            <p class="mt-1 text-xs leading-relaxed text-gray-400">
              {{ githubReady ? t('setup.githubApp.configured', { slug: info?.github_app_slug || 'Stranos' }) : t('setup.githubApp.pending') }}
            </p>
          </div>
          <UButton
            v-if="githubReady && installURL"
            :to="installURL"
            target="_blank"
            size="sm"
            color="primary"
            icon="i-lucide-github"
            :label="t('setup.githubApp.install')"
            class="shrink-0"
          />
          <UButton
            v-else-if="!githubReady"
            size="sm"
            color="primary"
            icon="i-lucide-github"
            :loading="creatingApp"
            :label="creatingApp ? t('setup.githubApp.creating') : t('setup.githubApp.create')"
            class="shrink-0"
            @click="createGitHubApp"
          />
        </div>
        <p v-if="appError" class="mt-2 text-xs text-red-400">{{ appError }}</p>
      </div>

      <div v-if="loading" class="mt-6 space-y-2">
        <USkeleton v-for="i in 6" :key="i" class="h-14 rounded-xl" />
      </div>
      <div v-else class="mt-6 space-y-2">
        <div
          v-for="check in checks"
          :key="check.id"
          class="flex items-start gap-3 rounded-xl border px-4 py-3"
          :class="check.ok ? 'border-emerald-500/20 bg-emerald-500/[0.04]' : 'border-amber-500/30 bg-amber-500/[0.05]'"
        >
          <UIcon
            :name="check.ok ? 'i-lucide-check-circle-2' : 'i-lucide-alert-triangle'"
            class="mt-0.5 size-5 shrink-0"
            :class="check.ok ? 'text-emerald-400' : 'text-amber-400'"
          />
          <div class="min-w-0 flex-1">
            <p class="text-sm font-medium text-gray-100">{{ label(check.id) }}</p>
            <p v-if="!check.ok && check.hint" class="mt-0.5 text-xs text-gray-400">{{ check.hint }}</p>
          </div>
          <span class="shrink-0 text-xs" :class="check.ok ? 'text-emerald-400' : 'text-amber-300'">
            {{ check.ok ? t('setup.ok') : t('setup.failed') }}
          </span>
        </div>
      </div>
    </template>
  </div>
</template>
