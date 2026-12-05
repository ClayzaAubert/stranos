import type { Page, Release } from '~/types/api'

export function useReleases(projectID: MaybeRefOrGetter<string | null>) {
  const releases = ref<Release[]>([])
  const loading = ref(false)

  async function list(status = ''): Promise<Release[]> {
    const id = toValue(projectID)
    if (!id) return []
    loading.value = true
    try {
      const res = await useApi()<Page<Release>>(`/api/v1/projects/${id}/releases`, {
        query: { limit: 100, status },
      })
      releases.value = res.data
      return res.data
    } finally {
      loading.value = false
    }
  }

  async function get(rid: string): Promise<Release> {
    return await useApi()<Release>(`/api/v1/releases/${rid}`)
  }

  return { releases, loading, list, get }
}
