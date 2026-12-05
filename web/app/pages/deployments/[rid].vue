<script setup lang="ts">
import type { DeployEvent, Release } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const route = useRoute()
const rid = computed(() => String(route.params.rid))
const { t } = useI18n()
const { dateTime, bytes, duration } = useFormat()

const release = ref<Release | null>(null)
const events = ref<DeployEvent[]>([])
const loading = ref(true)
const errorMessage = ref('')
const logPanel = ref<{ append: (lines: string[]) => void } | null>(null)
const streamState = ref<string>('connecting')
const logOffset = ref(0)
let pollTimer: ReturnType<typeof setInterval> | null = null

useHead({ title: () => release.value ? `${t('release.title', { number: release.value.number })} · Stranos` : 'Stranos' })

async function loadRelease() {
  release.value = await useApi()<Release>(`/api/v1/releases/${rid.value}`)
}

async function loadEvents() {
  const res = await useApi()<{ data: DeployEvent[] }>(`/api/v1/releases/${rid.value}/events`)
  events.value = res.data
}

async function loadLogs() {
  const text = await useApi()(`/api/v1/releases/${rid.value}/logs`, {
    query: { offset: logOffset.value },
    responseType: 'text',
  }) as unknown as string
  if (typeof text === 'string' && text) {
    logPanel.value?.append(text.split('\n'))
    logOffset.value += new Blob([text]).size
  }
}

async function load() {
  loading.value = true
  errorMessage.value = ''
  try {
    await Promise.all([loadRelease(), loadEvents()])
    await nextTick()
    await loadLogs()
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? e.message : t('common.error')
  } finally {
    loading.value = false
  }
}

onMounted(load)

async function poll() {
  try {
    await loadRelease()
    await loadEvents()
    await loadLogs()
  } catch {
    // keep the last state visible
  }
}

function startPolling() {
  if (pollTimer) return
  pollTimer = setInterval(poll, 5000)
}

function stopPolling() {
  if (pollTimer) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

onScopeDispose(stopPolling)

useSSE(
  computed(() => `/api/v1/releases/${rid.value}/stream?logs=1`),
  {
    'release.updated': (data: Release) => {
      release.value = data
    },
    'release.event': (data: DeployEvent) => {
      if (!events.value.some(e => e.id === data.id)) events.value.push(data)
    },
    log: (data: { offset: number; lines: string[] }) => {
      logPanel.value?.append(data.lines || [])
      logOffset.value = Math.max(logOffset.value, data.offset || 0)
    },
    end: () => {
      stopPolling()
      streamState.value = 'closed'
      void loadRelease()
    },
  },
  {
    onState: (state) => {
      streamState.value = state
      if (state === 'polling') startPolling()
      else stopPolling()
    },
    fallback: poll,
  },
)
</script>

<template>
  <div class="mx-auto max-w-5xl">
    <div v-if="loading && !release" class="space-y-4">
      <USkeleton class="h-8 w-56" />
      <USkeleton class="h-24" />
      <USkeleton class="h-96" />
    </div>

    <UAlert v-else-if="errorMessage" color="error" variant="subtle" :title="t('common.error')" :description="errorMessage" />

    <template v-else-if="release">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div>
          <NuxtLink :to="`/projects/${release.project_id}/deployments`" class="text-sm text-gray-400 hover:text-white">
            ← {{ t('releases.title') }}
          </NuxtLink>
          <div class="mt-1 flex flex-wrap items-center gap-2">
            <h1 class="text-2xl font-semibold tracking-tight text-white">{{ t('release.title', { number: release.number }) }}</h1>
            <StatusBadge :status="release.status" />
            <UBadge v-if="release.is_live" color="success" variant="subtle" size="sm">{{ t('project.live') }}</UBadge>
          </div>
          <p class="mt-1 max-w-2xl truncate text-sm text-gray-300">{{ release.commit?.message || '—' }}</p>
          <p class="mono mt-1 text-xs text-gray-400">{{ release.commit?.sha }}</p>
        </div>
        <ReleaseActions :release="release" :project-id="release.project_id" @updated="release = $event" />
      </div>

      <div v-if="release.status === 'failed'" class="mt-4 rounded-xl border border-red-500/30 bg-red-500/5 p-4">
        <p class="text-sm font-medium text-red-300">{{ t('release.failure') }}</p>
        <p class="mt-1 text-sm text-red-200/80">
          <span v-if="release.failure_stage">{{ t('release.failureStage', { stage: release.failure_stage }) }} · </span>
          {{ release.failure_reason || '—' }}
        </p>
      </div>

      <section class="mt-6 rounded-xl border border-white/10 bg-white/[0.02] p-5">
        <h2 class="text-sm font-medium uppercase tracking-wide text-gray-400">{{ t('release.timeline') }}</h2>
        <div class="mt-4">
          <DeployTimeline :events="events" :status="release.status" />
        </div>
      </section>

      <div class="mt-4 grid gap-4 lg:grid-cols-[1fr_1fr]">
        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5 text-sm">
          <h2 class="text-sm font-medium uppercase tracking-wide text-gray-400">{{ t('release.commit') }}</h2>
          <dl class="mt-3 space-y-2">
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.author') }}</dt>
              <dd class="text-gray-200">{{ release.commit?.author || '—' }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.started') }}</dt>
              <dd class="text-gray-200">{{ dateTime(release.started_at) }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.finished') }}</dt>
              <dd class="text-gray-200">{{ dateTime(release.finished_at) }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('releases.duration') }}</dt>
              <dd class="text-gray-200">{{ duration(release.durations.build_s) }}</dd>
            </div>
            <div v-if="release.run?.url" class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.run') }}</dt>
              <dd>
                <a :href="release.run.url" target="_blank" rel="noopener" class="text-blue-300 hover:underline">
                  #{{ release.run.id }}
                </a>
              </dd>
            </div>
          </dl>
        </section>

        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5 text-sm">
          <h2 class="text-sm font-medium uppercase tracking-wide text-gray-400">{{ t('release.artifact') }}</h2>
          <dl class="mt-3 space-y-2">
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.size') }}</dt>
              <dd class="text-gray-200">{{ release.purged ? t('release.purged') : bytes(release.artifact?.size) }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.sha256') }}</dt>
              <dd class="mono min-w-0 max-w-[220px] truncate text-xs text-gray-300">{{ release.artifact?.sha256 || '—' }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="whitespace-nowrap text-gray-400">{{ t('release.activated') }}</dt>
              <dd class="text-gray-200">{{ dateTime(release.activated_at) }}</dd>
            </div>
          </dl>
        </section>
      </div>

      <section class="mt-4">
        <h2 class="mb-2 text-sm font-medium uppercase tracking-wide text-gray-400">{{ t('release.logs') }}</h2>
        <LogPanel ref="logPanel" :state="streamState" />
      </section>
    </template>
  </div>
</template>
