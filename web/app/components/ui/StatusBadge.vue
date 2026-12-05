<script setup lang="ts">
const props = defineProps<{ status: string }>()
const { t } = useI18n()

const color = computed(() => {
  switch (props.status) {
    case 'ready':
    case 'active':
      return 'success' as const
    case 'building':
    case 'uploading':
    case 'deploying':
    case 'provisioning':
    case 'pending_merge':
      return 'warning' as const
    case 'queued':
      return 'info' as const
    case 'failed':
    case 'error':
      return 'error' as const
    case 'paused':
    case 'canceled':
      return 'neutral' as const
    default:
      return 'neutral' as const
  }
})

const label = computed(() => {
  const key = `status.${props.status}`
  const translated = t(key)
  return translated === key ? props.status : translated
})
</script>

<template>
  <UBadge :color="color" variant="subtle" size="sm" class="capitalize">
    {{ label }}
  </UBadge>
</template>
