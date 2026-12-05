<script setup lang="ts">
const props = defineProps<{ value: string; label?: string }>()
const toast = useToast()
const { t } = useI18n()

async function copy() {
  try {
    await navigator.clipboard.writeText(props.value)
    toast.add({ title: t('common.copied'), color: 'success' })
  } catch {
    toast.add({ title: t('common.copyFailed'), color: 'error' })
  }
}
</script>

<template>
  <UButton
    color="neutral"
    variant="ghost"
    size="xs"
    icon="i-lucide-copy"
    :aria-label="label || t('common.copy')"
    @click="copy"
  />
</template>
