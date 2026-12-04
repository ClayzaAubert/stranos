<script setup lang="ts">
import type { SetupCheck } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const { t } = useI18n()
const { user, loadMe } = useSession()
const checks = ref<SetupCheck[]>([])
const loading = ref(true)
const errorMessage = ref('')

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
  if (!user.value) await loadMe()
  if (user.value?.role === 'admin') await load()
  else {
    loading.value = false
    errorMessage.value = t('setup.adminOnly')
  }
})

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
        v-if="user?.role === 'admin'"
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
  </div>
</template>
