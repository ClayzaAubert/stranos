<script setup lang="ts">
const { t } = useI18n()
const { projects, loading, error, list } = useProjects()
const query = ref('')
const refreshing = ref(false)

useHead({ title: () => `Stranos · ${t('projects.title')}` })

async function load() {
  try {
    await list(query.value.trim())
  } catch {
    // error state shown below
  }
}

let timer: ReturnType<typeof setTimeout> | undefined
watch(query, () => {
  clearTimeout(timer)
  timer = setTimeout(load, 300)
})

onMounted(load)

async function manualRefresh() {
  refreshing.value = true
  await load()
  refreshing.value = false
}
</script>

<template>
  <div>
    <div class="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="text-2xl font-semibold tracking-tight text-white">{{ t('projects.title') }}</h1>
        <p class="mt-1 text-sm text-gray-400">{{ t('projects.subtitle') }}</p>
      </div>
      <div class="flex gap-2">
        <UInput v-model="query" icon="i-lucide-search" :placeholder="t('projects.searchPlaceholder')" class="w-full sm:w-64" />
        <UButton color="neutral" variant="ghost" icon="i-lucide-refresh" :loading="refreshing" :aria-label="t('common.refresh')" @click="manualRefresh" />
        <UButton to="/projects/new" icon="i-lucide-plus" :label="t('projects.create')" />
      </div>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" class="mt-6" :title="t('common.error')" :description="error" />

    <div v-if="loading && !projects.length" class="mt-8 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      <USkeleton v-for="i in 6" :key="i" class="h-44 rounded-xl" />
    </div>

    <EmptyState
      v-else-if="!projects.length"
      class="mt-8"
      icon="i-lucide-layers"
      :title="t('projects.empty.title')"
      :description="t('projects.empty.description')"
    >
      <UButton to="/projects/new" icon="i-lucide-plus" :label="t('projects.create')" />
    </EmptyState>

    <div v-else class="mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      <ProjectCard v-for="project in projects" :key="project.id" :project="project" />
    </div>
  </div>
</template>
