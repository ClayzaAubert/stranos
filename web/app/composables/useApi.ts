import type { ApiErrorBody } from '~/types/api'

export class ApiError extends Error {
  code: string
  status: number
  details?: Record<string, unknown>
  requestId?: string

  constructor(status: number, code: string, message: string, details?: Record<string, unknown>, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.details = details
    this.requestId = requestId
  }
}

function toApiError(err: unknown): ApiError {
  const e = err as { status?: number; statusCode?: number; data?: ApiErrorBody; _data?: ApiErrorBody; message?: string }
  const status = e?.status ?? e?.statusCode ?? 0
  const body = (e?.data ?? e?._data)?.error
  if (body) {
    return new ApiError(status, body.code, body.message, body.details, body.request_id)
  }
  return new ApiError(status, 'internal', e?.message || 'Request failed')
}

export function useApi() {
  const csrf = useState<string>('csrf', () => '')
  return $fetch.create({
    baseURL: '/',
    credentials: 'same-origin',
    headers: { Accept: 'application/json' },
    onRequest({ options }) {
      const method = (options.method ?? 'GET').toUpperCase()
      if (method !== 'GET' && method !== 'HEAD' && csrf.value) {
        const headers = new Headers(options.headers)
        headers.set('X-CSRF-Token', csrf.value)
        options.headers = headers
      }
    },
    onResponseError({ response }) {
      const err = toApiError({ status: response.status, _data: response._data as ApiErrorBody })
      if (err.status === 401) {
        const route = useRoute()
        if (route.path !== '/login') {
          navigateTo(`/login?next=${encodeURIComponent(route.fullPath)}`)
        }
      }
      throw err
    },
  })
}
