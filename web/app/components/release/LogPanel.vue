<script setup lang="ts">
const props = defineProps<{ state?: string }>()
const { t } = useI18n()
const box = ref<HTMLElement | null>(null)
const paused = ref(false)
const wrap = ref(false)
const copyLabel = ref('')
const buffer = ref<string[]>([])
const total = ref(0)
const MAX_LINES = 50000

const displayLines = computed(() => {
  return buffer.value
})

const streamLabel = computed(() => {
  switch (props.state) {
    case 'open': return t('release.stream.open')
    case 'reconnecting': return t('release.stream.reconnecting')
    case 'polling': return t('release.stream.polling')
    default: return t('release.stream.connecting')
  }
})

function ansiToSegments(line: string): Array<{ text: string; cls: string }> {
  const segs: Array<{ text: string; cls: string }> = []
  const re = new RegExp(String.fromCharCode(27) + '\\[([0-9;]*)m', 'g')
  let last = 0
  let cls = ''
  let m: RegExpExecArray | null
  while ((m = re.exec(line))) {
    if (m && m.index > last) segs.push({ text: line.slice(last, m.index), cls })
    const codes = (m[1] || '').split(';').filter(Boolean)
    if (!codes.length || codes.includes('0')) cls = ''
    else {
      const classes: string[] = []
      for (const c of codes) {
        if (c === '31' || c === '91') classes.push('text-red-400')
        else if (c === '32' || c === '92') classes.push('text-emerald-400')
        else if (c === '33' || c === '93') classes.push('text-amber-300')
        else if (c === '34' || c === '94') classes.push('text-blue-300')
        else if (c === '35' || c === '95') classes.push('text-fuchsia-300')
        else if (c === '36' || c === '96') classes.push('text-cyan-300')
        else if (c === '1') classes.push('font-semibold')
      }
      cls = classes.join(' ')
    }
    last = re.lastIndex
  }
  if (last < line.length) segs.push({ text: line.slice(last), cls })
  return segs
}

function append(lines: string[]) {
  if (!lines.length) return
  buffer.value.push(...lines.map(l => l.replace(/\r$/, '')))
  total.value += lines.length
  const overflow = buffer.value.length - MAX_LINES
  if (overflow > 0) {
    buffer.value.splice(0, overflow)
    buffer.value.unshift(`… ${overflow} older lines dropped …`)
  }
  if (!paused.value) {
    void nextTick(() => {
      if (box.value) box.value.scrollTop = box.value.scrollHeight
    })
  }
}

function onScroll() {
  const el = box.value
  if (!el) return
  const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24
  if (!atBottom) paused.value = true
}

function resume() {
  paused.value = false
  if (box.value) box.value.scrollTop = box.value.scrollHeight
}

async function copy() {
  try {
    await navigator.clipboard.writeText(buffer.value.join('\n'))
    copyLabel.value = t('common.copied')
  } catch {
    copyLabel.value = t('common.copyFailed')
  }
  setTimeout(() => { copyLabel.value = '' }, 1500)
}

function download() {
  const blob = new Blob([buffer.value.join('\n')], { type: 'text/plain' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = 'build.log'
  a.click()
  URL.revokeObjectURL(url)
}

defineExpose({ append, total })
</script>

<template>
  <section class="rounded-xl border border-white/10 bg-black/40">
    <header class="flex flex-wrap items-center gap-2 border-b border-white/10 px-3 py-2">
      <span class="flex items-center gap-1.5 text-xs text-gray-400">
        <span class="size-1.5 rounded-full" :class="state === 'open' ? 'bg-emerald-400' : 'bg-gray-500'" />
        {{ streamLabel }}
      </span>
      <span class="text-xs text-gray-400">{{ total }} lines</span>
      <div class="ml-auto flex items-center gap-1">
        <UButton
          v-if="paused"
          size="xs"
          color="primary"
          variant="subtle"
          icon="i-lucide-arrow-down"
          :label="t('common.refresh')"
          @click="resume"
        />
        <UButton v-else size="xs" color="neutral" variant="ghost" icon="i-lucide-pause" :label="t('common.pause')" @click="() => { paused = true }" />
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-wrap-text" :aria-label="t('release.logs')" :class="{ 'text-blue-300': wrap }" @click="() => { wrap = !wrap }" />
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-copy" :label="copyLabel || t('common.copy')" @click="copy" />
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-download" :aria-label="t('release.logs')" @click="download" />
      </div>
    </header>
    <div
      ref="box"
      role="log"
      tabindex="0"
      :aria-label="t('release.logs')"
      class="mono h-96 overflow-auto p-3 text-xs leading-relaxed"
      :class="wrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'"
      @scroll.passive="onScroll"
    >
      <p v-if="!displayLines.length" class="text-gray-400">{{ t('release.noLogs') }}</p>
      <div v-for="(line, i) in displayLines" :key="i">
        <span v-for="(seg, j) in ansiToSegments(line)" :key="j" :class="seg.cls">{{ seg.text }}</span>
      </div>
    </div>
  </section>
</template>
