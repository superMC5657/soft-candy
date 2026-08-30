<script setup>
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useAppSlugParam } from '../../composables/useAppSlugParam'
import { exportAnalytics, getAnalyticsRetention, getAnalyticsSummary, listApps } from '../../api/admin'

const route = useRoute()
const router = useRouter()
const apps = ref([])
const { slug, resolveSlug } = useAppSlugParam({ fallbackFirst: false }) // 空 = 全部应用
const summary = ref(null)
const retention = ref(null)
const error = ref('')
const loading = ref(false)

// 时间范围与 URL ?days= 双向同步；缺省/非法值回落默认 7 天（第一个选项）
const DAY_OPTIONS = [7, 14, 30]
const days = ref(DAY_OPTIONS.includes(Number(route.query.days)) ? Number(route.query.days) : 7)
watch(days, (val) => {
  const query = { ...route.query }
  if (DAY_OPTIONS.includes(val) && val !== 7) query.days = String(val)
  else delete query.days
  router.replace({ query })
})

// 留存观察点列（与后端 store.retentionDays 一致）
const retentionDays = [1, 3, 7, 14, 30]

async function loadApps() {
  try {
    apps.value = await listApps()
    slug.value = resolveSlug(apps.value) // URL 参数指向的产品不存在时清回「全部应用」
  } catch (e) {
    error.value = e.message ?? '加载产品失败'
  }
}

async function loadSummary() {
  loading.value = true
  error.value = ''
  try {
    summary.value = await getAnalyticsSummary(slug.value, days.value)
    retention.value = await getAnalyticsRetention(slug.value, days.value)
  } catch (e) {
    error.value = e.message ?? '加载数据失败'
  } finally {
    loading.value = false
  }
}

watch([slug, days], loadSummary)
onMounted(() => loadApps().then(loadSummary))

// 每日趋势柱状图：按最大会话数归一化高度，全 0 时给出占位高度
function barHeight(sessions) {
  const max = Math.max(...summary.value.daily.map((d) => d.sessions), 0)
  if (max <= 0) return 4
  return Math.max(4, Math.round((sessions / max) * 100))
}

function fmtCount(n) {
  return (n ?? 0).toLocaleString('zh-CN')
}

// 留存率展示：命中观察点才会返回（未到期被后端过滤），否则显示 "—"
function retentionCell(cohort, day) {
  const p = (cohort.retention ?? []).find((r) => r.day === day)
  if (!p) return '—'
  return `${fmtCount(p.devices)} / ${p.rate.toFixed(1)}%`
}

async function downloadCsv() {
  try {
    await exportAnalytics(slug.value, days.value)
  } catch (e) {
    error.value = e.message ?? '导出失败'
  }
}
</script>

<template>
  <section class="page">
    <header class="page-head">
      <h1>数据看板</h1>
      <p class="page-sub">客户端正常退出时上报的会话统计（尽力而为，仅统计已接收数据）</p>
    </header>

    <p v-if="error" class="notice err" role="alert">{{ error }}</p>

    <div class="filters">
      <label>
        <span>产品</span>
        <select v-model="slug">
          <option value="">全部应用</option>
          <option v-for="app in apps" :key="app.slug" :value="app.slug">{{ app.name }}（{{ app.slug }}）</option>
        </select>
      </label>
      <label>
        <span>时间范围</span>
        <select v-model.number="days">
          <option :value="7">近 7 天</option>
          <option :value="14">近 14 天</option>
          <option :value="30">近 30 天</option>
        </select>
      </label>
      <button class="btn btn-secondary export-btn" type="button" @click="downloadCsv">导出 CSV</button>
      <p v-if="loading" class="filter-hint">加载中…</p>
    </div>

    <template v-if="summary">
      <div class="cards">
        <div class="stat-card">
          <span class="stat-label">会话总数</span>
          <span class="stat-value">{{ fmtCount(summary.totals.sessions) }}</span>
        </div>
        <div class="stat-card">
          <span class="stat-label">活跃设备</span>
          <span class="stat-value">{{ fmtCount(summary.totals.activeDevices) }}</span>
        </div>
        <div class="stat-card">
          <span class="stat-label">Pro 会话</span>
          <span class="stat-value">{{ fmtCount(summary.totals.paidSessions) }}</span>
        </div>
        <div class="stat-card">
          <span class="stat-label">Free 会话</span>
          <span class="stat-value">{{ fmtCount(summary.totals.freeSessions) }}</span>
        </div>
      </div>

      <div class="chart-card">
        <h2>每日会话趋势（近 {{ summary.days }} 天）</h2>
        <div class="bars">
          <div v-for="d in summary.daily" :key="d.date" class="bar-col" :title="`${d.date}：${d.sessions} 次会话`">
            <span class="bar" :style="{ height: barHeight(d.sessions) + '%' }"></span>
            <span class="bar-label">{{ d.date.slice(5) }}</span>
          </div>
        </div>
      </div>

      <div class="chart-card" v-if="retention">
        <h2>留存分析（近 {{ retention.days }} 天新增设备）</h2>
        <p class="card-hint">
          cohort = 设备首次活跃日；表格为首次活跃于该日期的设备数，以及第 1/3/7/14/30 天仍有活跃的设备数 / 留存率。
          未到期（尚未到达观察日）显示 —。
        </p>
        <div class="retention-scroll">
          <table class="retention-table">
            <thead>
              <tr>
                <th>首次活跃日</th>
                <th class="num">新增设备</th>
                <th class="num" v-for="d in retentionDays" :key="d">第 {{ d }} 天</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="c in retention.cohorts" :key="c.date">
                <td>{{ c.date }}</td>
                <td class="num">{{ fmtCount(c.devices) }}</td>
                <td class="num" v-for="d in retentionDays" :key="d">{{ retentionCell(c, d) }}</td>
              </tr>
              <tr v-if="retention.cohorts.length === 0"><td :colspan="2 + retentionDays.length" class="empty">暂无数据</td></tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="tables">
        <div class="table-card">
          <h2>按授权状态</h2>
          <table>
            <thead>
              <tr><th>状态</th><th class="num">会话数</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in summary.byLicense" :key="row.key">
                <td>{{ row.key === 'pro' ? 'Pro（已付费）' : row.key === 'free' ? 'Free（免费版）' : row.key }}</td>
                <td class="num">{{ fmtCount(row.count) }}</td>
              </tr>
              <tr v-if="summary.byLicense.length === 0"><td colspan="2" class="empty">暂无数据</td></tr>
            </tbody>
          </table>
        </div>

        <div class="table-card">
          <h2>按版本</h2>
          <table>
            <thead>
              <tr><th>版本</th><th class="num">会话数</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in summary.byVersion" :key="row.key">
                <td>{{ row.key }}</td>
                <td class="num">{{ fmtCount(row.count) }}</td>
              </tr>
              <tr v-if="summary.byVersion.length === 0"><td colspan="2" class="empty">暂无数据</td></tr>
            </tbody>
          </table>
        </div>

        <div class="table-card">
          <h2>按系统</h2>
          <table>
            <thead>
              <tr><th>系统</th><th class="num">会话数</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in summary.byOS" :key="row.key">
                <td>{{ row.key }}</td>
                <td class="num">{{ fmtCount(row.count) }}</td>
              </tr>
              <tr v-if="summary.byOS.length === 0"><td colspan="2" class="empty">暂无数据</td></tr>
            </tbody>
          </table>
        </div>

        <div class="table-card">
          <h2>按架构</h2>
          <table>
            <thead>
              <tr><th>架构</th><th class="num">会话数</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in summary.byArch" :key="row.key">
                <td>{{ row.key }}</td>
                <td class="num">{{ fmtCount(row.count) }}</td>
              </tr>
              <tr v-if="summary.byArch.length === 0"><td colspan="2" class="empty">暂无数据</td></tr>
            </tbody>
          </table>
        </div>

        <div class="table-card" v-if="slug">
          <h2>功能使用分布</h2>
          <p class="card-hint">
            仅展示当前所选产品的自定义功能数据（image-viewer 为图片格式浏览），
            不与其他产品混排。
          </p>
          <table>
            <thead>
              <tr><th>功能</th><th class="num">使用次数</th></tr>
            </thead>
            <tbody>
              <tr v-for="row in summary.byFeature" :key="row.key">
                <td>{{ row.key }}</td>
                <td class="num">{{ fmtCount(row.count) }}</td>
              </tr>
              <tr v-if="summary.byFeature.length === 0"><td colspan="2" class="empty">该产品暂未上报功能使用数据</td></tr>
            </tbody>
          </table>
        </div>
        <div v-else class="table-card">
          <h2>功能使用分布</h2>
          <p class="filter-hint" style="padding: 0.5rem 0">
            各产品上报的功能数据维度不同（如 image-viewer 为图片格式浏览，速记鸭可能为创建消息数），
            不可放在一起比较，仅在选择具体产品后展示。
          </p>
        </div>
      </div>
    </template>
  </section>
</template>

<style scoped>
.page {
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.page-head h1 {
  font-size: 24px;
  font-weight: 700;
  margin-bottom: 6px;
}

.page-sub {
  font-size: 14px;
  color: var(--text-secondary);
}

.notice.err {
  padding: 12px 16px;
  border-radius: var(--radius-field);
  background: rgba(255, 59, 48, 0.08);
  color: var(--danger);
}

.filters {
  display: flex;
  align-items: flex-end;
  gap: 16px;
  flex-wrap: wrap;
}

.filters label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  color: var(--text-secondary);
}

.filters select {
  height: 40px;
  min-width: 180px;
  padding: 0 12px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  font-family: inherit;
  font-size: 14px;
  color: var(--text-primary);
  background: var(--bg-primary);
}

.filter-hint {
  font-size: 13px;
  color: var(--text-secondary);
  padding-bottom: 10px;
}

.card-hint {
  font-size: 13px;
  color: var(--text-secondary);
  margin-top: -6px;
  padding-bottom: 10px;
}

.export-btn {
  height: 40px;
  padding: 0 20px;
  font-size: 14px;
}

.cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: 16px;
}

.stat-card {
  background: var(--bg-primary);
  border: 1px solid #e8e8ed;
  border-radius: var(--radius-card);
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.stat-label {
  font-size: 13px;
  color: var(--text-secondary);
}

.stat-value {
  font-size: 32px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.chart-card {
  background: var(--bg-primary);
  border: 1px solid #e8e8ed;
  border-radius: var(--radius-card);
  padding: 20px;
}

.chart-card h2,
.table-card h2 {
  font-size: 15px;
  font-weight: 600;
  margin-bottom: 16px;
}

/* 留存分析表格：横向可滚动，防止窄屏挤压 */
.retention-scroll {
  overflow-x: auto;
}

.retention-table {
  width: 100%;
  min-width: 560px;
  border-collapse: collapse;
  font-size: 13px;
}

.retention-table th,
.retention-table td {
  text-align: left;
  padding: 8px 6px;
  border-bottom: 1px solid #f0f0f3;
  white-space: nowrap;
}

.retention-table th {
  font-weight: 600;
  color: var(--text-secondary);
}

.retention-table td.num,
.retention-table th.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.retention-table .empty {
  color: var(--text-secondary);
  text-align: center;
  padding: 16px 0;
  white-space: normal;
}

.bars {
  display: flex;
  align-items: flex-end;
  gap: 4px;
  height: 180px;
  overflow-x: auto;
}

.bar-col {
  flex: 1 0 24px;
  height: 100%;
  display: flex;
  flex-direction: column;
  justify-content: flex-end;
  align-items: center;
  gap: 6px;
}

.bar {
  width: 60%;
  max-width: 28px;
  border-radius: 4px 4px 0 0;
  background: var(--accent); /* 旧浏览器回退 */
  background: linear-gradient(180deg, var(--accent), color-mix(in srgb, var(--accent) 55%, white));
  min-height: 4px;
}

.bar-label {
  font-size: 10px;
  color: var(--text-secondary);
  white-space: nowrap;
}

.tables {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 16px;
}

.table-card {
  background: var(--bg-primary);
  border: 1px solid #e8e8ed;
  border-radius: var(--radius-card);
  padding: 20px;
}

.table-card table {
  width: 100%;
  border-collapse: collapse;
  font-size: 14px;
}

.table-card th,
.table-card td {
  text-align: left;
  padding: 8px 4px;
  border-bottom: 1px solid #f0f0f3;
}

.table-card th {
  font-weight: 600;
  color: var(--text-secondary);
  font-size: 13px;
}

.table-card td.num,
.table-card th.num {
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.table-card .empty {
  color: var(--text-secondary);
  text-align: center;
  padding: 16px 0;
}
</style>
