import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useFormat } from './useFormat'

vi.stubGlobal('useI18n', () => ({ locale: { value: 'en' } }))

describe('useFormat', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-05T12:00:00Z'))
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  const { bytes, duration, relativeTime, dateTime, shortDate, statusLabel } = useFormat()

  it('formats bytes with binary units', () => {
    expect(bytes(null)).toBe('—')
    expect(bytes(0)).toBe('0 B')
    expect(bytes(1023)).toBe('1023 B')
    expect(bytes(1024)).toBe('1.0 KB')
    expect(bytes(10 * 1024)).toBe('10 KB')
    expect(bytes(1024 * 1024 * 1.5)).toBe('1.5 MB')
    expect(bytes(1024 ** 4)).toBe('1.0 TB')
  })

  it('formats durations', () => {
    expect(duration(null)).toBe('—')
    expect(duration(0)).toBe('—')
    expect(duration(-3)).toBe('—')
    expect(duration(42)).toBe('42s')
    expect(duration(72)).toBe('1m 12s')
    expect(duration(3600)).toBe('60m 0s')
  })

  it('formats relative times', () => {
    expect(relativeTime(null)).toBe('—')
    expect(relativeTime('2026-12-05T11:59:30Z')).toBe('30 seconds ago')
    expect(relativeTime('2026-12-05T11:00:00Z')).toBe('1 hour ago')
    expect(relativeTime('2026-12-03T12:00:00Z')).toBe('2 days ago')
    expect(relativeTime('2026-12-06T12:00:00Z')).toBe('tomorrow')
  })

  it('formats absolute dates', () => {
    expect(dateTime(null)).toBe('—')
    expect(dateTime('2026-12-05T12:34:00Z')).toContain('2026')
    expect(shortDate(null)).toBe('—')
    expect(shortDate('2026-12-05T12:34:00Z')).toBe('Dec 5')
  })

  it('maps status to translation keys', () => {
    expect(statusLabel('ready')).toBe('status.ready')
    expect(statusLabel('building')).toBe('status.building')
  })
})
