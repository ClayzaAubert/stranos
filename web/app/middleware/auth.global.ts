export default defineNuxtRouteMiddleware(async (to) => {
  if (to.path === '/login') return
  const { user, loadMe } = useSession()
  if (!user.value) {
    await loadMe()
  }
  if (!user.value) {
    return navigateTo(`/login?next=${encodeURIComponent(to.fullPath)}`)
  }
})
