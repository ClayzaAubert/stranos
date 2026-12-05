<script setup lang="ts">
import type { Project, Release, ReleaseStatus } from '~/types/api'
import { ApiError } from '~/composables/useApi'

const route = useRoute()
const id = computed(() => String(route.params.id))
const { t } = useI18n()
const project = ref<Project | null>(null)
const releases = ref<Release[]>([])
const loading = ref(true)
const errorMessage = ref('')
const status = ref<ReleaseStatus | 'all'>('all')

const filters = computed(() => [
  { label: t('common.all'), value: 'all' },
  ...(['queued', 'building', 'uploading', 'deploying', 'ready', 'failed', 'canceled'] as ReleaseStatus[]).map(s => ({
    label: t(`status.${s}`), value: s,
  })),
])

async function load() {
  loading.value = true
  errorMessage.value = ''
  try {
    const [p, rel] = await Promise.all([
      useApi()<Project>(`/api/v1/projects/${id.value}`),
      useApi()<{ data: Release[] }>(`/api/v1/projects/${id.value}/releases`, {
        query: { limit: 100, status: status.value === 'all' ? undefined : status.value },
      }),
    ])
    project.value = p
    releases.value = rel.data
  } catch (e) {
    errorMessage.value = e instanceof ApiError ? e.message : t('common.error')
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(status, load)

useSSE(
  computed(() => `/api/v1/projects/${id.value}/stream`),
  {
    'project.updated': () => { void load() },
    'release.updated': (data: Release) => {
      if (status.value !== 'all' && data.status !== status.value) {
        releases.value = releases.value.filter(r => r.id !== data.id)
        return
      }
      const idx = releases.value.findIndex(r => r.id === data.id)
      if (idx >= 0) releases.value[idx] = data
      else releases.value.unshift(data)
    },
  },
  { fallback: load },
)
</script>

<template>
  <div>
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <NuxtLink :to="`/projects/${id}`" class="text-sm text-gray-400 hover:text-white">← {{ project?.name || t('nav.projects') }}</NuxtLink>
        <h1 class="mt-1 text-2xl font-semibold tracking-tight text-white">{{ t('releases.title') }}</h1>
      </div>
      <USelect v-model="status" :items="filters" class="w-full sm:w-44" :aria-label="t('releases.status')" />
    </div>

    <ProjectTabs :project-id="id" class="mt-4" />

    <UAlert v-if="errorMessage" color="error" variant="subtle" class="mt-6" :title="t('common.error')" :description="errorMessage" />

    <div v-if="loading && !releases.length" class="mt-6 space-y-2">
      <USkeleton v-for="i in 6" :key="i" class="h-12" />
    </div>
    <ReleaseTable v-else class="mt-6" :releases="releases" :project-id="id" />
  </div>
</template>
