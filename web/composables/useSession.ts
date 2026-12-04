import type { SystemInfo, User } from '~/types/api'

export function useSession() {
  const user = useState<User | null>('user', () => null)
  const csrf = useState<string>('csrf', () => '')
  const info = useState<SystemInfo | null>('system-info', () => null)
  const loaded = useState<boolean>('session-loaded', () => false)

  async function loadMe(force = false): Promise<User | null> {
    if (loaded.value && !force) return user.value
    try {
      const me = await $fetch<User>('/api/v1/me', { credentials: 'same-origin' })
      user.value = me
      csrf.value = me.csrf_token
    } catch {
      user.value = null
      csrf.value = ''
    } finally {
      loaded.value = true
    }
    return user.value
  }

  async function loadInfo(): Promise<SystemInfo | null> {
    if (info.value) return info.value
    try {
      info.value = await $fetch<SystemInfo>('/api/v1/system/info', { credentials: 'same-origin' })
    } catch {
      info.value = null
    }
    return info.value
  }

  function loginURL(next?: string): string {
    const n = next || (useRoute().fullPath !== '/login' ? useRoute().fullPath : '/')
    return `/auth/github/login?next=${encodeURIComponent(n)}`
  }

  async function logout(): Promise<void> {
    try {
      await useApi()('/auth/logout', { method: 'POST' })
    } catch {
      // Cookie is cleared client-side by navigation anyway.
    }
    user.value = null
    csrf.value = ''
    await navigateTo('/login')
  }

  return { user, csrf, info, loaded, loadMe, loadInfo, loginURL, logout }
}
