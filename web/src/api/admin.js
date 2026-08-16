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

async function request(method, url, body, withAuth = true) {
  const headers = {}
  if (body) headers['Content-Type'] = 'application/json'
  if (withAuth) headers.Authorization = `Bearer ${getToken() ?? ''}`

  const res = await fetch(url, {
    method,
    headers,
    body: body ? JSON.stringify(body) : undefined
  })
  const data = await res.json().catch(() => null)

  if (res.status === 401 && withAuth) {
    clearToken()
    window.location.href = '/admin/login'
    throw new Error('会话已过期，请重新登录')
  }
  if (!res.ok) {
    throw { status: res.status, error: data?.error ?? 'UNKNOWN', message: data?.message ?? `请求失败（${res.status}）` }
  }
  return data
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

// 图片上传（multipart，返回 { url }）；错误处理与 request 一致
export async function uploadImage(file) {
  const form = new FormData()
  form.append('file', file)
  const res = await fetch('/api/v1/admin/media', {
    method: 'POST',
    headers: { Authorization: `Bearer ${getToken() ?? ''}` },
    body: form
  })
  const data = await res.json().catch(() => null)
  if (res.status === 401) {
    clearToken()
    window.location.href = '/admin/login'
    throw new Error('会话已过期，请重新登录')
  }
  if (!res.ok) {
    throw { status: res.status, error: data?.error ?? 'UNKNOWN', message: data?.message ?? `上传失败（${res.status}）` }
  }
  return data
}

// 订单
export function listOrders({ status = '', email = '', limit = 20, offset = 0 } = {}) {
  const qs = new URLSearchParams({ status, email, limit: String(limit), offset: String(offset) })
  return request('GET', `/api/v1/admin/orders?${qs}`)
}
export const reissueCdk = (orderNo) => request('POST', `/api/v1/admin/orders/${orderNo}/reissue-cdk`)
export const refundOrder = (orderNo) => request('POST', `/api/v1/admin/orders/${orderNo}/refund`)

// 版本
export const listVersions = (slug) => request('GET', `/api/v1/admin/apps/${slug}/versions`)
export const publishVersion = (slug, payload) => request('POST', `/api/v1/admin/apps/${slug}/versions`, payload)

// Ed25519 授权
export const listLicenseLevels = (slug) => request('GET', `/api/v1/admin/apps/${slug}/license-levels`)
export const createLicenseLevel = (slug, payload) => request('POST', `/api/v1/admin/apps/${slug}/license-levels`, payload)
export const generateLicenseLevel = (slug, payload) => request('POST', `/api/v1/admin/apps/${slug}/license-levels/generate`, payload)
export const updateLicenseLevel = (id, payload) => request('PUT', `/api/v1/admin/license-levels/${id}`, payload)
export const deleteLicenseLevel = (id) => request('DELETE', `/api/v1/admin/license-levels/${id}`)
export const validateKeyPair = (payload) => request('POST', '/api/v1/admin/license-keypairs/validate', payload)
export const listActivations = (slug, code) => request('GET', `/api/v1/admin/apps/${slug}/activations?code=${encodeURIComponent(code)}`)
export const unbindActivation = (slug, id) => request('POST', `/api/v1/admin/apps/${slug}/activations/${id}/unbind`)
