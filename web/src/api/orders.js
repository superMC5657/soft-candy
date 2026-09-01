// 订单数据层：真实 API 实现，契约见 docs/api.md
//   createOrder()    → POST /api/v1/orders
//   fetchOrder()     → GET  /api/v1/orders/{orderNo}
//   mockPayOrder()   → POST /api/v1/mock/pay/{orderNo}（仅后端 PAYMENT_PROVIDER=mock 时存在）
const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms))

async function request(method, url, body) {
  const res = await fetch(url, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    throw { status: res.status, error: data?.error ?? 'UNKNOWN', message: data?.message ?? `请求失败（${res.status}）` }
  }
  return data
}

/** 契约：POST /api/v1/orders → { orderNo, payUrl }；level 为授权等级（必填，服务端校验） */
export async function createOrder({ appSlug, email, level }) {
  return request('POST', '/api/v1/orders', { appSlug, email, level })
}

/** 契约：GET /api/v1/orders/{orderNo}，404 时返回 null */
export async function fetchOrder(orderNo) {
  try {
    return await request('GET', `/api/v1/orders/${orderNo}`)
  } catch (e) {
    if (e.status === 404) return null
    throw e
  }
}

/** 模拟收银台的"支付成功"（仅 mock 渠道）；真实渠道下不存在此调用路径 */
export async function mockPayOrder(orderNo) {
  await delay(300) // 模拟收银台处理耗时，保留原有页面体验
  return request('POST', `/api/v1/mock/pay/${orderNo}`)
}
