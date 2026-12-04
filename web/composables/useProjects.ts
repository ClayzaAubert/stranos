import type { Page, Project } from '~/types/api'

export function useProjects() {
  const projects = useState<Project[]>('projects', () => [])
  const loading = ref(false)
  const error = ref<string | null>(null)

  async function list(q = ''): Promise<Project[]> {
    loading.value = true
    error.value = null
    try {
      const res = await useApi()<Page<Project>>('/api/v1/projects', { query: { q, limit: 100 } })
      projects.value = res.data
      return res.data
    } catch (e) {
      error.value = (e as Error).message
      throw e
    } finally {
      loading.value = false
    }
  }

  async function get(id: string): Promise<Project> {
    const project = await useApi()<Project>(`/api/v1/projects/${id}`)
    const idx = projects.value.findIndex(p => p.id === id)
    if (idx >= 0) projects.value[idx] = project
    else projects.value.push(project)
    return project
  }

  return { projects, loading, error, list, get }
}
