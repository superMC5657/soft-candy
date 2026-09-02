<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useAppSlugParam } from '../../composables/useAppSlugParam'
import { useParamSync } from '../../composables/useParamSync'
import { listApps, listVersions, publishVersion, deleteVersion, uploadBinary } from '../../api/admin'

const apps = ref([])
const { slug, resolveSlug } = useAppSlugParam()
const versions = ref([])
const notice = ref('')
const noticeKind = ref('ok')

const platform = useParamSync('platform', 'windows', {
  storageKey: 'soft_candy_version_platform',
  validator: (v) => ['windows', 'macos', 'linux'].includes(v)
})
const channel = useParamSync('channel', 'stable', {
  storageKey: 'soft_candy_version_channel',
  validator: (v) => ['stable', 'beta'].includes(v)
})
const sourceType = useParamSync('sourceType', 'oss_cdn', {
  storageKey: 'soft_candy_version_source_type',
  validator: (v) => ['oss_cdn', 'github'].includes(v)
})

const form = reactive({
  version: '',
  platform,
  channel,
  sourceType,
  downloadUrl: '',
  notes: '',
  forceUpdate: false
})
const saving = ref(false)
const uploadingBinary = ref(false)
const formError = ref('')

async function loadApps() {
  try {
    apps.value = await listApps()
    slug.value = resolveSlug(apps.value)
  } catch (e) {
    show(e.message ?? '加载失败', 'err')
  }
}

async function loadVersions() {
  if (!slug.value) return
  try {
    versions.value = await listVersions(slug.value)
  } catch (e) {
    show(e.message ?? '加载失败', 'err')
  }
}

function show(text, kind = 'ok') {
  notice.value = text
  noticeKind.value = kind
  if (kind === 'ok') setTimeout(() => (notice.value = ''), 4000)
}

async function submit() {
  formError.value = ''
  saving.value = true
  try {
    await publishVersion(slug.value, { ...form })
    show(`已发布 ${form.version}`)
    form.version = ''
    form.downloadUrl = ''
    form.notes = ''
    form.forceUpdate = false
    loadVersions()
  } catch (e) {
    formError.value = e.message ?? '发布失败'
  } finally {
    saving.value = false
  }
}

function fmtTime(iso) {
  return iso ? new Date(iso).toLocaleString('zh-CN', { hour12: false }) : '—'
}

function sourceLabel(sourceType) {
  return sourceType === 'github' ? 'GitHub' : 'OSS+CDN'
}

async function uploadInstaller(event) {
  const file = event.target.files?.[0]
  if (!file) return
  uploadingBinary.value = true
  formError.value = ''
  try {
    const data = await uploadBinary(file)
    form.downloadUrl = data.url
    form.sourceType = 'oss_cdn'
    show(`已上传安装包：${file.name}`)
  } catch (e) {
    formError.value = e.message ?? '上传失败'
  } finally {
    uploadingBinary.value = false
    event.target.value = ''
  }
}

const deleting = ref(false)

async function removeVersion(v) {
  if (!window.confirm(`删除版本 ${v.version}（${v.channel}）？删除后客户端将无法再获取该版本更新，此操作不可撤销。`)) return
  deleting.value = true
  try {
    await deleteVersion(slug.value, v.platform || 'windows', v.channel || 'stable', v.version)
    show(`已删除版本 ${v.version}`)
    loadVersions()
  } catch (e) {
    show(e.message ?? '删除失败', 'err')
  } finally {
    deleting.value = false
  }
}

watch(slug, loadVersions)
onMounted(() => {
  loadApps().then(loadVersions)
})
</script>

<template>
  <section class="page">
    <header class="page-head">
      <h1>版本发布</h1>
      <p class="page-sub">发布后客户端即可通过检查更新接口获取最新版本</p>
    </header>

    <p v-if="notice" class="notice" :class="noticeKind" role="status">{{ notice }}</p>

    <div class="layout">
      <form class="form-card" @submit.prevent="submit">
        <h2>发布新版本</h2>
        <label>
          <span>产品</span>
          <select v-model="slug">
            <option v-for="app in apps" :key="app.slug" :value="app.slug">{{ app.name }}（{{ app.slug }}）</option>
          </select>
        </label>
        <div class="grid">
          <label>
            <span>版本号</span>
            <input v-model="form.version" placeholder="如 1.2.10" required />
          </label>
          <label>
            <span>平台</span>
            <select v-model="form.platform">
              <option value="windows">Windows</option>
            </select>
          </label>
          <label>
            <span>通道</span>
            <select v-model="form.channel">
              <option value="stable">stable（正式）</option>
              <option value="beta">beta（测试）</option>
            </select>
          </label>
        </div>
        <label>
          <span>下载源</span>
          <select v-model="form.sourceType">
            <option value="oss_cdn">OSS + CDN</option>
            <option value="github">GitHub Release</option>
          </select>
        </label>
        <label>
          <span>安装包下载地址</span>
          <input
            v-model="form.downloadUrl"
            :placeholder="form.sourceType === 'github' ? 'https://github.com/…/releases/download/…' : 'https://cdn…/setup.exe'"
            required
          />
        </label>
        <label v-if="form.sourceType !== 'github'">
          <span>上传安装包</span>
          <div class="upload-row">
            <input
              type="file"
              accept=".exe,.zip,application/octet-stream"
              :disabled="uploadingBinary"
              @change="uploadInstaller"
            />
            <span v-if="uploadingBinary" class="upload-hint">上传中…</span>
          </div>
        </label>
        <label>
          <span>更新说明</span>
          <textarea v-model="form.notes" rows="3" placeholder="本次更新内容（可选）"></textarea>
        </label>
        <label class="check">
          <input v-model="form.forceUpdate" type="checkbox" />
          <span>强制更新（客户端必须升级）</span>
        </label>
        <p v-if="formError" class="form-error" role="alert">{{ formError }}</p>
        <button class="btn btn-primary submit-btn" type="submit" :disabled="saving">
          {{ saving ? '发布中…' : '发布' }}
        </button>
      </form>

      <div class="table-card">
        <table>
          <thead>
            <tr>
              <th>版本</th>
              <th>通道</th>
              <th>强制</th>
              <th>下载源</th>
              <th>下载地址</th>
              <th>发布时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="versions.length === 0">
              <td colspan="7" class="empty">尚未发布任何版本</td>
            </tr>
            <tr v-for="v in versions" :key="v.version + v.channel">
              <td class="mono">{{ v.version }}</td>
              <td>{{ v.channel }}</td>
              <td>{{ v.forceUpdate ? '是' : '否' }}</td>
              <td>{{ sourceLabel(v.sourceType) }}</td>
              <td class="url"><a :href="v.downloadUrl" target="_blank" rel="noopener">下载</a></td>
              <td>{{ fmtTime(v.publishedAt) }}</td>
              <td class="ops">
                <button type="button" class="danger" :disabled="deleting" @click="removeVersion(v)">删除</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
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

.layout {
  display: grid;
  grid-template-columns: minmax(320px, 420px) 1fr;
  gap: 24px;
  align-items: start;
  margin-top: 24px;
}

@media (max-width: 960px) {
  .layout {
    grid-template-columns: 1fr;
  }
}

.form-card {
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  padding: 28px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.form-card h2 {
  font-size: 18px;
}

.grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
}

.grid label {
  min-width: 0;
}

label {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
  color: var(--text-secondary);
}

input:not([type='checkbox']),
select,
textarea {
  width: 100%;
  min-width: 0;
  padding: 10px 14px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  font-family: inherit;
  font-size: 14px;
  background: var(--bg-primary);
  color: var(--text-primary);
}

@media (max-width: 720px) {
  .grid {
    grid-template-columns: 1fr;
  }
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

.upload-row {
  display: flex;
  align-items: center;
  gap: 12px;
}

.upload-hint {
  font-size: 13px;
  color: var(--text-secondary);
}

.form-error {
  font-size: 14px;
  color: var(--danger);
}

.submit-btn {
  height: 40px;
  font-size: 14px;
  align-self: flex-start;
  padding: 0 32px;
}

.submit-btn:disabled {
  opacity: 0.6;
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

.ops button {
  all: unset;
  cursor: pointer;
  color: var(--accent);
  font-size: 14px;
}

.ops button.danger {
  color: var(--danger);
}

.ops button.danger:hover {
  text-decoration: underline;
}

.ops button:disabled {
  opacity: 0.6;
  cursor: default;
}

.empty {
  text-align: center;
  color: var(--text-secondary);
  padding: 40px;
}
</style>
