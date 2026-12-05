<script setup lang="ts">
import type { Release } from '~/types/api'

const props = defineProps<{ release: Release; projectId: string }>()
const emit = defineEmits<{ updated: [Release] }>()
const { t } = useI18n()
const toast = useToast()
const busy = ref(false)
const confirmOpen = ref(false)

const canPromote = computed(() =>
  (props.release.status === 'ready' && !props.release.is_live)
  || (props.release.status === 'failed' && props.release.failure_stage === 'deploy'),
)
const canCancel = computed(() => ['queued', 'building', 'uploading'].includes(props.release.status))

async function promote() {
  if (busy.value) return
  busy.value = true
  try {
    await useApi()(`/api/v1/projects/${props.projectId}/releases/${props.release.id}/promote`, { method: 'POST' })
    toast.add({ title: t('project.promoted'), color: 'success' })
    confirmOpen.value = false
    emit('updated', { ...props.release, status: 'deploying' })
  } catch {
    // Error toast handled centrally.
  } finally {
    busy.value = false
  }
}

async function cancel() {
  if (busy.value) return
  busy.value = true
  try {
    await useApi()(`/api/v1/releases/${props.release.id}/cancel`, { method: 'POST' })
    toast.add({ title: t('status.canceled'), color: 'neutral' })
    emit('updated', { ...props.release, status: 'canceled' })
  } catch {
    // Error toast handled centrally.
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="flex flex-wrap gap-2">
    <UButton v-if="canPromote" size="sm" :loading="busy" icon="i-lucide-rocket" :label="t('project.promote')" @click="() => { confirmOpen = true }" />
    <UButton v-if="canCancel" size="sm" color="neutral" variant="ghost" :loading="busy" :label="t('common.cancel')" @click="cancel" />
  </div>

  <ConfirmDialog
    v-model:open="confirmOpen"
    :title="t('project.promoteConfirm', { number: release.number })"
    :description="t('project.promoteDescription')"
    :loading="busy"
    :confirm-label="t('project.promote')"
    @confirm="promote"
  />
</template>
