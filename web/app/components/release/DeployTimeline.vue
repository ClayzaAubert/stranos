<script setup lang="ts">
import type { DeployEvent } from '~/types/api'

const props = defineProps<{ events: DeployEvent[]; status: string }>()
const { t } = useI18n()
const { relativeTime } = useFormat()

const stages = ['queued', 'building', 'uploading', 'deploying', 'ready'] as const

function stageState(stage: string): 'done' | 'active' | 'failed' | 'pending' {
  const order = stages as readonly string[]
  const idx = order.indexOf(stage)
  const currentIdx = order.indexOf(props.status)
  if (props.status === 'failed') {
    const failedIdx = Math.max(0, currentIdx)
    if (idx < failedIdx) return 'done'
    if (idx === failedIdx) return 'failed'
    return 'pending'
  }
  if (props.status === 'canceled') {
    if (idx <= currentIdx) return 'done'
    return 'pending'
  }
  if (currentIdx === -1) return 'pending'
  if (idx < currentIdx) return 'done'
  if (idx === currentIdx) return 'active'
  return 'pending'
}

function stageLabel(stage: string): string {
  const key = `status.${stage}`
  const msg = t(key)
  return msg === key ? stage : msg
}
</script>

<template>
  <div>
    <ol class="grid gap-2 sm:grid-cols-5">
      <li
        v-for="stage in stages"
        :key="stage"
        class="flex items-center gap-2 rounded-lg border px-3 py-2 text-sm"
        :class="{
          'border-emerald-500/30 bg-emerald-500/5 text-emerald-300': stageState(stage) === 'done',
          'border-blue-500/40 bg-blue-500/10 text-blue-200': stageState(stage) === 'active',
          'border-red-500/40 bg-red-500/10 text-red-300': stageState(stage) === 'failed',
          'border-white/10 text-gray-400': stageState(stage) === 'pending',
        }"
      >
        <UIcon
          :name="stageState(stage) === 'done' ? 'i-lucide-check' : stageState(stage) === 'failed' ? 'i-lucide-x' : stageState(stage) === 'active' ? 'i-lucide-loader-circle' : 'i-lucide-circle'"
          class="size-4 shrink-0"
          :class="{ 'animate-spin': stageState(stage) === 'active' }"
        />
        <span>{{ stageLabel(stage) }}</span>
      </li>
    </ol>

    <ul v-if="props.events.length" class="mt-5 space-y-3 sm:space-y-2">
      <li v-for="event in props.events" :key="event.id" class="flex flex-col gap-1 text-sm sm:flex-row sm:items-baseline sm:gap-3">
        <span class="flex items-center gap-2 sm:contents">
          <span class="mono shrink-0 text-xs text-gray-400">{{ relativeTime(event.created_at) }}</span>
          <span
            class="shrink-0 rounded border border-white/10 px-1.5 py-0.5 text-[10px] uppercase tracking-wide"
            :class="event.level === 'error' ? 'text-red-300' : event.level === 'warn' ? 'text-amber-300' : 'text-gray-400'"
          >{{ event.stage }}</span>
        </span>
        <span class="break-words" :class="event.level === 'error' ? 'text-red-300' : 'text-gray-300'">{{ event.message }}</span>
      </li>
    </ul>
    <p v-else class="mt-4 text-sm text-gray-400">{{ t('release.noEvents') }}</p>
  </div>
</template>
