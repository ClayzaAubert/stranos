export function useFormat() {
  const { locale } = useI18n()

  function relativeTime(value?: string | null): string {
    if (!value) return '—'
    const date = new Date(value)
    const diff = date.getTime() - Date.now()
    const abs = Math.abs(diff)
    const rtf = new Intl.RelativeTimeFormat(locale.value, { numeric: 'auto' })
    const units: Array<[Intl.RelativeTimeFormatUnit, number]> = [
      ['year', 365 * 24 * 3600 * 1000],
      ['month', 30 * 24 * 3600 * 1000],
      ['week', 7 * 24 * 3600 * 1000],
      ['day', 24 * 3600 * 1000],
      ['hour', 3600 * 1000],
      ['minute', 60 * 1000],
      ['second', 1000],
    ]
    for (const [unit, ms] of units) {
      if (abs >= ms || unit === 'second') {
        return rtf.format(Math.round(diff / ms), unit)
      }
    }
    return ''
  }

  function dateTime(value?: string | null): string {
    if (!value) return '—'
    return new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value))
  }

  function shortDate(value?: string | null): string {
    if (!value) return '—'
    return new Intl.DateTimeFormat(locale.value, { month: 'short', day: 'numeric' }).format(new Date(value))
  }

  function bytes(n?: number | null): string {
    if (n === null || n === undefined) return '—'
    if (n < 1024) return `${n} B`
    const units = ['KB', 'MB', 'GB', 'TB']
    let v = n / 1024
    let i = 0
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024
      i++
    }
    return `${v.toFixed(v >= 10 ? 0 : 1)} ${units[i]}`
  }

  function duration(seconds?: number | null): string {
    if (!seconds || seconds < 0) return '—'
    if (seconds < 60) return `${Math.round(seconds)}s`
    const m = Math.floor(seconds / 60)
    const s = Math.round(seconds % 60)
    return `${m}m ${s}s`
  }

  function statusLabel(status: string): string {
    return `status.${status}`
  }

  return { relativeTime, dateTime, shortDate, bytes, duration, statusLabel }
}
