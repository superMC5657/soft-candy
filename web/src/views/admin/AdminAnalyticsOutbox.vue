<script setup>
import { onMounted, reactive, ref } from 'vue'
import { useParamSync } from '../../composables/useParamSync'
import { listAnalyticsOutbox, retryAnalyticsEvent } from '../../api/admin'

const STATUS_LABEL = { pending: '待重试', sent: '已落库', dropped: '已丢弃' }

const status = useParamSync('status', '', {
  storageKey: 'soft_candy_analytics_outbox_status',
  validator: (v) => ['', 'pending', 'sent', 'dropped'].includes(v)
})
const filter = reactive({ status })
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
    const data = await listAnalyticsOutbox({ ...filter, limit, offset: offset.value })
    rows.value = data.items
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

async function doRetry(item) {
  if (!window.confirm(`重试设备 ${item.deviceId || '（未知）'} 的 ${item.appSlug || `应用 #${item.appId}`} 埋点事件？`)) return
  try {
    await retryAnalyticsEvent(item.id)
    show('已加入重试队列')
    load()
  } catch (e) {
    show(e.message ?? '重试失败', 'err')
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
      <h1>埋点队列</h1>
      <p class="page-sub">共 {{ total }} 条 · tracking_events 落库失败的事件进入该队列，后台 worker 自动重试，失败按退避策略重试</p>
    </header>

    <form class="filters" @submit.prevent="search">
      <select v-model="filter.status" @change="search">
        <option value="">全部状态</option>
        <option value="pending">待重试</option>
        <option value="sent">已落库</option>
        <option value="dropped">已丢弃</option>
      </select>
      <button class="btn btn-primary filter-btn" type="submit">查询</button>
    </form>

    <p v-if="notice" class="notice" :class="noticeKind" role="status">{{ notice }}</p>

    <div class="table-card">
      <table>
        <thead>
          <tr>
            <th>ID</th>
            <th>产品</th>
            <th>设备</th>
            <th>版本</th>
            <th>尝试次数</th>
            <th>状态</th>
            <th>下次重试</th>
            <th>最近错误</th>
            <th>接收时间</th>
            <th>落库时间</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="!loading && rows.length === 0">
            <td colspan="11" class="empty">暂无排队事件</td>
          </tr>
          <tr v-for="item in rows" :key="item.id">
            <td class="mono">{{ item.id }}</td>
            <td>{{ item.appSlug || '—' }}</td>
            <td class="mono" :title="item.deviceId">{{ item.deviceId || '—' }}</td>
            <td>{{ item.version || '—' }}</td>
            <td>{{ item.attempts }}</td>
            <td><span class="tag" :class="item.status">{{ STATUS_LABEL[item.status] ?? item.status }}</span></td>
            <td>{{ fmtTime(item.nextAt) }}</td>
            <td class="error" :title="item.lastError">{{ item.lastError || '—' }}</td>
            <td>{{ fmtTime(item.receivedAt) }}</td>
            <td>{{ fmtTime(item.sentAt) }}</td>
            <td class="ops">
              <button
                v-if="item.status === 'pending' || item.status === 'dropped'"
                type="button"
                @click="doRetry(item)"
              >
                重试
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

.filters select {
  height: 40px;
  padding: 0 14px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  background: var(--bg-primary);
  font-family: inherit;
  font-size: 14px;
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
  min-width: 1180px;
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
  max-width: 260px;
}

tr:last-child td {
  border-bottom: none;
}

.mono {
  font-family: var(--font-mono);
  font-size: 13px;
}

.device,
.error {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.error {
  color: var(--danger);
  max-width: 220px;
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

.tag.sent {
  background: rgba(36, 138, 61, 0.12);
  color: var(--success);
}

.tag.dropped {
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
}

.ops button:hover {
  text-decoration: underline;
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
