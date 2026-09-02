<script setup>
import { onMounted, reactive, ref } from 'vue'
import { listApps, createApp, updateApp, uploadImage, deleteApp, generateAnalyticsToken, syncCdkMaxDevices } from '../../api/admin'

const apps = ref([])
const notice = ref('')
const noticeKind = ref('ok')

// 埋点 token 弹窗：生成后展示，供复制到客户端配置
const tokenDialog = ref(false)
const tokenApp = ref('')
const tokenValue = ref('')
const tokenGenerating = ref(false)

// 重新生成确认弹窗：已有 token 时先确认，防误触
const tokenConfirmDialog = ref(false)
const tokenConfirmApp = ref(null)

const emptyForm = () => ({
  slug: '',
  name: '',
  category: '效率工具',
  tagline: '',
  description: '',
  price: 0,
  accent: '#0071E3',
  coverImageUrl: '',
  onSale: true,
  activationLimit: 3,
  features: []
})

const editing = ref(false) // false = 列表模式，true = 表单模式
const isCreate = ref(true)
const form = reactive(emptyForm())
const saving = ref(false)
const formError = ref('')

async function load() {
  try {
    apps.value = await listApps()
  } catch (e) {
    show(e.message ?? '加载失败', 'err')
  }
}

function show(text, kind = 'ok') {
  notice.value = text
  noticeKind.value = kind
  if (kind === 'ok') setTimeout(() => (notice.value = ''), 4000)
}

function openCreate() {
  Object.assign(form, emptyForm())
  isCreate.value = true
  editing.value = true
  formError.value = ''
}

function openEdit(app) {
  Object.assign(form, { ...app, features: app.features.map((f) => ({ ...f })) })
  isCreate.value = false
  editing.value = true
  formError.value = ''
}

function addFeature() {
  form.features.push({ title: '', text: '', imageUrl: '' })
}

function removeFeature(i) {
  form.features.splice(i, 1)
}

// 封面与功能点配图：选中文件即上传拿 URL，保存时只提交 URL
const IMAGE_ACCEPT = 'image/png,image/jpeg,image/webp,image/gif'
const coverUploading = ref(false)
const featureUploading = ref(-1)

// 封面与功能点配图共用：选中文件即上传拿 URL，保存时只提交 URL；
// assign 回填地址，onSettle 控制各自的"上传中"状态
async function uploadAsset(e, assign, failMsg, onSettle) {
  const file = e.target.files?.[0]
  e.target.value = ''
  if (!file) return
  onSettle(true)
  try {
    const { url } = await uploadImage(file)
    assign(url)
  } catch (err) {
    show(err.message ?? failMsg, 'err')
  } finally {
    onSettle(false)
  }
}

const pickCover = (e) => uploadAsset(e, (url) => (form.coverImageUrl = url), '封面上传失败', (v) => (coverUploading.value = v))

const pickFeatureImage = (i, e) =>
  uploadAsset(e, (url) => (form.features[i].imageUrl = url), '配图上传失败', (v) => (featureUploading.value = v ? i : -1))

// 批量将本产品全部未作废激活码的设备数同步为表单当前值（显式操作，非自动联动）
const syncingLimit = ref(false)
async function doSyncLimit() {
  const max = Number(form.activationLimit)
  if (!Number.isInteger(max) || max < 1 || max > 100) {
    show('设备数应为 1-100 的整数', 'err')
    return
  }
  if (!window.confirm(`确定将「${form.name}」下全部未作废激活码的可用设备数同步为 ${max} 台？此操作影响所有已发激活码。`)) return
  syncingLimit.value = true
  try {
    const data = await syncCdkMaxDevices(form.slug, max)
    show(`已同步 ${data.updated} 张激活码为 ${data.maxDevices} 台设备`)
  } catch (e) {
    show(e.message ?? '同步失败', 'err')
  } finally {
    syncingLimit.value = false
  }
}

async function submit() {
  formError.value = ''
  saving.value = true
  try {
    const payload = { ...form, price: Number(form.price), features: form.features.filter((f) => f.title.trim()) }
    if (isCreate.value) {
      await createApp(payload)
      show(`已上架：${form.name}`)
    } else {
      await updateApp(form.slug, payload)
      show(`已保存：${form.name}`)
    }
    editing.value = false
    load()
  } catch (e) {
    formError.value = e.message ?? '保存失败'
  } finally {
    saving.value = false
  }
}

async function toggleSale(app) {
  try {
    await updateApp(app.slug, { ...app, onSale: !app.onSale })
    show(app.onSale ? `已下架：${app.name}` : `已上架：${app.name}`)
    load()
  } catch (e) {
    show(e.message ?? '操作失败', 'err')
  }
}

const deleting = ref(false)

async function removeApp(app) {
  if (!window.confirm(`删除产品 ${app.name}（${app.slug}）？仅从未有过订单的产品可删除，删除后不可恢复。`)) return
  deleting.value = true
  try {
    await deleteApp(app.slug)
    show(`已删除：${app.name}`)
    load()
  } catch (e) {
    show(e.message ?? '删除失败', 'err')
  } finally {
    deleting.value = false
  }
}

// 无 token 首次生成直接执行；已有 token 须在确认弹窗里手动点"重新生成"
function openTokenFlow(app) {
  if (!app.analyticsToken) {
    doGenerateToken(app)
    return
  }
  tokenConfirmApp.value = app
  tokenConfirmDialog.value = true
}

// 生成/重置埋点 token：重置后客户端必须带新 token 上报，旧 token 立即失效
async function doGenerateToken(app) {
  tokenConfirmDialog.value = false
  tokenGenerating.value = true
  tokenApp.value = app.name
  try {
    const { analyticsToken } = await generateAnalyticsToken(app.slug)
    tokenValue.value = analyticsToken
    const target = apps.value.find((a) => a.slug === app.slug)
    if (target) target.analyticsToken = analyticsToken
    tokenDialog.value = true
    show(`已生成 ${app.name} 的埋点上报 token`)
  } catch (e) {
    show(e.message ?? '生成失败', 'err')
  } finally {
    tokenGenerating.value = false
  }
}

function copyToken() {
  navigator.clipboard?.writeText(tokenValue.value).catch(() => {})
  show('token 已复制，请配置到客户端')
}

onMounted(load)
</script>

<template>
  <section class="page">
    <header class="page-head">
      <div>
        <h1>产品上架</h1>
        <p class="page-sub">编辑商店展示内容；下架后前台不可见、不可购买</p>
      </div>
      <button v-if="!editing" class="btn btn-primary head-btn" type="button" @click="openCreate">新增产品</button>
    </header>

    <p v-if="notice" class="notice" :class="noticeKind" role="status">{{ notice }}</p>

    <!-- 列表模式 -->
    <div v-if="!editing" class="table-card">
      <table>
        <thead>
          <tr>
            <th>标识</th>
            <th>名称</th>
            <th>分类</th>
            <th>价格</th>
            <th>激活上限</th>
            <th>状态</th>
            <th>操作</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="app in apps" :key="app.slug">
            <td class="mono">{{ app.slug }}</td>
            <td>
              <span class="dot" :style="{ background: app.accent }"></span>{{ app.name }}
            </td>
            <td>{{ app.category }}</td>
            <td>{{ app.price === 0 ? '免费' : `¥${app.price}` }}</td>
            <td>{{ app.activationLimit }}</td>
            <td>
              <span class="tag" :class="app.onSale ? 'on' : 'off'">{{ app.onSale ? '在售' : '已下架' }}</span>
            </td>
            <td class="ops">
              <button type="button" @click="openEdit(app)">编辑</button>
              <button type="button" @click="toggleSale(app)">{{ app.onSale ? '下架' : '上架' }}</button>
              <button type="button" :disabled="tokenGenerating" @click="openTokenFlow(app)">埋点 Token</button>
              <button type="button" class="danger" :disabled="deleting" @click="removeApp(app)">删除</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 重新生成确认弹窗：已有 token 时点击按钮先进入此弹窗 -->
    <div v-if="tokenConfirmDialog && tokenConfirmApp" class="dialog-mask" @click.self="tokenConfirmDialog = false">
      <div class="dialog">
        <h3>重新生成埋点 Token · {{ tokenConfirmApp.name }}</h3>
        <p class="dialog-hint">
          该产品已配置埋点上报 token。重新生成后<b class="dialog-warn">旧 token 将立即失效</b>，
          仍在使用旧 token 的客户端埋点上报会返回 401，必须更新客户端配置后才能恢复上报。
        </p>
        <div class="dialog-actions">
          <button type="button" class="btn btn-secondary" @click="tokenConfirmDialog = false">取消</button>
          <button type="button" class="btn danger-btn" :disabled="tokenGenerating" @click="doGenerateToken(tokenConfirmApp)">
            {{ tokenGenerating ? '生成中…' : '重新生成' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 埋点 token 弹窗 -->
    <div v-if="tokenDialog" class="dialog-mask" @click.self="tokenDialog = false">
      <div class="dialog">
        <h3>埋点上报 Token · {{ tokenApp }}</h3>
        <p class="dialog-hint">
          生成后该产品的客户端上报必须携带 <code>Authorization: Bearer &lt;token&gt;</code>，否则返回 401；
          旧 token 立即失效。请复制到客户端配置文件（如 Tauri 应用的 <code>tauri.conf.json</code>）。
        </p>
        <div class="token-row">
          <code class="token-value">{{ tokenValue }}</code>
          <button type="button" class="btn btn-secondary" @click="copyToken">复制</button>
        </div>
        <div class="dialog-actions">
          <button type="button" class="btn btn-primary" @click="tokenDialog = false">完成</button>
        </div>
      </div>
    </div>

    <!-- 表单模式：仅在新增/编辑时显示（与列表模式互斥） -->
    <form v-if="editing" class="form-card" @submit.prevent="submit">
      <h2>{{ isCreate ? '新增产品' : `编辑 · ${form.name}` }}</h2>
      <div class="grid">
        <label>
          <span>标识（slug，创建后不可改）</span>
          <input v-model="form.slug" :disabled="!isCreate" placeholder="如 sujiya" required />
        </label>
        <label>
          <span>名称</span>
          <input v-model="form.name" placeholder="如 速记鸭" required />
        </label>
        <label>
          <span>分类</span>
          <input v-model="form.category" placeholder="如 效率工具" />
        </label>
        <label>
          <span>价格（元，0 为免费）</span>
          <input v-model.number="form.price" type="number" min="0" step="0.01" required />
        </label>
        <label>
          <span>主题色</span>
          <input v-model="form.accent" type="color" class="color-input" />
        </label>
        <label class="check">
          <input v-model="form.onSale" type="checkbox" />
          <span>立即上架</span>
        </label>
        <div class="limit-row">
          <label>
            <span>单个激活码可用次数</span>
            <input v-model.number="form.activationLimit" type="number" min="1" max="100" required />
          </label>
          <button
            v-if="!isCreate"
            type="button"
            class="btn btn-sync"
            :disabled="syncingLimit"
            @click="doSyncLimit"
          >
            {{ syncingLimit ? '同步中…' : '全局同步' }}
          </button>
        </div>
      </div>
      <label class="full">
        <span>一句话标语</span>
        <input v-model="form.tagline" placeholder="出现在卡片上的短句" />
      </label>
      <label class="full">
        <span>详细描述</span>
        <textarea v-model="form.description" rows="3" placeholder="详情页开头的完整描述"></textarea>
      </label>
      <p class="hint download-hint">
        「免费下载」按钮自动指向最新 stable（Windows）版本安装包，随版本发布自动更新，无需在此配置。
      </p>

      <div class="cover-block">
        <div class="features-head">
          <h3>封面图（可选）</h3>
        </div>
        <div class="cover-row">
          <div class="cover-preview">
            <img v-if="form.coverImageUrl" :src="form.coverImageUrl" alt="封面预览" />
            <span v-else class="cover-empty">未上传封面，前台将显示自动生成的示意窗口</span>
          </div>
          <div class="cover-actions">
            <label class="link-btn as-btn" :class="{ disabled: coverUploading }">
              <input type="file" :accept="IMAGE_ACCEPT" hidden @change="pickCover" />
              {{ coverUploading ? '上传中…' : form.coverImageUrl ? '更换封面' : '上传封面' }}
            </label>
            <button
              v-if="form.coverImageUrl"
              type="button"
              class="link-btn danger"
              @click="form.coverImageUrl = ''"
            >
              移除封面
            </button>
            <p class="hint">建议 16:10 比例；PNG / JPEG / WebP / GIF，不超过 5MB</p>
          </div>
        </div>
      </div>

      <div class="features-block">
        <div class="features-head">
          <h3>功能点</h3>
          <button type="button" class="link-btn" @click="addFeature">添加功能点</button>
        </div>
        <div v-for="(f, i) in form.features" :key="i" class="feature-row">
          <div class="feature-main">
            <input v-model="f.title" placeholder="功能标题" />
            <input v-model="f.text" placeholder="功能描述" />
            <button type="button" class="link-btn danger" @click="removeFeature(i)">删除</button>
          </div>
          <div class="feature-image">
            <img v-if="f.imageUrl" :src="f.imageUrl" class="thumb" alt="功能配图预览" />
            <label class="link-btn as-btn" :class="{ disabled: featureUploading === i }">
              <input type="file" :accept="IMAGE_ACCEPT" hidden @change="pickFeatureImage(i, $event)" />
              {{ featureUploading === i ? '上传中…' : f.imageUrl ? '更换配图' : '上传配图' }}
            </label>
            <button v-if="f.imageUrl" type="button" class="link-btn danger" @click="f.imageUrl = ''">
              清除配图
            </button>
            <span v-else class="hint">配图后详情页该功能分区以图文两栏展示</span>
          </div>
        </div>
        <p v-if="form.features.length === 0" class="hint">尚未添加功能点</p>
      </div>

      <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
      <div class="form-actions">
        <button type="button" class="btn btn-secondary" @click="editing = false">取消</button>
        <button class="btn btn-primary" type="submit" :disabled="saving">
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </div>
    </form>
  </section>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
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

.head-btn {
  height: 40px;
  padding: 0 24px;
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

.table-card {
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  overflow-x: auto;
  margin-top: 24px;
}

table {
  width: 100%;
  border-collapse: collapse;
  font-size: 14px;
}

th {
  text-align: left;
  padding: 14px 16px;
  color: var(--text-secondary);
  font-weight: 500;
  border-bottom: 1px solid #e8e8ed;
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

.dot {
  display: inline-block;
  width: 10px;
  height: 10px;
  border-radius: 50%;
  margin-right: 8px;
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

.ops button:disabled {
  opacity: 0.6;
  cursor: default;
}

.form-card {
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  padding: 32px;
  display: flex;
  flex-direction: column;
  gap: 16px;
  max-width: 760px;
  margin-top: 24px;
}

.form-card h2 {
  font-size: 20px;
  margin-bottom: 8px;
}

.grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
}

@media (max-width: 720px) {
  .grid {
    grid-template-columns: 1fr;
  }

  .limit-row {
    grid-template-columns: 1fr;
  }

  .limit-row .btn-sync {
    grid-column: 1;
  }
}

label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  color: var(--text-secondary);
}

label.full {
  width: 100%;
}

input,
textarea {
  padding: 10px 14px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  font-family: inherit;
  font-size: 14px;
  color: var(--text-primary);
}

input:focus,
textarea:focus {
  outline: none;
  border-color: var(--accent);
}

.color-input {
  height: 40px;
  padding: 4px;
}

.check {
  flex-direction: row;
  align-items: center;
  gap: 8px;
  font-size: 14px;
  padding-top: 22px;
}

/* 全局 input 的 padding 会把勾选图形从列左缘顶进一截，收敛为紧凑原生勾选框 */
.check input[type='checkbox'] {
  width: 18px;
  height: 18px;
  padding: 0;
  margin: 0;
  flex-shrink: 0;
}

.features-block {
  border-top: 1px solid #f0f0f2;
  padding-top: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.features-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.features-head h3 {
  font-size: 16px;
}

.cover-block {
  border-top: 1px solid #f0f0f2;
  padding-top: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.cover-row {
  display: flex;
  gap: 20px;
  align-items: flex-start;
}

.cover-preview {
  width: 240px;
  aspect-ratio: 16 / 10;
  border: 1px dashed #d2d2d7;
  border-radius: var(--radius-field);
  overflow: hidden;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  background: var(--bg-alt);
}

.cover-preview img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.cover-empty {
  font-size: 12px;
  color: var(--text-secondary);
  text-align: center;
  line-height: 1.6;
  padding: 0 16px;
}

.cover-actions {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: flex-start;
}

.cover-actions .hint {
  margin: 0;
}

.feature-row {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 12px;
  border: 1px solid #f0f0f2;
  border-radius: var(--radius-field);
}

.feature-main {
  display: flex;
  gap: 8px;
}

.feature-main input:first-child {
  width: 200px;
  flex-shrink: 0;
}

.feature-main input:nth-child(2) {
  flex: 1;
}

.feature-image {
  display: flex;
  gap: 12px;
  align-items: center;
}

.feature-image .thumb {
  width: 96px;
  aspect-ratio: 16 / 10;
  object-fit: cover;
  border-radius: 6px;
  border: 1px solid #e8e8ed;
}

.link-btn.as-btn.disabled {
  opacity: 0.6;
  pointer-events: none;
}

.link-btn {
  all: unset;
  cursor: pointer;
  color: var(--accent);
  font-size: 14px;
}

.limit-row {
  grid-column: 1 / -1;
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 16px;
  align-items: end;
}

.limit-row .btn-sync {
  grid-column: 2;
  justify-self: start;
}

/* Apple 风格橙：全局运营动作，与主操作蓝区分 */
.btn-sync {
  height: 40px;
  padding: 0 20px;
  font-size: 14px;
  background: #ff9500;
  color: #fff;
}

.btn-sync:hover {
  background: #e68600;
  transform: translateY(-1px);
}

.btn-sync:disabled {
  opacity: 0.6;
  cursor: default;
}

.link-btn:hover {
  text-decoration: underline;
}

.link-btn.danger {
  color: var(--danger);
  flex-shrink: 0;
  align-self: center;
}

.hint {
  font-size: 13px;
  color: var(--text-secondary);
}

.download-hint {
  margin-top: 12px;
}

.form-error {
  font-size: 14px;
  color: var(--danger);
}

.form-actions {
  display: flex;
  gap: 12px;
  justify-content: flex-end;
  padding-top: 8px;
}

.form-actions .btn {
  height: 40px;
  padding: 0 28px;
  font-size: 14px;
}

.form-actions .btn:disabled {
  opacity: 0.6;
}

/* 埋点 token 弹窗 */
.dialog-mask {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.4);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 100;
}

.dialog {
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  padding: 28px;
  max-width: 560px;
  width: calc(100vw - 48px);
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.dialog h3 {
  font-size: 18px;
}

.dialog-hint {
  font-size: 13px;
  color: var(--text-secondary);
  line-height: 1.6;
}

.dialog-hint code {
  font-family: var(--font-mono);
  font-size: 12px;
  background: var(--bg-alt);
  padding: 1px 6px;
  border-radius: 4px;
}

.token-row {
  display: flex;
  gap: 10px;
  align-items: center;
}

.token-value {
  flex: 1;
  font-family: var(--font-mono);
  font-size: 13px;
  word-break: break-all;
  background: var(--bg-alt);
  border: 1px solid #e8e8ed;
  border-radius: var(--radius-field);
  padding: 10px 12px;
}

.dialog-actions {
  display: flex;
  justify-content: flex-end;
  gap: 12px;
}

.dialog-actions .btn,
.token-row .btn {
  height: 38px;
  padding: 0 24px;
  font-size: 14px;
}

.dialog-warn {
  color: var(--danger);
  font-weight: 600;
}

.danger-btn {
  background: var(--danger);
  color: #fff;
  border: none;
}

.danger-btn:hover {
  opacity: 0.9;
}

.danger-btn:disabled {
  opacity: 0.6;
}
</style>
