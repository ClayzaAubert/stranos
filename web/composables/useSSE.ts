export type StreamState = 'connecting' | 'open' | 'reconnecting' | 'polling' | 'closed'

export interface SSECallbacks {
  onState?: (state: StreamState) => void
  fallback?: () => void | Promise<void>
}

export function useSSE(
  url: MaybeRefOrGetter<string | null>,
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  handlers: Record<string, (data: any) => void>,
  callbacks: SSECallbacks = {},
) {
  const state = ref<StreamState>('closed')
  let source: EventSource | null = null
  let failures = 0
  let hiddenAt: number | null = null
  let disposed = false

  function setState(next: StreamState) {
    state.value = next
    callbacks.onState?.(next)
  }

  function close() {
    source?.close()
    source = null
  }

  function open() {
    if (disposed) return
    const target = toValue(url)
    if (!target) return
    close()
    failures = 0
    setState('connecting')
    const es = new EventSource(target, { withCredentials: true })
    source = es
    es.onopen = () => {
      failures = 0
      setState('open')
    }
    es.onerror = () => {
      if (disposed) return
      failures++
      if (failures >= 3) {
        close()
        setState('polling')
        void callbacks.fallback?.()
        return
      }
      setState('reconnecting')
    }
    for (const [name, handler] of Object.entries(handlers)) {
      es.addEventListener(name, (event) => {
        const message = event as MessageEvent<string>
        if (!message.data) return
        try {
          handler(JSON.parse(message.data))
        } catch {
          handler(message.data)
        }
      })
    }
  }

  function onVisibility() {
    if (document.visibilityState === 'hidden') {
      hiddenAt = Date.now()
    } else if (hiddenAt && Date.now() - hiddenAt > 60_000) {
      hiddenAt = null
      open()
    } else {
      hiddenAt = null
    }
  }

  onMounted(() => {
    open()
    document.addEventListener('visibilitychange', onVisibility)
  })
  onScopeDispose(() => {
    disposed = true
    document.removeEventListener('visibilitychange', onVisibility)
    close()
    setState('closed')
  })
  watch(() => toValue(url), (next, prev) => {
    if (next !== prev && next) open()
  })

  return { state, open, close }
}
