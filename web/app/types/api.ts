export interface User {
  id: string
  login: string
  name: string | null
  avatar_url: string | null
  role: 'admin' | 'member'
  csrf_token: string
}

export interface Installation {
  id: string
  account_login: string
  account_type: string
  repository_selection: string
}

export interface Repo {
  repo_id: number
  full_name: string
  private: boolean
  default_branch: string
  pushed_at: string
  owner_avatar_url: string
  project_id: string | null
}

export interface SystemInfo {
  version: string
  dashboard_domain: string
  apps_domain: string
  github_app_slug: string
  github_configured: boolean
  limits: { max_projects: number; max_artifact_mb: number }
  frameworks: string[]
}

export interface BuildConfig {
  node_version?: string
  package_manager?: string
  install_command?: string
  build_command?: string
  output_dir?: string
  root_directory?: string
  memory_mb?: number
  cpu_percent?: number
}

export interface ReleaseSummary {
  id: string
  number: number
  status: ReleaseStatus
  commit_sha?: string
  commit_message?: string | null
  activated_at?: string | null
  created_at?: string
}

export interface Project {
  id: string
  name: string
  slug: string
  url: string
  repo: { id: number; full_name: string; private: boolean }
  framework: string
  runtime_kind: string
  production_branch: string
  auto_promote: boolean
  status: string
  build_config: BuildConfig
  active_release: ReleaseSummary | null
  latest_release: ReleaseSummary | null
  created_at: string
  updated_at: string
}

export type ReleaseStatus = 'queued' | 'building' | 'uploading' | 'deploying' | 'ready' | 'failed' | 'canceled'

export interface Release {
  id: string
  project_id: string
  number: number
  status: ReleaseStatus
  is_live: boolean
  is_staged: boolean
  failure_stage: string | null
  failure_reason: string | null
  commit: { sha: string; message: string | null; author: string | null }
  ref: string
  run: { id: number; attempt: number; url: string | null }
  artifact: { size: number | null; sha256: string | null }
  purged: boolean
  created_at: string
  started_at: string | null
  finished_at: string | null
  activated_at: string | null
  durations: { build_s: number | null; upload_s: number | null; deploy_s: number | null }
}

export interface DeployEvent {
  id: number
  stage: string
  level: 'info' | 'warn' | 'error' | string
  message: string
  created_at: string
}

export interface EnvVar {
  key: string
  target: 'runtime' | 'build'
  updated_at: string
  value_preview: string
}

export interface Detection {
  framework: string
  runtime_kind: string
  confidence: string
  suggested: {
    name: string
    slug: string
    node_version: string
    package_manager: string
    install_command: string
    build_command: string
    output_dir: string
  }
  warnings: string[]
}

export interface SetupCheck {
  id: string
  ok: boolean
  hint?: string
}

export interface Page<T> {
  data: T[]
  next_cursor: string | number | null
}

export interface ApiErrorBody {
  error: {
    code: string
    message: string
    details?: Record<string, unknown>
    request_id: string
  }
}

export interface SlugCheck {
  slug: string
  available: boolean
  reason: 'taken' | 'reserved' | 'invalid' | ''
  suggestion?: string
}
