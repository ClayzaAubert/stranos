export default defineNuxtRouteMiddleware(async (to) => {
  if (to.path === '/login') return
  // /setup handles its own bootstrap state: a one-time token is required
  // before the GitHub App exists, so it must be reachable without a session.
  if (to.path === '/setup' || to.path.startsWith('/setup/')) return
  const { user, loadMe } = useSession()
  if (!user.value) {
    await loadMe()
  }
  if (!user.value) {
    return navigateTo(`/login?next=${encodeURIComponent(to.fullPath)}`)
  }
})
