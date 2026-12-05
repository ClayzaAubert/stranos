<script setup lang="ts">
import type { Project } from '~/types/api'

const props = defineProps<{ project: Project }>()
const { t } = useI18n()
const { relativeTime } = useFormat()

const activeNumber = computed(() => props.project.active_release?.number ?? null)
const latest = computed(() => props.project.latest_release)
</script>

<template>
  <NuxtLink
    :to="`/projects/${project.id}`"
    class="group flex flex-col rounded-xl border border-white/10 bg-white/[0.02] p-4 transition hover:border-white/20 hover:bg-white/[0.04]"
  >
    <div class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <h3 class="truncate font-medium text-white group-hover:text-blue-300">{{ project.name }}</h3>
        <p class="mono truncate text-xs text-gray-400">{{ project.repo.full_name }}</p>
      </div>
      <StatusBadge :status="project.status" />
    </div>

    <div class="mt-4 flex flex-wrap items-center gap-2 text-xs">
      <span class="rounded-md border border-white/10 px-2 py-0.5 text-gray-400">{{ project.framework }}</span>
      <span class="rounded-md border border-white/10 px-2 py-0.5 text-gray-400">{{ project.runtime_kind }}</span>
      <span v-if="project.repo.private" class="rounded-md border border-amber-500/30 px-2 py-0.5 text-amber-300">private</span>
    </div>

    <div class="mt-auto flex items-end justify-between gap-3 pt-5">
      <div class="min-w-0">
        <p class="text-xs text-gray-400">{{ t('projects.production') }}</p>
        <p v-if="activeNumber" class="text-sm text-gray-200">
          #{{ activeNumber }}
          <span class="text-gray-400">·</span>
          <span class="text-gray-400">{{ relativeTime(project.active_release?.activated_at) }}</span>
        </p>
        <p v-else class="text-sm text-gray-400">{{ t('projects.noDeployment') }}</p>
      </div>
      <div v-if="latest" class="text-right">
        <p class="text-xs text-gray-400">{{ t('projects.latest') }}</p>
        <p class="text-sm text-gray-300">#{{ latest.number }}</p>
      </div>
    </div>
  </NuxtLink>
</template>
