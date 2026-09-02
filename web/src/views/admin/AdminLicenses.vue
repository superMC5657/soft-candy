<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useAppSlugParam } from '../../composables/useAppSlugParam'
import { useParamSync } from '../../composables/useParamSync'
import {
  listApps,
  listLicenseLevels,
  createLicenseLevel,
  updateLicenseLevel,
  deleteLicenseLevel,
  validateKeyPair,
  generateKeypair,
  listActivations,
  listRecentActivations,
  unbindActivation,
  updateCdkMaxDevices,
  syncCdkMaxDevices
} from '../../api/admin'

const apps = ref([])
const { slug, resolveSlug } = useAppSlugParam()
const levels = ref([])
const notice = ref('')
const noticeKind = ref('ok')

const editing = ref(false)
const isCreate = ref(true)
const saving = ref(false)
const formError = ref('')

const emptyForm = () => ({
  name: '',
  label: '',
  description: '',
  publicKey: '',
  privateKey: '',
  features: '',
  tokenTtlDays: 30,
  enabled: true
})

const form = reactive(emptyForm())

const activationCode = ref('')
const cdkInfo = ref(null)
const activations = ref([])
const activationLoading = ref(false)
const limitDraft = ref(0)
const limitSaving = ref(false)
const syncSaving = ref(false)

const currentApp = computed(() => apps.value.find((a) => a.slug === slug.value))

// 未查询状态：展示该产品最近激活记录（最多 100 条），前端分页，每页条数可设置
const recentActivations = ref([])
const recentLoading = ref(false)
const page = ref(1)
const pageSize = useParamSync('pageSize', 20, {
  isNumber: true,
  storageKey: 'soft_candy_licenses_page_size',
  validator: (v) => [10, 20, 50, 100].includes(Number(v))
})

const totalPages = computed(() => Math.max(1, Math.ceil(recentActivations.value.length / pageSize.value)))
const pagedActivations = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return recentActivations.value.slice(start, start + pageSize.value)
})
// 查询状态显示查询结果，未查询状态显示最近激活分页结果
const currentActivations = computed(() => (cdkInfo.value ? activations.value : pagedActivations.value))

async function loadApps() {
  try {
    apps.value = await listApps()
    const prev = slug.value
    slug.value = resolveSlug(apps.value)
    // 选中值未变化时 watch 不会触发，返回 true 让调用方补一次数据加载
    return slug.value === prev
  } catch (e) {
    show(e.message ?? '加载失败', 'err')
  }
}

async function loadLevels() {
  if (!slug.value) return
  try {
    levels.value = await listLicenseLevels(slug.value)
  } catch (e) {
    show(e.message ?? '加载失败', 'err')
  }
}

function show(text, kind = 'ok') {
  notice.value = text
  noticeKind.value = kind
  if (kind === 'ok') setTimeout(() => (notice.value = ''), 5000)
}

function toFeatures(text) {
  return text
    .split(/[\n,，]/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function openCreate() {
  Object.assign(form, emptyForm())
  isCreate.value = true
  editing.value = true
  formError.value = ''
}

function openEdit(level) {
  Object.assign(form, {
    name: level.name,
    label: level.label,
    description: level.description,
    publicKey: level.publicKey,
    privateKey: level.privateKey,
    features: (level.features || []).join('\n'),
    tokenTtlDays: level.tokenTtlDays ?? 30,
    enabled: level.enabled
  })
  isCreate.value = false
  editing.value = true
  formError.value = ''
}

async function submit() {
  formError.value = ''
  saving.value = true
  const payload = { ...form, features: toFeatures(form.features) }
  try {
    if (isCreate.value) {
      await createLicenseLevel(slug.value, payload)
      show('已保存授权等级')
    } else {
      const target = levels.value.find((item) => item.name === form.name)
      if (!target) throw new Error('找不到当前授权等级')
      await updateLicenseLevel(target.id, payload)
      show('已更新授权等级')
    }
    editing.value = false
    loadLevels()
  } catch (e) {
    formError.value = e.message ?? '保存失败'
  } finally {
    saving.value = false
  }
}

async function generate() {
  formError.value = ''
  saving.value = true
  try {
    const kp = await generateKeypair()
    form.publicKey = kp.publicKey
    form.privateKey = kp.privateKey
    show('已生成密钥对，填完名称等信息后点「保存」入库')
  } catch (e) {
    formError.value = e.message ?? '生成失败'
  } finally {
    saving.value = false
  }
}

async function checkKeyPair() {
  formError.value = ''
  try {
    await validateKeyPair({ publicKey: form.publicKey, privateKey: form.privateKey })
    show('密钥对验证通过')
  } catch (e) {
    formError.value = e.message ?? '密钥对验证失败'
  }
}

async function removeLevel(level) {
  if (!window.confirm(`删除授权等级 ${level.name}？已有令牌会因此无法继续续验。`)) return
  try {
    await deleteLicenseLevel(level.id)
    show('已删除授权等级')
    loadLevels()
  } catch (e) {
    show(e.message ?? '删除失败', 'err')
  }
}

async function loadRecent() {
  if (!slug.value) return
  recentLoading.value = true
  try {
    const data = await listRecentActivations(slug.value, 100)
    recentActivations.value = data.activations || []
    if (page.value > totalPages.value) page.value = totalPages.value
  } catch (e) {
    recentActivations.value = []
    show(e.message ?? '加载失败', 'err')
  } finally {
    recentLoading.value = false
  }
}

async function searchActivations() {
  const code = activationCode.value.trim()
  if (!code) {
    // 清空输入后提交 → 回到「最近激活」列表
    cdkInfo.value = null
    activations.value = []
    page.value = 1
    loadRecent()
    return
  }
  activationLoading.value = true
  try {
    const data = await listActivations(slug.value, code)
    cdkInfo.value = data.cdk
    limitDraft.value = data.cdk.maxUses
    activations.value = data.activations
  } catch (e) {
    cdkInfo.value = null
    activations.value = []
    show(e.message ?? '查询失败', 'err')
  } finally {
    activationLoading.value = false
  }
}

async function doUnbind(item) {
  if (!window.confirm(`解绑设备 ${item.deviceId}？解绑后会释放一个可用次数。`)) return
  try {
    await unbindActivation(slug.value, item.id)
    show('已解绑设备')
    if (cdkInfo.value) searchActivations()
    else loadRecent()
  } catch (e) {
    show(e.message ?? '解绑失败', 'err')
  }
}

// 调整单张激活码可用设备数（服务端 log 记审计）
async function doUpdateLimit() {
  const max = Number(limitDraft.value)
  if (!Number.isInteger(max) || max < 1 || max > 100) {
    show('设备数应为 1-100 的整数', 'err')
    return
  }
  if (!window.confirm(`将激活码 ${cdkInfo.value.code} 的可用设备数调整为 ${max} 台？`)) return
  limitSaving.value = true
  try {
    await updateCdkMaxDevices(slug.value, cdkInfo.value.code, max)
    show(`已调整：${cdkInfo.value.maxUses} → ${max} 台设备`)
    searchActivations()
  } catch (e) {
    show(e.message ?? '调整失败', 'err')
  } finally {
    limitSaving.value = false
  }
}

// 批量将本产品全部未作废激活码的设备数同步为指定值（显式操作，非自动联动）
async function doSyncLimit() {
  const raw = window.prompt(
    '输入本产品全部未作废激活码的可用设备数（1-100，取消则不操作）：',
    currentApp.value?.activationLimit ?? ''
  )
  if (raw === null) return
  const max = Number(raw)
  if (!Number.isInteger(max) || max < 1 || max > 100) {
    show('设备数应为 1-100 的整数', 'err')
    return
  }
  if (!window.confirm(`确定将「${slug.value}」下全部未作废激活码的可用设备数同步为 ${max} 台？此操作影响所有已发激活码。`)) return
  syncSaving.value = true
  try {
    const data = await syncCdkMaxDevices(slug.value, max)
    show(`已同步 ${data.updated} 张激活码为 ${data.maxDevices} 台设备`)
  } catch (e) {
    show(e.message ?? '同步失败', 'err')
  } finally {
    syncSaving.value = false
  }
}

function fmtTime(iso) {
  return iso ? new Date(iso).toLocaleString('zh-CN', { hour12: false }) : '—'
}

watch(slug, () => {
  editing.value = false
  loadLevels()
  // 切换产品时回到「最近激活」列表（未查询状态）
  activationCode.value = ''
  cdkInfo.value = null
  activations.value = []
  page.value = 1
  loadRecent()
})

onMounted(async () => {
  const unchanged = await loadApps()
  if (unchanged) {
    // URL ?app= 参数使 slug 初始即为选中值、watch 未触发，手动补一次加载
    loadLevels()
    loadRecent()
  }
})
</script>

<template>
  <section class="page">
    <header class="page-head">
      <div>
        <h1>激活授权</h1>
        <p class="page-sub">每个应用独立配置 Ed25519 多级密钥；付费后自动发码并受应用可用次数限制</p>
      </div>
      <div class="head-select">
        <span>产品</span>
        <select v-model="slug">
          <option v-for="app in apps" :key="app.slug" :value="app.slug">{{ app.name }}（{{ app.slug }}）</option>
        </select>
      </div>
    </header>

    <p v-if="notice" class="notice" :class="noticeKind" role="status">{{ notice }}</p>

    <div class="layout">
      <form v-if="editing" class="form-card" @submit.prevent="submit">
        <h2>{{ isCreate ? '新增授权等级' : `编辑 · ${form.label || form.name}` }}</h2>
        <div class="grid">
          <label>
            <span>等级标识</span>
            <input v-model="form.name" placeholder="如 pro / enterprise" required :disabled="!isCreate" />
          </label>
          <label>
            <span>等级名称</span>
            <input v-model="form.label" placeholder="如 专业版" required />
          </label>
        </div>
        <label>
          <span>等级说明</span>
          <textarea v-model="form.description" rows="2" placeholder="该等级包含的能力说明（可选）"></textarea>
        </label>
        <label>
          <span>能力标识（每行一个，写入 JWT features）</span>
          <textarea v-model="form.features" rows="4" placeholder="pro&#10;ocr&#10;sync"></textarea>
        </label>
        <label>
          <span>令牌有效期（天，1~3650）</span>
          <input v-model.number="form.tokenTtlDays" type="number" min="1" max="3650" required />
          <small class="field-hint">激活与在线续验签发的 JWT 有效期，到期前客户端需在线续验；默认 30 天</small>
        </label>
        <label class="check">
          <input v-model="form.enabled" type="checkbox" />
          <span>启用该等级（停用后不再接受新激活）</span>
        </label>
        <label>
          <span>Ed25519 公钥 PEM</span>
          <textarea v-model="form.publicKey" rows="5" placeholder="-----BEGIN PUBLIC KEY-----" required></textarea>
        </label>
        <label>
          <span>Ed25519 私钥 PEM</span>
          <textarea v-model="form.privateKey" rows="7" placeholder="-----BEGIN PRIVATE KEY-----" required></textarea>
        </label>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <div class="form-actions">
          <button type="button" class="btn btn-secondary" @click="editing = false">取消</button>
          <button type="button" class="btn btn-secondary" @click="checkKeyPair" :disabled="saving">验证密钥对</button>
          <button type="button" class="btn btn-secondary" @click="generate" :disabled="saving">生成</button>
          <button class="btn btn-primary" type="submit" :disabled="saving">{{ saving ? '保存中…' : '保存' }}</button>
        </div>
      </form>

      <div v-else class="form-card intro-card">
        <h2>授权等级</h2>
        <p>支持按产品配置多个能力等级，例如 pro、enterprise。每个等级使用独立 Ed25519 私钥签发 JWT，客户端只需烧入对应公钥。</p>
        <div class="intro-row">
          <span>单码可用次数</span>
          <strong>由产品上架页的「单个激活码可用次数」控制</strong>
        </div>
        <button class="btn btn-primary" type="button" @click="openCreate">新增授权等级</button>
      </div>

      <div class="table-card">
        <table>
          <thead>
            <tr>
              <th>标识</th>
              <th>名称</th>
              <th>能力</th>
              <th>有效期</th>
              <th>状态</th>
              <th>公钥</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="levels.length === 0">
              <td colspan="7" class="empty">尚未配置授权等级，请先新增或生成密钥</td>
            </tr>
            <tr v-for="level in levels" :key="level.id">
              <td class="mono">{{ level.name }}</td>
              <td>{{ level.label || level.name }}</td>
              <td>{{ (level.features || []).join(', ') || '—' }}</td>
              <td>{{ (level.tokenTtlDays ?? 30) + ' 天' }}</td>
              <td><span class="tag" :class="level.enabled ? 'on' : 'off'">{{ level.enabled ? '启用' : '停用' }}</span></td>
              <td class="key-cell"><code>{{ level.publicKey }}</code></td>
              <td class="ops">
                <button type="button" @click="openEdit(level)">编辑</button>
                <button type="button" class="danger" @click="removeLevel(level)">删除</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div class="activation-section">
      <div class="section-head">
        <h2>设备绑定</h2>
        <button class="btn btn-secondary" :disabled="syncSaving" @click="doSyncLimit">
          {{ syncSaving ? '同步中…' : '批量同步全部激活码设备数' }}
        </button>
      </div>
      <form class="activation-search" @submit.prevent="searchActivations">
        <input v-model="activationCode" placeholder="输入激活码查询已绑定设备，留空显示最近激活" />
        <button class="btn btn-primary" type="submit" :disabled="activationLoading || recentLoading">{{ activationLoading ? '查询中…' : '查询' }}</button>
      </form>

      <div v-if="cdkInfo" class="cdk-meta">
        <span>等级：{{ cdkInfo.licenseLevel }}</span>
        <span>已用：{{ cdkInfo.used }} / {{ cdkInfo.maxUses }}</span>
        <span>状态：{{ cdkInfo.revoked ? '已作废' : cdkInfo.orderStatus }}</span>
        <span v-if="!cdkInfo.revoked" class="cdk-limit-edit">
          <input v-model.number="limitDraft" class="limit-input" type="number" min="1" max="100" />
          <button class="btn btn-secondary" :disabled="limitSaving" @click="doUpdateLimit">调整设备数</button>
        </span>
      </div>

      <div v-else class="recent-toolbar">
        <span class="recent-title">最近激活（按时间倒序，最多 100 条）</span>
        <label class="page-size">
          每页
          <select v-model="pageSize" @change="page = 1">
            <option :value="10">10 条</option>
            <option :value="20">20 条</option>
            <option :value="50">50 条</option>
            <option :value="100">100 条</option>
          </select>
        </label>
      </div>

      <div class="table-card">
        <table>
          <thead>
            <tr>
              <th>激活码</th>
              <th>设备 ID</th>
              <th>激活时间</th>
              <th>最近在线</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="cdkInfo && activations.length === 0">
              <td colspan="5" class="empty">该激活码尚未绑定设备</td>
            </tr>
            <tr v-else-if="!cdkInfo && currentActivations.length === 0">
              <td colspan="5" class="empty">{{ recentLoading ? '加载中…' : '暂无激活记录' }}</td>
            </tr>
            <tr v-for="item in currentActivations" :key="item.id">
              <td class="mono">{{ item.code }}</td>
              <td class="mono device">{{ item.deviceId }}</td>
              <td>{{ fmtTime(item.activatedAt) }}</td>
              <td>{{ fmtTime(item.lastSeenAt) }}</td>
              <td class="ops"><button type="button" class="danger" @click="doUnbind(item)">解绑</button></td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="!cdkInfo && totalPages > 1" class="pager">
        <button type="button" class="btn btn-secondary" :disabled="page <= 1" @click="page--">上一页</button>
        <span class="pager-info">第 {{ page }} / {{ totalPages }} 页 · 共 {{ recentActivations.length }} 条</span>
        <button type="button" class="btn btn-secondary" :disabled="page >= totalPages" @click="page++">下一页</button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.page-head h1 {
  font-size: 28px;
  font-weight: 700;
}

.page-sub {
  color: var(--text-secondary);
  font-size: 14px;
  margin-top: 4px;
}

.head-select {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 14px;
  color: var(--text-secondary);
  margin-right: 10%;
}

.head-select select {
  height: 40px;
  padding: 0 12px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  background: var(--bg-primary);
  font-family: inherit;
  font-size: 14px;
}

.notice {
  margin: 16px 0;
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

.field-hint {
  display: block;
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-secondary);
}

.layout {
  display: grid;
  grid-template-columns: minmax(320px, 440px) 1fr;
  gap: 24px;
  align-items: start;
  margin-top: 24px;
}

@media (max-width: 1000px) {
  .layout {
    grid-template-columns: 1fr;
  }
}

.form-card,
.table-card {
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  padding: 24px;
}

.form-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.form-card h2,
.activation-section h2 {
  font-size: 18px;
}

.intro-card p {
  font-size: 14px;
  color: var(--text-secondary);
}

.intro-row {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 13px;
  color: var(--text-secondary);
  background: var(--bg-alt);
  border-radius: var(--radius-field);
  padding: 12px;
}

.intro-row strong {
  color: var(--text-primary);
  font-size: 14px;
}

.grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}

label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  color: var(--text-secondary);
}

input,
select,
textarea {
  padding: 10px 14px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  font-family: inherit;
  font-size: 14px;
  background: var(--bg-primary);
  color: var(--text-primary);
}

textarea {
  resize: vertical;
  font-family: var(--font-mono);
  font-size: 12px;
}

input:focus,
select:focus,
textarea:focus {
  outline: none;
  border-color: var(--accent);
}

.check {
  flex-direction: row;
  align-items: center;
  gap: 8px;
  font-size: 14px;
}

.form-error {
  font-size: 14px;
  color: var(--danger);
}

.form-actions {
  display: flex;
  gap: 10px;
  justify-content: flex-end;
  flex-wrap: wrap;
}

.form-actions .btn {
  height: 40px;
  padding: 0 20px;
  font-size: 13px;
}

.form-actions .btn:disabled {
  opacity: 0.6;
}

.table-card {
  overflow-x: auto;
  padding: 0;
}

table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  min-width: 720px;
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
  vertical-align: top;
}

tr:last-child td {
  border-bottom: none;
}

.mono {
  font-family: var(--font-mono);
  font-size: 12px;
}

.device {
  word-break: break-all;
  max-width: 260px;
}

.key-cell code {
  display: block;
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--font-mono);
  font-size: 11px;
  color: var(--text-secondary);
}

.tag {
  display: inline-block;
  padding: 2px 10px;
  border-radius: 980px;
  font-size: 12px;
}

.tag.on {
  background: rgba(36, 138, 61, 0.12);
  color: var(--success);
}

.tag.off {
  background: var(--bg-alt);
  color: var(--text-secondary);
}

.ops {
  white-space: nowrap;
}

.ops button {
  all: unset;
  cursor: pointer;
  color: var(--accent);
  font-size: 13px;
  margin-right: 10px;
}

.ops button:hover {
  text-decoration: underline;
}

.ops button.danger {
  color: var(--danger);
}

.empty {
  text-align: center;
  color: var(--text-secondary);
  padding: 40px;
}

.activation-section {
  margin-top: 32px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.activation-search {
  display: flex;
  gap: 12px;
}

.activation-search input {
  width: min(420px, 100%);
  font-family: var(--font-mono);
}

.activation-search .btn {
  height: 40px;
  padding: 0 24px;
  font-size: 14px;
}

.cdk-meta {
  display: flex;
  gap: 20px;
  flex-wrap: wrap;
  align-items: center;
  font-size: 13px;
  color: var(--text-secondary);
}

.section-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.cdk-limit-edit {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.limit-input {
  width: 64px;
  padding: 4px 8px;
}

.recent-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.recent-title {
  font-size: 13px;
  color: var(--text-secondary);
}

.page-size {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  color: var(--text-secondary);
}

.page-size select {
  height: 34px;
  padding: 0 8px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  background: var(--bg-primary);
  font-family: inherit;
  font-size: 13px;
}

.pager {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 12px;
}

.pager .btn {
  height: 34px;
  padding: 0 16px;
  font-size: 13px;
}

.pager .btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.pager-info {
  font-size: 13px;
  color: var(--text-secondary);
}
</style>
