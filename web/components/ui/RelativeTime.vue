<script setup lang="ts">
const props = defineProps<{ value?: string | null }>()
const { relativeTime, dateTime } = useFormat()
const label = computed(() => (props.value ? relativeTime(props.value) : '—'))
const title = computed(() => (props.value ? dateTime(props.value) : ''))
</script>

<template>
  <time :datetime="value || undefined" :title="title" class="text-sm text-gray-400">{{ label }}</time>
</template>
