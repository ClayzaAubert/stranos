import type { Installation, Page, Repo } from '~/types/api'

export function useRepos() {
  const installations = ref<Installation[]>([])
  const repos = ref<Repo[]>([])
  const installURL = ref('')
  const loading = ref(false)
  const error = ref<string | null>(null)

  async function loadInstallations() {
    const res = await useApi()<{ data: Installation[]; install_url: string }>('/api/v1/installations')
    installations.value = res.data
    installURL.value = res.install_url
    return res.data
  }

  async function loadRepos(installationID: string, q = '') {
    loading.value = true
    error.value = null
    try {
      const res = await useApi()<Page<Repo>>('/api/v1/repos', {
        query: { installation_id: installationID, q, limit: 100 },
      })
      repos.value = res.data
      return res.data
    } catch (e) {
      error.value = (e as Error).message
      throw e
    } finally {
      loading.value = false
    }
  }

  return { installations, repos, installURL, loading, error, loadInstallations, loadRepos }
}
