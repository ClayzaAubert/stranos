<script setup lang="ts">
import type { Release } from '~/types/api'

const props = defineProps<{ releases: Release[]; projectId: string }>()
const { t } = useI18n()

function shortSha(sha?: string | null): string {
  return sha ? sha.slice(0, 7) : '—'
}
</script>

<template>
  <div class="overflow-x-auto rounded-xl border border-white/10">
    <table class="w-full min-w-[640px] text-left text-sm">
      <thead class="border-b border-white/10 text-xs uppercase tracking-wide text-gray-400">
        <tr>
          <th class="px-4 py-3 font-medium">{{ t('releases.number') }}</th>
          <th class="px-4 py-3 font-medium">{{ t('releases.commit') }}</th>
          <th class="px-4 py-3 font-medium">{{ t('releases.status') }}</th>
          <th class="px-4 py-3 font-medium">{{ t('releases.created') }}</th>
        </tr>
      </thead>
      <tbody class="divide-y divide-white/5">
        <tr
          v-for="rel in props.releases"
          :key="rel.id"
          class="transition hover:bg-white/[0.03]"
        >
          <td class="px-4 py-3">
            <NuxtLink :to="`/deployments/${rel.id}`" class="flex items-center gap-2 text-white hover:text-blue-300">
              <span class="mono">#{{ rel.number }}</span>
              <UBadge v-if="rel.is_live" color="success" variant="subtle" size="sm">{{ t('releases.live') }}</UBadge>
            </NuxtLink>
          </td>
          <td class="max-w-[280px] px-4 py-3">
            <NuxtLink :to="`/deployments/${rel.id}`" class="block truncate text-gray-300 hover:text-white">
              <span class="mono text-xs text-gray-400">{{ shortSha(rel.commit?.sha) }}</span>
              {{ rel.commit?.message || '—' }}
            </NuxtLink>
          </td>
          <td class="px-4 py-3"><StatusBadge :status="rel.status" /></td>
          <td class="px-4 py-3 text-gray-400"><RelativeTime :value="rel.created_at" /></td>
        </tr>
      </tbody>
    </table>
    <div v-if="!props.releases.length" class="p-8 text-center text-sm text-gray-400">
      {{ t('releases.empty') }}
    </div>
  </div>
</template>
