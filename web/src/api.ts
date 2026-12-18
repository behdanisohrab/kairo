const API_BASE = '/api'

export interface UserData {
  id: number
  username: string
  api_key: string
  role: string
  rate_limit: number
  ip_limit: number
  data_limit?: number
  bytes_used?: number
  created_at: string
  last_login?: string | null
}
export interface UserIP {
  id: number
  user_id: number
  username?: string
  ip: string
  is_cidr?: boolean
  created_at: string
}

export interface ConnectionLogData {
  id: number
  ip: string
  user_id?: number | null
  username?: string
  domain: string
  bytes_sent?: number
  bytes_received?: number
  total_bytes?: number
  created_at: string
}

export interface TrafficBucket {
  bucket: string
  count: number
  bytes_sent?: number
  bytes_received?: number
  total_bytes?: number
}

export interface NameCount {
  name: string
  count: number
  total_bytes?: number
}

export interface UserTrafficStats {
  user_id?: number | null
  username: string
  connections: number
  bytes_sent: number
  bytes_received: number
  total_bytes: number
}

export interface IPTrafficStats {
  ip: string
  user_id?: number | null
  username?: string
  connections: number
  bytes_sent: number
  bytes_received: number
  total_bytes: number
}

export interface AdminTrafficResponse extends APIResponse {
  range_hours?: number
  total_users?: number
  connections?: number
  unique_ips?: number
  bytes_sent?: number
  bytes_received?: number
  total_bytes?: number
  allowlisted?: number
  restricted?: number
  direct?: number
  uptime_seconds?: number
  version?: string
  buckets?: TrafficBucket[]
  top_domains?: NameCount[]
  top_users?: UserTrafficStats[]
  top_ips?: IPTrafficStats[]
  recent?: ConnectionLogData[]
}

export interface UserTrafficResponse extends APIResponse {
  user_id?: number
  range_hours?: number
  total_requests?: number
  unique_domains?: number
  bytes_sent?: number
  bytes_received?: number
  total_bytes?: number
  top_ips?: IPTrafficStats[]
  buckets?: TrafficBucket[]
  recent?: ConnectionLogData[]
  rate_limit?: number
  unlimited?: boolean
}

export interface UsageResponse extends APIResponse {
  user_id?: number
  username?: string
  data?: { used: number; limit: number; remaining: number; unlimited: boolean }
  requests?: { rate_limit: number; unlimited: boolean }
  ips?: { used: number; limit: number; remaining: number; unlimited: boolean }
}

export interface APIResponse {
  ok: boolean
  error?: string
  message?: string
}
export interface LoginResponse extends APIResponse {
  user?: { id: number; username: string; role: string }
}
export interface MeResponse extends APIResponse {
  user?: UserData
  client_ip?: string
}
export interface UsersResponse extends APIResponse {
  users?: UserData[]
}
export interface CreateUserResponse extends APIResponse {
  user?: UserData
}
export interface RegenerateKeyResponse extends APIResponse {
  api_key?: string
}

// ── Request core ─────────────────────────────────────────────────────
class ApiError extends Error {
  status: number
  payload: unknown
  constructor(message: string, status: number, payload: unknown) {
    super(message)
    this.status = status
    this.payload = payload
  }
}

type RequestOpts = RequestInit & { timeoutMs?: number }

async function request<T>(path: string, options: RequestOpts = {}): Promise<T> {
  const { timeoutMs = 15000, ...fetchOpts } = options
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)

  let res: Response
  try {
    res = await fetch(`${API_BASE}${path}`, {
      ...fetchOpts,
      credentials: 'include',
      signal: controller.signal,
      headers: {
        'Content-Type': 'application/json',
        ...(fetchOpts.headers as Record<string, string> | undefined),
      },
    })
  } catch (err: unknown) {
    clearTimeout(timer)
    if (err instanceof DOMException && err.name === 'AbortError') {
      throw new ApiError('Request timed out please try again', 408, null)
    }
    throw new ApiError(
      err instanceof Error ? err.message : 'Network error check your connection',
      0,
      null,
    )
  }
  clearTimeout(timer)

  // 401 is handled by the caller via global handler; still parse JSON
  let data: unknown
  const text = await res.text()
  try {
    data = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON (e.g. HTML error) surface as error
    throw new ApiError(`Server error (${res.status})`, res.status, text)
  }

  if (!res.ok) {
    const msg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as Record<string, unknown>).error)
        : `Request failed (${res.status})`
    throw new ApiError(msg, res.status, data)
  }

  return data as T
}

// Safe wrapper that never throws returns {ok:false} instead, for UI convenience
async function safeRequest<T extends APIResponse>(
  path: string,
  opts?: RequestOpts,
): Promise<T> {
  try {
    return await request<T>(path, opts)
  } catch (e) {
    const err = e as ApiError
    return { ok: false, error: err.message } as T
  }
}

// Helpers for the raw-fetch backup endpoints (binary download / multipart upload)
async function parseJSON(res: Response): Promise<any> {
  try {
    const text = await res.text()
    return text ? JSON.parse(text) : {}
  } catch {
    return null
  }
}

async function errorMessage(res: Response): Promise<string> {
  const data = await parseJSON(res)
  return data?.error ? String(data.error) : `Request failed (${res.status})`
}

function errorMessageSync(res: Response, data: any): string {
  return data?.error ? String(data.error) : `Request failed (${res.status})`
}

// ── Public API ───────────────────────────────────────────────────────
export const api = {
  // Auth
  login: (username: string, password: string) =>
    safeRequest<LoginResponse>('/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username: username.trim(), password }),
    }),

  logout: () => safeRequest<APIResponse>('/auth/logout', { method: 'POST' }),

  me: () => safeRequest<MeResponse>('/auth/me'),

  // Users (admin)
  listUsers: (params?: { from?: string; to?: string }) => {
    const q = new URLSearchParams()
    if (params?.from) q.set('from', params.from)
    if (params?.to) q.set('to', params.to)
    const qs = q.toString()
    return safeRequest<UsersResponse>(`/users${qs ? '?' + qs : ''}`)
  },

  createUser: (username: string, password: string, rate_limit?: number, ip_limit?: number, data_limit?: number) =>
    safeRequest<CreateUserResponse>('/users', {
      method: 'POST',
      body: JSON.stringify({ username: username.trim(), password, rate_limit, ip_limit, data_limit }),
    }),

  deleteUser: (id: number) =>
    safeRequest<APIResponse>(`/users/${id}`, { method: 'DELETE' }),

  regenerateAPIKey: (id: number) =>
    safeRequest<RegenerateKeyResponse>(`/users/${id}/api-key/regenerate`, {
      method: 'POST',
    }),

  regenerateMyAPIKey: () =>
    safeRequest<RegenerateKeyResponse>('/me/api-key/regenerate', {
      method: 'POST',
    }),

  // Legacy / status (admin)
  allowList: () => safeRequest<{ ok: boolean; data?: string[]; error?: string }>('/allow'),
  addAllow: (ip: string) => safeRequest<APIResponse>(`/allow?ip=${encodeURIComponent(ip)}`, { method: 'POST' }),
  removeAllow: (ip: string) => safeRequest<APIResponse>(`/allow?ip=${encodeURIComponent(ip)}`, { method: 'DELETE' }),
  restrictedList: () =>
    safeRequest<{ ok: boolean; data?: string[]; error?: string }>('/restricted'),
  addRestricted: (domain: string) => safeRequest<APIResponse>(`/restricted?domain=${encodeURIComponent(domain)}`, { method: 'POST' }),
  removeRestricted: (domain: string) => safeRequest<APIResponse>(`/restricted?domain=${encodeURIComponent(domain)}`, { method: 'DELETE' }),
  addRestrictedBatch: (domains: string[]) =>
    safeRequest<{ ok: boolean; added?: number; message?: string; error?: string }>('/restricted/batch', {
      method: 'POST',
      body: JSON.stringify({ domains }),
    }),
  removeRestrictedBatch: (domains: string[]) =>
    safeRequest<{ ok: boolean; removed?: number; message?: string; error?: string }>('/restricted/batch', {
      method: 'DELETE',
      body: JSON.stringify({ domains }),
    }),

  directList: () =>
    safeRequest<{ ok: boolean; data?: string[]; error?: string }>('/direct'),
  addDirect: (domain: string) => safeRequest<APIResponse>(`/direct?domain=${encodeURIComponent(domain)}`, { method: 'POST' }),
  removeDirect: (domain: string) => safeRequest<APIResponse>(`/direct?domain=${encodeURIComponent(domain)}`, { method: 'DELETE' }),
  addDirectBatch: (domains: string[]) =>
    safeRequest<{ ok: boolean; added?: number; message?: string; error?: string }>('/direct/batch', {
      method: 'POST',
      body: JSON.stringify({ domains }),
    }),
  removeDirectBatch: (domains: string[]) =>
    safeRequest<{ ok: boolean; removed?: number; message?: string; error?: string }>('/direct/batch', {
      method: 'DELETE',
      body: JSON.stringify({ domains }),
    }),
  // Domain check / request (new)
  checkDomain: (domain: string) => safeRequest<{ ok: boolean; restricted?: boolean; error?: string }>(`/domain/check?domain=${encodeURIComponent(domain)}`),
  requestDomain: (domain: string) => safeRequest<APIResponse>('/domain/request', { method: 'POST', body: JSON.stringify({ domain }) }),
  listDomainRequests: () => safeRequest<{ ok: boolean; requests?: DomainRequest[]; error?: string }>('/domain/requests'),
  approveDomainRequest: (id: number) => safeRequest<APIResponse>(`/domain/requests/${id}/approve`, { method: 'POST' }),
  rejectDomainRequest: (id: number) => safeRequest<APIResponse>(`/domain/requests/${id}/reject`, { method: 'POST' }),
  publicConfig: () => safeRequest<{ ok: boolean; admin_url?: string; doh_url?: string; host?: string; vps_ip?: string; vps_ipv6?: string; error?: string }>('/public-config'),
  traffic: (range: string = '24h') =>
    safeRequest<AdminTrafficResponse>(`/traffic?range=${encodeURIComponent(range)}`),
  myTraffic: (range: string = '24h') =>
    safeRequest<UserTrafficResponse>(`/me/traffic?range=${encodeURIComponent(range)}`),
  // Quota usage (data / requests / IPs) with remaining — for client panels
  myUsage: () => safeRequest<UsageResponse>('/me/usage'),
  userUsage: (id: number) => safeRequest<UsageResponse>(`/users/${id}/usage`),
  updateUser: (id: number, username: string, password?: string) =>
    safeRequest<CreateUserResponse>(`/users/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ username: username.trim(), ...(password ? { password } : {}) }),
    }),
  updateUserRateLimit: (id: number, rate_limit: number) => safeRequest<APIResponse>(`/users/${id}/rate-limit`, { method: 'POST', body: JSON.stringify({ rate_limit }) }),
  updateUserIpLimit: (id: number, ip_limit: number) => safeRequest<APIResponse>(`/users/${id}/ip-limit`, { method: 'POST', body: JSON.stringify({ ip_limit }) }),
  updateUserDataLimit: (id: number, data_limit: number) => safeRequest<APIResponse>(`/users/${id}/data-limit`, { method: 'POST', body: JSON.stringify({ data_limit }) }),
  myIPs: () =>
    safeRequest<{
      ok: boolean
      ips?: UserIP[]
      limit?: number
      count?: number
      at_limit?: boolean
      client_ip?: string
      client_ip_covered?: boolean
      client_ip_covered_by?: string
      error?: string
    }>('/me/ips'),
  addMyIP: (ip: string) => safeRequest<APIResponse>(`/me/ips?ip=${encodeURIComponent(ip)}`, { method: 'POST' }),
  removeMyIP: (ip: string) => safeRequest<APIResponse>(`/me/ips?ip=${encodeURIComponent(ip)}`, { method: 'DELETE' }),
  userIPs: (id: number) => safeRequest<{ ok: boolean; ips?: UserIP[]; limit?: number; count?: number; client_ip?: string; error?: string }>(`/users/${id}/ips`),
  addUserIP: (id: number, ip: string) => safeRequest<APIResponse>(`/users/${id}/ips?ip=${encodeURIComponent(ip)}`, { method: 'POST' }),
  removeUserIP: (id: number, ip: string) => safeRequest<APIResponse>(`/users/${id}/ips?ip=${encodeURIComponent(ip)}`, { method: 'DELETE' }),
  listAdminIPs: (params?: { user_id?: number; search?: string }) => {
    const q = new URLSearchParams()
    if (params?.user_id) q.set('user_id', String(params.user_id))
    if (params?.search) q.set('search', params.search)
    const qs = q.toString()
    return safeRequest<{ ok: boolean; ips?: UserIP[]; error?: string }>(`/admin/ips${qs ? '?' + qs : ''}`)
  },
  addAdminIP: (data: { user_id: number; ip: string }) =>
    safeRequest<APIResponse>('/admin/ips', {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  deleteAdminIP: (id: number) =>
    safeRequest<APIResponse>(`/admin/ips/${id}`, {
      method: 'DELETE',
    }),
  listDNSForwards: () =>
    safeRequest<{ ok: boolean; rules?: DNSForwardRule[]; error?: string }>('/dns-forwards'),
  addDNSForward: (data: { pattern: string; nameservers: string[]; description?: string }) =>
    safeRequest<{ ok: boolean; rule?: DNSForwardRule; error?: string }>('/dns-forwards', {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  deleteDNSForward: (id: number) =>
    safeRequest<APIResponse>(`/dns-forwards/${id}`, {
      method: 'DELETE',
    }),
  myIP: async (): Promise<{ ip: string | null }> => {
    const r = await safeRequest<{ ok: boolean; ip?: string }>('/me/ip')
    if (r.ok && r.ip) return { ip: r.ip }
    return { ip: null }
  },
  health: async (): Promise<{ ok: boolean; host?: string; vps_ip?: string; vps_ipv6?: string; version?: string; uptime?: string; uptime_seconds?: number; checks?: any; error?: string }> => {
    try {
      const res = await fetch('/healthz?detailed=1', { credentials: 'include', headers: { Accept: 'application/json' } })
      return await res.json()
    } catch (e) {
      return { ok: false, error: e instanceof Error ? e.message : 'failed' }
    }
  },
  status: () =>
    safeRequest<
      APIResponse & {
        version?: string
        host?: string
        vps_ip?: string
        vps_ipv6?: string
        uptime_seconds?: number
        allowlisted?: string[]
        restricted?: string[]
      }
    >('/status'),
  getSettings: () => safeRequest<SettingsResponse>('/settings'),
  updateSettings: (data: SettingsData) =>
    safeRequest<SettingsResponse>('/settings', {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  flushDNSCache: () =>
    safeRequest<APIResponse>('/settings/flush-cache', {
      method: 'POST',
    }),

  // ── Backup / Restore ────────────────────────────────────────────────
  // These three bypass the JSON request() wrapper: create streams a binary
  // download, preview/restore upload multipart FormData (uploads may be
  // large, so no AbortController timeout is applied).

  backupCreate: async (
    password: string,
  ): Promise<{ ok: boolean; error?: string; blob?: Blob; filename?: string }> => {
    let res: Response
    try {
      res = await fetch(`${API_BASE}/backup/create`, {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ password, password_confirm: password }),
      })
    } catch {
      return { ok: false, error: 'Network error check your connection' }
    }
    if (!res.ok) {
      const msg = await errorMessage(res)
      return { ok: false, error: msg }
    }
    const blob = await res.blob()
    const match = (res.headers.get('Content-Disposition') || '').match(/filename="?([^";]+)"?/)
    return { ok: true, blob, filename: match?.[1] || 'kairo-backup.kbk' }
  },

  backupPreview: async (
    file: File,
    password: string,
  ): Promise<{ ok: boolean; error?: string; summary?: BackupSummary }> => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('password', password)
    let res: Response
    try {
      res = await fetch(`${API_BASE}/backup/preview`, { method: 'POST', credentials: 'include', body: fd })
    } catch {
      return { ok: false, error: 'Network error check your connection' }
    }
    const data = await parseJSON(res)
    if (!res.ok) return { ok: false, error: errorMessageSync(res, data) }
    return { ok: true, summary: data?.summary }
  },

  backupRestore: async (
    file: File,
    password: string,
    restoreConfig: boolean,
  ): Promise<{
    ok: boolean
    error?: string
    message?: string
    result?: BackupRestoreResult
    warnings?: string[]
  }> => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('password', password)
    fd.append('restore_config', restoreConfig ? '1' : '0')
    let res: Response
    try {
      res = await fetch(`${API_BASE}/backup/restore`, { method: 'POST', credentials: 'include', body: fd })
    } catch {
      return { ok: false, error: 'Network error check your connection' }
    }
    const data = await parseJSON(res)
    if (!res.ok) return { ok: false, error: errorMessageSync(res, data) }
    return { ok: true, message: data?.message, result: data?.result, warnings: data?.warnings }
  },
}

export interface SettingsData {
  sni: {
    enable_fragmentation: boolean
    fragment_size: number
    fragment_delay_ms: number
  }
  dns: {
    fastest_racing: boolean
    serve_stale: boolean
  }
}

export interface SettingsResponse extends APIResponse {
  sni?: SettingsData['sni']
  dns?: SettingsData['dns']
}

export interface DomainRequest {
  id: number
  user_id: number
  username: string
  domain: string
  status: string
  created_at: string
}

export interface DNSForwardRule {
  id: number
  pattern: string
  nameservers: string[]
  description?: string
  created_at: string
}

export interface BackupSummary {
  format_version: number
  kairo_version: string
  schema_version: number
  created_at: string
  users: number
  ips: number
  domains: number
  direct: number
  dns_rules: number
  domain_requests: number
  connection_logs: number
  has_config: boolean
  warnings?: string[]
}

export interface BackupRestoreResult {
  tables: Record<string, number>
  users: number
  ips: number
  domains: number
  direct: number
}

export const isAdminRole = (role?: string | null): boolean => role === 'admin'

export const isAnyAdminUser = (user?: UserData | null): boolean =>
  user?.role === 'admin' || user?.id === 0

export { ApiError }
export type { RequestOpts }

