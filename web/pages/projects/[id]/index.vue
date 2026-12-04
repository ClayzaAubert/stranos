<script setup lang="ts">
import type { Project, Release } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const route = useRoute()
const id = computed(() => String(route.params.id))
const { t } = useI18n()
const toast = useToast()
const { dateTime } = useFormat()

const project = ref<Project | null>(null)
const releases = ref<Release[]>([])
const loading = ref(true)
const busy = ref(false)
const errorMessage = ref('')

const live = computed(() => releases.value.find(r => r.is_live) || null)
const staged = computed(() => releases.value.find(r => r.is_staged && !r.is_live) || null)
const recent = computed(() => releases.value.slice(0, 5))

useHead({ title: () => project.value ? `${project.value.name} · Stranos` : 'Stranos' })

async function load() {
  loading.value = true
  errorMessage.value = ''
  try {
    const [p, rel] = await Promise.all([
      useApi()<Project>(`/api/v1/projects/${id.value}`),
      useApi()<{ data: Release[] }>(`/api/v1/projects/${id.value}/releases`, { query: { limit: 20 } }),
    ])
    project.value = p
    releases.value = rel.data
  } catch (e) {
    errorMessage.value = messageOf(e)
  } finally {
    loading.value = false
  }
}

onMounted(load)

function messageOf(e: unknown): string {
  if (e instanceof ApiError) {
    const key = `errors.${e.code}`
    const msg = t(key)
    return msg === key ? e.message : msg
  }
  return (e as Error)?.message || t('common.error')
}

async function action(path: string, method: 'POST' = 'POST') {
  busy.value = true
  try {
    await useApi()(`/api/v1/projects/${id.value}/${path}`, { method })
    await load()
  } finally {
    busy.value = false
  }
}

async function redeploy() {
  try {
    await action('deploy')
    toast.add({ title: t('project.deployQueued'), color: 'success' })
  } catch {
    // handled
  }
}

async function togglePause() {
  if (!project.value) return
  try {
    const path = project.value.status === 'paused' ? 'resume' : 'pause'
    await action(path)
    toast.add({ title: project.value.status === 'paused' ? t('project.resumedToast') : t('project.pausedToast'), color: 'success' })
  } catch {
    // handled
  }
}

async function promote(rel: Release) {
  busy.value = true
  try {
    await useApi()(`/api/v1/projects/${id.value}/releases/${rel.id}/promote`, { method: 'POST' })
    toast.add({ title: t('project.promoted'), color: 'success' })
    await load()
  } finally {
    busy.value = false
  }
}

useSSE(
  computed(() => `/api/v1/projects/${id.value}/stream`),
  {
    'project.updated': () => { void load() },
    'release.updated': (data: Release) => {
      const idx = releases.value.findIndex(r => r.id === data.id)
      if (idx >= 0) releases.value[idx] = data
      else if (data.project_id === id.value) releases.value.unshift(data)
    },
  },
  { fallback: load },
)
</script>

<template>
  <div>
    <div v-if="loading && !project" class="space-y-4">
      <USkeleton class="h-8 w-56" />
      <USkeleton class="h-40" />
      <USkeleton class="h-64" />
    </div>

    <UAlert v-else-if="errorMessage" color="error" variant="subtle" :title="t('common.error')" :description="errorMessage" />

    <template v-else-if="project">
      <header class="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h1 class="truncate text-2xl font-semibold tracking-tight text-white">{{ project.name }}</h1>
            <StatusBadge :status="project.status" />
          </div>
          <p class="mono mt-1 truncate text-sm text-gray-500">{{ project.repo.full_name }}</p>
          <a
            :href="project.url"
            target="_blank"
            rel="noopener"
            class="mono mt-1 inline-flex items-center gap-1 text-sm text-blue-300 hover:underline"
          >
            {{ project.url }}
            <UIcon name="i-lucide-external-link" class="size-3.5" />
          </a>
        </div>
        <div class="flex flex-wrap gap-2">
          <UButton
            :to="project.url"
            target="_blank"
            size="sm"
            color="neutral"
            variant="subtle"
            icon="i-lucide-arrow-up-right"
            :label="t('project.visit')"
          />
          <UButton
            size="sm"
            color="neutral"
            variant="subtle"
            icon="i-lucide-rotate-cw"
            :loading="busy"
            :label="t('project.redeploy')"
            @click="redeploy"
          />
          <UButton
            size="sm"
            color="neutral"
            variant="ghost"
            :icon="project.status === 'paused' ? 'i-lucide-play' : 'i-lucide-pause'"
            :label="project.status === 'paused' ? t('project.resume') : t('project.pause')"
            :loading="busy"
            @click="togglePause"
          />
        </div>
      </header>

      <ProjectTabs :project-id="id" class="mt-6" />

      <div class="mt-6 grid gap-4 lg:grid-cols-[1.4fr_1fr]">
        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
          <div class="flex items-center justify-between">
            <h2 class="text-sm font-medium uppercase tracking-wide text-gray-500">{{ t('project.production') }}</h2>
            <UBadge v-if="live" color="success" variant="subtle" size="sm">{{ t('project.live') }}</UBadge>
          </div>

          <template v-if="live">
            <div class="mt-3 flex items-start justify-between gap-3">
              <div class="min-w-0">
                <NuxtLink :to="`/deployments/${live.id}`" class="text-xl font-semibold text-white hover:text-blue-300">
                  #{{ live.number }}
                </NuxtLink>
                <p class="mt-1 truncate text-sm text-gray-300">{{ live.commit?.message || '—' }}</p>
                <p class="mono mt-1 text-xs text-gray-500">{{ live.commit?.sha?.slice(0, 7) }}</p>
              </div>
              <p class="shrink-0 text-xs text-gray-500">{{ dateTime(live.activated_at) }}</p>
            </div>
            <div class="mt-4 flex gap-2">
              <UButton size="xs" color="neutral" variant="ghost" :to="`/deployments/${live.id}`" :label="t('common.view')" />
              <UButton
                v-if="staged"
                size="xs"
                :loading="busy"
                icon="i-lucide-rocket"
                :label="`${t('project.promote')} #${staged.number}`"
                @click="promote(staged)"
              />
            </div>
          </template>
          <div v-else class="mt-3">
            <p class="text-sm text-gray-400">{{ t('project.noProduction') }}</p>
            <UButton
              v-if="staged"
              class="mt-3"
              size="sm"
              :loading="busy"
              icon="i-lucide-rocket"
              :label="`${t('project.promote')} #${staged.number}`"
              @click="promote(staged)"
            />
          </div>
        </section>

        <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5 text-sm">
          <dl class="space-y-3">
            <div class="flex justify-between gap-4">
              <dt class="text-gray-500">{{ t('project.repo') }}</dt>
              <dd class="mono truncate text-gray-200">{{ project.repo.full_name }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="text-gray-500">{{ t('project.branch') }}</dt>
              <dd class="mono truncate text-gray-200">{{ project.production_branch }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="text-gray-500">{{ t('project.runtime') }}</dt>
              <dd class="text-gray-200">{{ project.framework }} · {{ project.runtime_kind }}</dd>
            </div>
            <div class="flex justify-between gap-4">
              <dt class="text-gray-500">{{ t('project.autoPromote') }}</dt>
              <dd class="text-gray-200">{{ project.auto_promote ? 'on' : 'off' }}</dd>
            </div>
          </dl>
          <p class="mt-3 border-t border-white/5 pt-3 text-xs text-gray-500">
            {{ project.auto_promote ? t('project.autoPromoteOn') : t('project.autoPromoteOff') }}
          </p>
        </section>
      </div>

      <section class="mt-6">
        <div class="mb-3 flex items-center justify-between">
          <h2 class="text-sm font-medium uppercase tracking-wide text-gray-500">{{ t('project.recent') }}</h2>
          <UButton size="xs" color="neutral" variant="ghost" :to="`/projects/${id}/deployments`" :label="t('project.viewAll')" />
        </div>
        <ReleaseTable :releases="recent" :project-id="id" />
      </section>
    </template>
  </div>
</template>
