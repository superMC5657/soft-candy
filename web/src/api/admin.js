// 管理后台 API 封装：localStorage 存 JWT，401 自动踢回登录页
const TOKEN_KEY = 'softcandy_admin_token'

export function getToken() {
  return localStorage.getItem(TOKEN_KEY)
}

export function setToken(token) {
  localStorage.setItem(TOKEN_KEY, token)
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY)
}

// 统一响应处理：401 踢回登录（可选）、错误整形；request 与 uploadImage 共用
async function handleResponse(res, fallbackMsg, redirectOn401 = true) {
  const data = await res.json().catch(() => null)
  if (res.status === 401 && redirectOn401) {
    clearToken()
    window.location.href = '/admin/login'
    throw new Error('会话已过期，请重新登录')
  }
  if (!res.ok) {
    throw { status: res.status, error: data?.error ?? 'UNKNOWN', message: data?.message ?? `${fallbackMsg}（${res.status}）` }
  }
  return data
}

async function request(method, url, body, withAuth = true) {
  const headers = {}
  if (body) headers['Content-Type'] = 'application/json'
  if (withAuth) headers.Authorization = `Bearer ${getToken() ?? ''}`

  const res = await fetch(url, {
    method,
    headers,
    body: body ? JSON.stringify(body) : undefined
  })
  return handleResponse(res, '请求失败', withAuth)
}

export function login({ password, code }) {
  return request('POST', '/api/v1/admin/login', { password, code }, false)
}

export function getAuthConfig() {
  return request('GET', '/api/v1/admin/auth-config', undefined, false)
}

// 产品
export const listApps = () => request('GET', '/api/v1/admin/apps')
export const createApp = (payload) => request('POST', '/api/v1/admin/apps', payload)
export const updateApp = (slug, payload) => request('PUT', `/api/v1/admin/apps/${slug}`, payload)
export const deleteApp = (slug) => request('DELETE', `/api/v1/admin/apps/${encodeURIComponent(slug)}`)
// 埋点上报鉴权 token（生成后客户端须带 Bearer 上报，见 docs/tracking-design.md）
export const generateAnalyticsToken = (slug) => request('POST', `/api/v1/admin/apps/${slug}/analytics-token`)

// 图片上传（multipart，返回 { url }）
export async function uploadImage(file) {
  const form = new FormData()
  form.append('file', file)
  const res = await fetch('/api/v1/admin/media', {
    method: 'POST',
    headers: { Authorization: `Bearer ${getToken() ?? ''}` },
    body: form
  })
  return handleResponse(res, '上传失败')
}

// 安装包上传（multipart，返回 { url }；local 返回 /uploads/binaries/...，OSS 返回 CDN/公开 URL）
export async function uploadBinary(file) {
  const form = new FormData()
  form.append('file', file)
  const res = await fetch('/api/v1/admin/binaries', {
    method: 'POST',
    headers: { Authorization: `Bearer ${getToken() ?? ''}` },
    body: form
  })
  return handleResponse(res, '上传失败')
}

// 订单
export function listOrders({ status = '', email = '', limit = 20, offset = 0 } = {}) {
  const qs = new URLSearchParams({ status, email, limit: String(limit), offset: String(offset) })
  return request('GET', `/api/v1/admin/orders?${qs}`)
}
export const reissueCdk = (orderNo) => request('POST', `/api/v1/admin/orders/${orderNo}/reissue-cdk`)
export const refundOrder = (orderNo) => request('POST', `/api/v1/admin/orders/${orderNo}/refund`)
export const deleteOrder = (orderNo) => request('DELETE', `/api/v1/admin/orders/${encodeURIComponent(orderNo)}`)

// 版本
export const listVersions = (slug) => request('GET', `/api/v1/admin/apps/${slug}/versions`)
export const publishVersion = (slug, payload) => request('POST', `/api/v1/admin/apps/${slug}/versions`, payload)
export const deleteVersion = (slug, platform, channel, version) =>
  request('DELETE', `/api/v1/admin/apps/${slug}/versions/${encodeURIComponent(platform)}/${encodeURIComponent(channel)}/${encodeURIComponent(version)}`)

// Ed25519 授权
export const listLicenseLevels = (slug) => request('GET', `/api/v1/admin/apps/${slug}/license-levels`)
export const createLicenseLevel = (slug, payload) => request('POST', `/api/v1/admin/apps/${slug}/license-levels`, payload)
export const generateLicenseLevel = (slug, payload) => request('POST', `/api/v1/admin/apps/${slug}/license-levels/generate`, payload)
export const updateLicenseLevel = (id, payload) => request('PUT', `/api/v1/admin/license-levels/${id}`, payload)
export const deleteLicenseLevel = (id) => request('DELETE', `/api/v1/admin/license-levels/${id}`)
export const validateKeyPair = (payload) => request('POST', '/api/v1/admin/license-keypairs/validate', payload)
export const generateKeypair = () => request('POST', '/api/v1/admin/license-keypairs/generate')
export const listActivations = (slug, code) => request('GET', `/api/v1/admin/apps/${slug}/activations?code=${encodeURIComponent(code)}`)
export const listRecentActivations = (slug, limit = 100) => request('GET', `/api/v1/admin/apps/${slug}/recent-activations?limit=${encodeURIComponent(limit)}`)
export const unbindActivation = (slug, id) => request('POST', `/api/v1/admin/apps/${slug}/activations/${id}/unbind`)
// 激活码可用设备数运营操作（显式发起，服务端 log 记审计）
export const updateCdkMaxDevices = (slug, code, maxDevices) =>
  request('PUT', `/api/v1/admin/apps/${slug}/cdks/${encodeURIComponent(code)}/max-devices`, { maxDevices })
export const syncCdkMaxDevices = (slug, maxDevices) =>
  request('POST', `/api/v1/admin/apps/${slug}/cdks/sync-max-devices`, { maxDevices })

// 埋点看板
export const getAnalyticsSummary = (app, days) =>
  request('GET', `/api/v1/admin/analytics/summary?app=${encodeURIComponent(app ?? '')}&days=${days}`)

export const getAnalyticsRetention = (app, days) =>
  request('GET', `/api/v1/admin/analytics/retention?app=${encodeURIComponent(app ?? '')}&days=${days}`)

export async function exportAnalytics(app, days) {
  const qs = new URLSearchParams({ app: encodeURIComponent(app ?? ''), days: String(days) })
  const res = await fetch(`/api/v1/admin/analytics/export?${qs}`, {
    headers: { Authorization: `Bearer ${getToken() ?? ''}` }
  })
  if (!res.ok) {
    await handleResponse(res, '导出失败')
    throw new Error('导出失败')
  }
  const blob = await res.blob()
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `analytics-${app ?? 'all'}-${new Date().toISOString().slice(0, 10)}.csv`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

// 邮件持久化队列
export function listMailOutbox({ status = '', limit = 20, offset = 0 } = {}) {
  const qs = new URLSearchParams({ status, limit: String(limit), offset: String(offset) })
  return request('GET', `/api/v1/admin/mail/outbox?${qs}`)
}
export const retryMail = (id) => request('POST', `/api/v1/admin/mail/outbox/${id}/retry`)

// 埋点失败重试队列（analytics_outbox）
export function listAnalyticsOutbox({ status = '', limit = 20, offset = 0 } = {}) {
  const qs = new URLSearchParams({ status, limit: String(limit), offset: String(offset) })
  return request('GET', `/api/v1/admin/analytics/outbox?${qs}`)
}
export const retryAnalyticsEvent = (id) => request('POST', `/api/v1/admin/analytics/outbox/${id}/retry`)
