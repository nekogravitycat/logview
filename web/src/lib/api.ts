import type { ApiError, AppConfig, ClockOffset, Container, Host, ParseOverride, Pushdown, QueryResponse } from './types'

export class RequestError extends Error {
  readonly error: ApiError
  readonly status: number
  constructor(status: number, error: ApiError) {
    super(error.message)
    this.status = status
    this.error = error
  }
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  let res: Response
  try {
    res = await fetch(`/api${path}`, {
      method,
      signal,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  }
  catch (e) {
    if ((e as Error).name === 'AbortError')
      throw e
    throw new RequestError(0, { code: 'network', message: 'Cannot reach the logview backend. Is it still running?' })
  }
  const text = await res.text()
  let data: any
  try {
    data = text ? JSON.parse(text) : {}
  }
  catch {
    throw new RequestError(res.status, { code: 'bad_response', message: `Unexpected response (${res.status}).` })
  }
  if (!res.ok)
    throw new RequestError(res.status, data.error ?? { code: 'http_' + res.status, message: res.statusText })
  return data as T
}

export const api = {
  config: () => request<AppConfig>('GET', '/config'),
  hosts: () => request<{ hosts: Host[] }>('GET', '/hosts').then(r => r.hosts),
  containers: (host: string, refresh = false, signal?: AbortSignal) =>
    request<{ containers: Container[], fetchedAt: string, cached: boolean }>(
      'GET', `/hosts/${encodeURIComponent(host)}/containers${refresh ? '?refresh=1' : ''}`, undefined, signal),
  clock: (host: string, remeasure = false) =>
    request<ClockOffset>('GET', `/hosts/${encodeURIComponent(host)}/clock${remeasure ? '?remeasure=1' : ''}`),
  setClock: (host: string, offsetUs: number) =>
    request<ClockOffset>('PUT', `/hosts/${encodeURIComponent(host)}/clock`, { offsetUs }),
  clearClock: (host: string) =>
    request<ClockOffset>('DELETE', `/hosts/${encodeURIComponent(host)}/clock`),
  query: (q: { host: string, container: string, since: string, until: string, limit?: number, pushdown: Pushdown, parse?: ParseOverride, multiline?: boolean }, signal?: AbortSignal) =>
    request<QueryResponse>('POST', '/query', q, signal),
  workspaces: () => request<{ workspaces: { name: string, updated: string }[] }>('GET', '/workspaces').then(r => r.workspaces),
  workspace: (name: string) => request<unknown>('GET', `/workspaces/${encodeURIComponent(name)}`),
  saveWorkspace: (name: string, doc: unknown) => request<{ name: string }>('PUT', `/workspaces/${encodeURIComponent(name)}`, doc),
  importWorkspace: async (name: string, toml: string) => {
    const res = await fetch(`/api/workspaces/${encodeURIComponent(name)}`, { method: 'PUT', headers: { 'Content-Type': 'application/toml' }, body: toml })
    if (!res.ok)
      throw new RequestError(res.status, (await res.json().catch(() => ({}))).error ?? { code: 'http_' + res.status, message: res.statusText })
  },
  deleteWorkspace: (name: string) => request<unknown>('DELETE', `/workspaces/${encodeURIComponent(name)}`),
  renameWorkspace: (name: string, to: string) => request<{ name: string }>('POST', `/workspaces/${encodeURIComponent(name)}/rename`, { to }),
  workspaceFileUrl: (name: string) => `/api/workspaces/${encodeURIComponent(name)}?format=toml`,
}

export function errorOf(e: unknown): ApiError {
  if (e instanceof RequestError)
    return e.error
  return { code: 'client', message: (e as Error)?.message ?? String(e) }
}

/** base64url without padding, UTF-8 safe. */
export function b64url(s: string): string {
  const bytes = new TextEncoder().encode(s)
  let bin = ''
  for (const b of bytes) bin += String.fromCharCode(b)
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function unb64url(s: string): string {
  const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/'))
  const bytes = Uint8Array.from(bin, c => c.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}
