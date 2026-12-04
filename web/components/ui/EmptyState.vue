<script setup lang="ts">
defineProps<{ title: string; description?: string; icon?: string }>()
</script>

<template>
  <div class="flex flex-col items-center justify-center rounded-xl border border-dashed border-white/10 px-6 py-16 text-center">
    <UIcon v-if="icon" :name="icon" class="mb-4 size-10 text-gray-500" />
    <h3 class="text-base font-semibold text-white">{{ title }}</h3>
    <p v-if="description" class="mt-1 max-w-md text-sm text-gray-400">{{ description }}</p>
    <div v-if="$slots.default" class="mt-5">
      <slot />
    </div>
  </div>
</template>
