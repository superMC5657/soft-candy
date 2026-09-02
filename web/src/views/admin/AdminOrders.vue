<script setup>
import { onMounted, reactive, ref } from 'vue'
import { useParamSync } from '../../composables/useParamSync'
import { listOrders, reissueCdk, refundOrder, deleteOrder } from '../../api/admin'

const STATUS_LABEL = { pending: '待支付', paid: '已支付', expired: '已过期', refunded: '已退款' }

const status = useParamSync('status', '', {
  storageKey: 'soft_candy_orders_status',
  validator: (v) => ['', 'pending', 'paid', 'expired', 'refunded'].includes(v)
})
const filter = reactive({ status, email: '' })
const rows = ref([])
const total = ref(0)
const offset = ref(0)
const limit = 20
const loading = ref(false)
const notice = ref('')
const noticeKind = ref('ok')

async function load() {
  loading.value = true
  try {
    const data = await listOrders({ ...filter, limit, offset: offset.value })
    rows.value = data.orders
    total.value = data.total
  } catch (e) {
    show(e.message ?? '加载失败', 'err')
  } finally {
    loading.value = false
  }
}

function search() {
  offset.value = 0
  load()
}

function show(text, kind = 'ok') {
  notice.value = text
  noticeKind.value = kind
  if (kind === 'ok') setTimeout(() => (notice.value = ''), 4000)
}

async function doReissue(order) {
  if (!window.confirm(`为订单 ${order.orderNo} 补发新激活码？原码将作废并邮件通知买家。`)) return
  try {
    const data = await reissueCdk(order.orderNo)
    show(`已补发：${data.cdk}`)
    load()
  } catch (e) {
    show(e.message ?? '补发失败', 'err')
  }
}

async function doRefund(order) {
  if (!window.confirm(`确认退款订单 ${order.orderNo}？将原路退款、作废激活码并邮件通知买家。`)) return
  try {
    await refundOrder(order.orderNo)
    show('退款完成')
    load()
  } catch (e) {
    show(e.message ?? '退款失败', 'err')
  }
}

async function doDelete(order) {
  const isRefunded = order.status === 'refunded'
  const msg = isRefunded
    ? `删除已退款订单 ${order.orderNo}？该订单的激活码与设备绑定记录会一并删除，删除后不可恢复。`
    : `删除订单 ${order.orderNo}？该订单未支付、未发卡，删除后不可恢复。`
  if (!window.confirm(msg)) return
  try {
    await deleteOrder(order.orderNo)
    show('订单已删除')
    load()
  } catch (e) {
    show(e.message ?? '删除失败', 'err')
  }
}

function fmtTime(iso) {
  return iso ? new Date(iso).toLocaleString('zh-CN', { hour12: false }) : '—'
}

onMounted(load)
</script>

<template>
  <section class="page">
    <header class="page-head">
      <h1>订单</h1>
      <p class="page-sub">共 {{ total }} 笔 · 补发用于漏单找回，退款会作废激活码</p>
    </header>

    <form class="filters" @submit.prevent="search">
      <select v-model="filter.status" @change="search">
        <option value="">全部状态</option>
        <option value="pending">待支付</option>
        <option value="paid">已支付</option>
        <option value="expired">已过期</option>
        <option value="refunded">已退款</option>
      </select>
      <input v-model="filter.email" type="text" placeholder="按邮箱搜索" />
      <button class="btn btn-primary filter-btn" type="submit">查询</button>
    </form>

    <p v-if="notice" class="notice" :class="noticeKind" role="status">{{ notice }}</p>

    <div class="table-card">
      <table>
        <thead>
          <tr>
            <th>订单号</th>
            <th>产品</th>
            <th>邮箱</th>
            <th>金额</th>
            <th>状态</th>
            <th>激活码</th>
            <th>下单时间</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!loading && rows.length === 0">
            <td colspan="8" class="empty">暂无订单</td>
          </tr>
          <tr v-for="o in rows" :key="o.orderNo">
            <td class="mono">{{ o.orderNo }}</td>
            <td>{{ o.appName }}</td>
            <td>{{ o.email }}</td>
            <td>¥{{ o.price }}</td>
            <td><span class="tag" :class="o.status">{{ STATUS_LABEL[o.status] ?? o.status }}</span></td>
            <td class="mono">{{ o.cdk || '—' }}</td>
            <td>{{ fmtTime(o.createdAt) }}</td>
            <td class="ops">
              <template v-if="o.status === 'paid'">
                <button type="button" @click="doReissue(o)">补发</button>
                <button type="button" class="danger" @click="doRefund(o)">退款</button>
              </template>
              <button
                v-else-if="o.status === 'pending' || o.status === 'expired' || o.status === 'refunded'"
                type="button"
                class="danger"
                @click="doDelete(o)"
              >
                删除
              </button>
              <span v-else class="no-op">—</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <footer class="pager">
      <button type="button" :disabled="offset === 0" @click="offset -= limit; load()">上一页</button>
      <span>{{ offset + 1 }}–{{ Math.min(offset + limit, total) }} / {{ total }}</span>
      <button type="button" :disabled="offset + limit >= total" @click="offset += limit; load()">下一页</button>
    </footer>
  </section>
</template>

<style scoped>
.page-head h1 {
  font-size: 28px;
  font-weight: 700;
}

.page-sub {
  color: var(--text-secondary);
  font-size: 14px;
  margin-top: 4px;
}

.filters {
  display: flex;
  gap: 12px;
  margin: 24px 0;
}

.filters select,
.filters input {
  height: 40px;
  padding: 0 14px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  background: var(--bg-primary);
  font-family: inherit;
  font-size: 14px;
}

.filters input {
  width: 240px;
}

.filter-btn {
  height: 40px;
  padding: 0 24px;
  font-size: 14px;
}

.notice {
  margin-bottom: 16px;
  padding: 12px 16px;
  border-radius: var(--radius-field);
  font-size: 14px;
}

.notice.ok {
  background: rgba(36, 138, 61, 0.1);
  color: var(--success);
}

.notice.err {
  background: rgba(215, 0, 21, 0.08);
  color: var(--danger);
}

.table-card {
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  overflow-x: auto;
}

table {
  width: 100%;
  border-collapse: collapse;
  font-size: 14px;
  min-width: 900px;
}

th {
  text-align: left;
  padding: 14px 16px;
  color: var(--text-secondary);
  font-weight: 500;
  border-bottom: 1px solid #e8e8ed;
  white-space: nowrap;
}

td {
  padding: 14px 16px;
  border-bottom: 1px solid #f0f0f2;
}

tr:last-child td {
  border-bottom: none;
}

.mono {
  font-family: var(--font-mono);
  font-size: 13px;
}

.empty {
  text-align: center;
  color: var(--text-secondary);
  padding: 40px;
}

.tag {
  display: inline-block;
  padding: 2px 10px;
  border-radius: 980px;
  font-size: 12px;
  background: var(--bg-alt);
  color: var(--text-secondary);
}

.tag.paid {
  background: rgba(36, 138, 61, 0.12);
  color: var(--success);
}

.tag.refunded {
  background: rgba(215, 0, 21, 0.08);
  color: var(--danger);
}

.ops {
  white-space: nowrap;
}

.ops button {
  all: unset;
  cursor: pointer;
  color: var(--accent);
  font-size: 14px;
  margin-right: 12px;
}

.ops button:hover {
  text-decoration: underline;
}

.ops button.danger {
  color: var(--danger);
}

.no-op {
  color: var(--text-secondary);
}

.pager {
  display: flex;
  align-items: center;
  gap: 16px;
  margin-top: 16px;
  font-size: 14px;
  color: var(--text-secondary);
}

.pager button {
  all: unset;
  cursor: pointer;
  color: var(--accent);
}

.pager button:disabled {
  color: #c7c7cc;
  cursor: default;
}
</style>
