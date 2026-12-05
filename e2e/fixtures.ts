import type { Page, Route } from '@playwright/test'

export const projectId = '01JABCDEFGHJKMNPQRSTVWXYZ0'
export const releaseId = '01JABCDEFGHJKMNPQRSTVWXY01'
export const olderReleaseId = '01JABCDEFGHJKMNPQRSTVWXY02'

const createdAt = '2026-12-04T10:00:00Z'

export const user = {
  id: '01JABCDEFGHJKMNPQRSTVWXYU0',
  login: 'octocat',
  name: 'The Octocat',
  avatar_url: null,
  role: 'admin',
  csrf_token: 'e2e-csrf',
}

export const info = {
  version: '0.1.0',
  dashboard_domain: 'dash.example.com',
  apps_domain: 'apps.example.com',
  github_app_slug: 'stranos-app',
  limits: { max_projects: 10, max_artifact_mb: 200 },
  frameworks: ['nextjs', 'nuxt', 'static', 'go'],
}

export const project = {
  id: projectId,
  name: 'blog',
  slug: 'blog',
  url: 'https://blog.apps.example.com',
  repo: { id: 123456789, full_name: 'octocat/blog', private: false },
  framework: 'nextjs',
  runtime_kind: 'node',
  production_branch: 'main',
  auto_promote: true,
  status: 'active',
  build_config: {
    node_version: '22',
    package_manager: 'npm',
    install_command: 'npm ci',
    build_command: 'npm run build',
    output_dir: '.next/standalone',
    root_directory: '',
    memory_mb: 512,
    cpu_percent: 100,
  },
  active_release: { id: releaseId, number: 8, commit_sha: 'a1b2c3d', commit_message: 'fix: cache', activated_at: createdAt },
  latest_release: { id: releaseId, number: 8, status: 'ready' },
  created_at: createdAt,
  updated_at: createdAt,
}

export const release = {
  id: releaseId,
  project_id: projectId,
  number: 8,
  status: 'ready',
  is_live: true,
  is_staged: false,
  failure_stage: null,
  failure_reason: null,
  commit: { sha: 'a1b2c3d4e5f60718293a4b5c6d7e8f9012345678', message: 'fix: cache', author: 'octocat' },
  ref: 'refs/heads/main',
  run: { id: 987654321, attempt: 1, url: 'https://github.com/octocat/blog/actions/runs/987654321' },
  artifact: { size: 18_234_567, sha256: 'f'.repeat(64) },
  purged: false,
  created_at: createdAt,
  started_at: createdAt,
  finished_at: '2026-12-04T10:02:00Z',
  activated_at: '2026-12-04T10:02:05Z',
  durations: { build_s: 72, upload_s: 4, deploy_s: 3 },
}

export const olderRelease = {
  ...release,
  id: olderReleaseId,
  number: 7,
  is_live: false,
  is_staged: true,
  commit: { sha: 'b'.repeat(40), message: 'chore: deps', author: 'octocat' },
  activated_at: null,
}

export const events = [
  { id: 1, stage: 'queued', level: 'info', message: 'Build queued', created_at: createdAt },
  { id: 2, stage: 'building', level: 'info', message: 'Install dependencies', created_at: createdAt },
  { id: 3, stage: 'building', level: 'info', message: 'Build complete', created_at: createdAt },
  { id: 4, stage: 'uploading', level: 'info', message: 'Artifact uploaded', created_at: createdAt },
  { id: 5, stage: 'deploying', level: 'info', message: 'Release activated', created_at: createdAt },
]

export const envVars = [
  { key: 'DATABASE_URL', target: 'runtime', updated_at: createdAt, value_preview: 'mysql://••••' },
  { key: 'NEXT_PUBLIC_SITE', target: 'runtime', updated_at: createdAt, value_preview: 'https://••••' },
]

export const setupChecks = [
  { id: 'dns_dashboard', ok: true },
  { id: 'dns_apps_wildcard', ok: false, hint: 'Add a wildcard A record for apps.example.com' },
  { id: 'tls', ok: true },
  { id: 'github_app', ok: true },
  { id: 'db', ok: true },
  { id: 'agent', ok: true },
]

export const logs = Array.from({ length: 60 }, (_, i) => {
  const line = i === 5
    ? '\u001b[32m✓\u001b[0m compiled successfully'
    : i === 6
      ? '\u001b[33mwarn\u001b[0m cache miss'
      : `2026-12-04T10:00:${String(i % 60).padStart(2, '0')}Z step ${i}: building module ${i}`
  return line
}).join('\n')

export function json(route: Route, body: unknown, status = 200) {
  return route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
}

export async function mockApi(page: Page, opts: { authenticated?: boolean; emptyProjects?: boolean } = {}) {
  const authenticated = opts.authenticated !== false
  await page.route('**/api/v1/**', async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname
    const method = req.method()

    if (path === '/api/v1/me') {
      if (!authenticated) {
        return json(route, { error: { code: 'unauthorized', message: 'Sign in required', request_id: 'e2e' } }, 401)
      }
      return json(route, user)
    }
    if (!authenticated) {
      return json(route, { error: { code: 'unauthorized', message: 'Sign in required', request_id: 'e2e' } }, 401)
    }
    if (path === '/api/v1/system/info') return json(route, info)
    if (path === '/api/v1/system/setup-status') return json(route, { checks: setupChecks })
    if (path === '/api/v1/installations') {
      return json(route, {
        data: [{ id: '01JABCDEFGHJKMNPQRSTVWXYI0', account_login: 'octocat', account_type: 'User', repository_selection: 'all' }],
        install_url: 'https://github.com/apps/stranos-app/installations/new',
      })
    }
    if (path === '/api/v1/repos') {
      return json(route, {
        data: [{
          repo_id: 123456789,
          full_name: 'octocat/blog',
          private: false,
          default_branch: 'main',
          pushed_at: createdAt,
          owner_avatar_url: '',
          project_id: null,
        }],
        next_cursor: null,
      })
    }
    if (path === '/api/v1/projects' && method === 'GET') {
      return json(route, { data: opts.emptyProjects ? [] : [project], next_cursor: null })
    }
    if (path === `/api/v1/projects/${projectId}` && method === 'GET') return json(route, project)
    if (path === `/api/v1/projects/${projectId}/releases`) {
      return json(route, { data: [release, olderRelease], next_cursor: null })
    }
    if (path === `/api/v1/projects/${projectId}/env` && method === 'GET') return json(route, { data: envVars })
    if (path === `/api/v1/projects/${projectId}/env/reveal` && method === 'POST') {
      return json(route, { value: 'mysql://user:pass@db:3306/blog' })
    }
    if (path === `/api/v1/releases/${releaseId}`) return json(route, release)
    if (path === `/api/v1/releases/${releaseId}/events`) return json(route, { data: events })
    if (path === `/api/v1/releases/${releaseId}/logs`) {
      return route.fulfill({ status: 200, contentType: 'text/plain', body: url.searchParams.get('offset') === '0' ? logs : '' })
    }
    if (path === '/api/v1/projects/detect' && method === 'POST') {
      return json(route, {
        framework: 'nextjs',
        runtime_kind: 'node',
        confidence: 'high',
        suggested: {
          name: 'blog',
          slug: 'blog',
          node_version: '22',
          package_manager: 'npm',
          install_command: 'npm ci',
          build_command: 'npm run build',
          output_dir: '.next/standalone',
        },
        warnings: [],
      })
    }
    if (path === '/api/v1/slugs/check') return json(route, { slug: url.searchParams.get('slug') || 'blog', available: true, reason: '' })
    if (method === 'POST' || method === 'PUT' || method === 'PATCH' || method === 'DELETE') {
      return json(route, { ok: true })
    }
    return json(route, {})
  })

  // Replace EventSource so the suite never depends on a live stream.
  await page.addInitScript(() => {
    class FakeEventSource {
      url: string
      onopen: ((event: Event) => void) | null = null
      onerror: ((event: Event) => void) | null = null
      readyState = 0
      withCredentials = false
      constructor(url: string | URL) {
        this.url = String(url)
        this.readyState = 1
        const self = this
        setTimeout(() => {
          self.readyState = 1
          self.onopen?.(new Event('open'))
        }, 0)
      }
      addEventListener() {}
      removeEventListener() {}
      close() { this.readyState = 2 }
      dispatchEvent() { return true }
    }
    // @ts-expect-error test shim
    window.EventSource = FakeEventSource
  })
}
