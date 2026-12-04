<script setup lang="ts">
const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const route = useRoute()

const tabs = computed(() => [
  { label: t('project.tabs.overview'), to: `/projects/${props.projectId}` },
  { label: t('project.tabs.deployments'), to: `/projects/${props.projectId}/deployments` },
  { label: t('project.tabs.settings'), to: `/projects/${props.projectId}/settings` },
])

function isActive(to: string): boolean {
  if (to === `/projects/${props.projectId}`) {
    return route.path === to
  }
  return route.path.startsWith(to)
}
</script>

<template>
  <nav class="flex gap-1 overflow-x-auto border-b border-white/10" aria-label="Project">
    <NuxtLink
      v-for="tab in tabs"
      :key="tab.to"
      :to="tab.to"
      class="-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm transition"
      :class="isActive(tab.to)
        ? 'border-blue-500 text-white'
        : 'border-transparent text-gray-400 hover:text-white'"
    >
      {{ tab.label }}
    </NuxtLink>
  </nav>
</template>
