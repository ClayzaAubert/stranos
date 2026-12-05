<script setup lang="ts">
import type { EnvVar } from '~/types/api'

const props = defineProps<{ projectId: string }>()
const { t } = useI18n()
const toast = useToast()

interface Row {
  key: string
  target: 'runtime' | 'build'
  value: string
  preview: string
  updatedAt: string
  isNew: boolean
  deleted: boolean
  revealed: boolean
}

const rows = ref<Row[]>([])
const loading = ref(false)
const saving = ref(false)
const restartNeeded = ref(false)
const importOpen = ref(false)
const importText = ref('')
const importError = ref('')

const KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*$/
const RESERVED = new Set(['PORT', 'HOST'])

async function load() {
  loading.value = true
  try {
    const res = await useApi()<{ data: EnvVar[] }>(`/api/v1/projects/${props.projectId}/env`)
    rows.value = res.data.map(v => ({
      key: v.key,
      target: v.target,
      value: '',
      preview: v.value_preview,
      updatedAt: v.updated_at,
      isNew: false,
      deleted: false,
      revealed: false,
    }))
    restartNeeded.value = false
  } finally {
    loading.value = false
  }
}

onMounted(load)

function add() {
  rows.value.push({ key: '', target: 'runtime', value: '', preview: '', updatedAt: '', isNew: true, deleted: false, revealed: true })
}

function remove(row: Row) {
  if (row.isNew) rows.value = rows.value.filter(r => r !== row)
  else row.deleted = !row.deleted
}

async function reveal(row: Row) {
  if (row.revealed) {
    row.revealed = false
    return
  }
  if (row.value) {
    row.revealed = true
    return
  }
  try {
    const res = await useApi()<{ value: string }>(`/api/v1/projects/${props.projectId}/env/reveal`, {
      method: 'POST',
      body: { key: row.key, target: row.target },
    })
    row.value = res.value
    row.revealed = true
  } catch {
    // Error toast handled centrally.
  }
}

function validKey(key: string): string {
  if (!KEY_RE.test(key)) return t('env.invalid')
  if (RESERVED.has(key)) return t('env.invalid')
  if (key.startsWith('STRANOS_')) return t('env.invalid')
  return ''
}

const errors = computed(() => {
  const map = new Map<Row, string>()
  const seen = new Set<string>()
  for (const row of rows.value) {
    if (row.deleted) continue
    const err = validKey(row.key)
    if (err) map.set(row, err)
    else if (seen.has(row.key)) map.set(row, t('env.invalid'))
    seen.add(row.key)
  }
  return map
})

async function save(apply = false) {
  if (errors.value.size) return
  saving.value = true
  try {
    const set = rows.value
      .filter(r => !r.deleted && (r.isNew || r.value !== ''))
      .map(r => ({ key: r.key, value: r.value, target: r.target }))
    const del = rows.value.filter(r => r.deleted && !r.isNew).map(r => r.key)
    const res = await useApi()<{ requires_restart: boolean }>(
      `/api/v1/projects/${props.projectId}/env${apply ? '?apply=true' : ''}`,
      { method: 'PUT', body: { set, delete: del } },
    )
    restartNeeded.value = res.requires_restart
    toast.add({ title: t('env.saved'), color: 'success' })
    await load()
    if (apply) restartNeeded.value = false
  } finally {
    saving.value = false
  }
}

function parseDotenv(text: string) {
  importError.value = ''
  const parsed: Array<{ key: string; value: string }> = []
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim()
    if (!line || line.startsWith('#')) continue
    const eq = line.indexOf('=')
    if (eq <= 0) {
      importError.value = line
      return
    }
    const key = line.slice(0, eq).trim()
    let value = line.slice(eq + 1).trim()
    if ((value.startsWith('"') && value.endsWith('"')) || (value.startsWith("'") && value.endsWith("'"))) {
      value = value.slice(1, -1)
    }
    if (validKey(key)) {
      importError.value = key
      return
    }
    parsed.push({ key, value })
  }
  for (const item of parsed) {
    const existing = rows.value.find(r => r.key === item.key && !r.deleted)
    if (existing) {
      existing.value = item.value
      existing.revealed = true
    } else {
      rows.value.push({ key: item.key, target: 'runtime', value: item.value, preview: '', updatedAt: '', isNew: true, deleted: false, revealed: true })
    }
  }
  importOpen.value = false
  importText.value = ''
}
</script>

<template>
  <section class="rounded-xl border border-white/10 bg-white/[0.02] p-5">
    <div class="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
      <div>
        <h2 class="font-medium text-white">{{ t('env.title') }}</h2>
        <p class="mt-1 text-sm text-gray-400">{{ t('env.description') }}</p>
      </div>
      <div class="flex gap-2">
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-import" :label="t('env.import')" @click="() => { importOpen = true }" />
        <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-plus" :label="t('env.add')" @click="add" />
      </div>
    </div>

    <div v-if="loading" class="mt-4 space-y-2">
      <USkeleton v-for="i in 3" :key="i" class="h-10" />
    </div>
    <p v-else-if="!rows.length" class="mt-4 text-sm text-gray-400">{{ t('env.empty') }}</p>

    <div v-else class="mt-4 space-y-2">
      <div
        v-for="(row, index) in rows"
        :key="row.key || `new-${index}`"
        class="grid gap-2 rounded-lg border p-2 sm:grid-cols-[1fr_1fr_120px_auto]"
        :class="row.deleted ? 'border-red-500/20 opacity-50' : 'border-white/10'"
      >
        <UInput v-model="row.key" placeholder="KEY" class="mono w-full" :disabled="!row.isNew" />
        <UInput
          v-model="row.value"
          :type="row.revealed ? 'text' : 'password'"
          :placeholder="row.preview || 'value'"
          class="mono w-full"
        />
        <USelect
          v-model="row.target"
          :items="[{ label: t('env.runtime'), value: 'runtime' }, { label: t('env.build'), value: 'build' }]"
          :aria-label="t('env.target')"
          class="w-full"
          :disabled="!row.isNew"
        />
        <div class="flex justify-end gap-1">
          <UButton
            color="neutral"
            variant="ghost"
            size="xs"
            :icon="row.revealed ? 'i-lucide-eye-off' : 'i-lucide-eye'"
            :aria-label="row.revealed ? t('env.hide') : t('env.reveal')"
            @click="reveal(row)"
          />
          <UButton
            color="neutral"
            variant="ghost"
            size="xs"
            :icon="row.deleted ? 'i-lucide-undo-2' : 'i-lucide-trash-2'"
            :aria-label="t('common.delete')"
            @click="remove(row)"
          />
        </div>
        <p v-if="errors.get(row)" class="text-xs text-red-400 sm:col-span-4">{{ errors.get(row) }}</p>
      </div>
    </div>

    <div class="mt-4 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-end">
      <p v-if="restartNeeded" class="text-xs text-amber-300 sm:mr-auto">{{ t('env.requiresRestart') }}</p>
      <UButton size="sm" color="neutral" variant="ghost" :label="t('common.cancel')" @click="load" />
      <UButton size="sm" :loading="saving" :disabled="!!errors.size" :label="t('common.save')" @click="save(false)" />
      <UButton v-if="restartNeeded" size="sm" :loading="saving" icon="i-lucide-rotate-cw" :label="t('env.restartNow')" @click="save(true)" />
    </div>

    <UModal v-model:open="importOpen" :title="t('env.import')">
      <template #body>
        <UTextarea v-model="importText" :placeholder="t('env.importPlaceholder')" :rows="8" class="mono w-full" />
        <p v-if="importError" class="mt-2 text-xs text-red-400">{{ t('env.invalid') }}: {{ importError }}</p>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton color="neutral" variant="ghost" :label="t('common.cancel')" @click="() => { importOpen = false }" />
          <UButton :label="t('env.import')" @click="parseDotenv(importText)" />
        </div>
      </template>
    </UModal>
  </section>
</template>
