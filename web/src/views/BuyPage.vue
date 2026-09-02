<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { fetchAppBySlug } from '../api/products'
import { createOrder } from '../api/orders'

const route = useRoute()
const router = useRouter()

const product = ref(null)
const loaded = ref(false)
const email = ref('')
const level = ref('')
const agreed = ref(false)
const submitting = ref(false)
const error = ref('')

const emailValid = computed(() => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email.value))
const levelOptions = computed(() => product.value?.licenseLevels ?? [])
const levelDescription = computed(
  () => levelOptions.value.find((l) => l.name === level.value)?.description ?? ''
)
// 无可购等级（该产品尚未配置/全部停用）时不可下单——服务端不再有默认等级兜底
const levelValid = computed(() => levelOptions.value.length > 0 && level.value !== '')
const canSubmit = computed(
  () => (product.value?.price ?? 0) > 0 && emailValid.value && levelValid.value && agreed.value && !submitting.value
)

watch(level, (val) => {
  if (val) {
    try {
      localStorage.setItem(`soft_candy_level_${route.params.slug}`, val)
    } catch (_) {}
  }
  const query = { ...route.query }
  if (val && levelOptions.value[0]?.name !== val) query.level = val
  else delete query.level
  router.replace({ query })
})

const load = async () => {
  loaded.value = false
  product.value = await fetchAppBySlug(route.params.slug)
  const queryLevel = typeof route.query.level === 'string' ? route.query.level : ''
  let storedLevel = ''
  try {
    storedLevel = localStorage.getItem(`soft_candy_level_${route.params.slug}`) || ''
  } catch (_) {}
  const candidate = queryLevel || storedLevel
  if (candidate && levelOptions.value.some((l) => l.name === candidate)) {
    level.value = candidate
  } else {
    level.value = levelOptions.value[0]?.name ?? ''
  }
  loaded.value = true
}

onMounted(load)
watch(() => route.params.slug, load)

const submit = async () => {
  if (!canSubmit.value) return
  submitting.value = true
  error.value = ''
  try {
    // 契约：POST /api/v1/orders → { orderNo, payUrl }，随后跳转收银台
    const { payUrl } = await createOrder({
      appSlug: product.value.slug,
      email: email.value,
      level: level.value
    })
    window.location.href = payUrl
  } catch (e) {
    error.value = e.message ?? '下单失败，请稍后重试'
    submitting.value = false
  }
}
</script>

<template>
  <!-- slug 无效或产品已下架 -->
  <section v-if="loaded && !product" class="not-found container">
    <h1>未找到该产品</h1>
    <p>它可能已下架，或链接有误。</p>
    <RouterLink class="btn btn-primary" to="/">返回产品列表</RouterLink>
  </section>

  <section v-else-if="product" class="buy">
    <div class="card">
      <!-- 产品摘要行 -->
      <div class="summary">
        <span class="icon" :style="{ background: product.accent }">{{ product.name[0] }}</span>
        <div class="summary-text">
          <p class="name">{{ product.name }}</p>
          <p class="term">{{ product.price <= 0 ? '免费软件 · 开箱即用' : `一次买断 · 最多可激活 ${product.activationLimit || 2} 台设备` }}</p>
        </div>
        <p class="price">{{ product.price <= 0 ? '免费' : `¥ ${product.price}` }}</p>
      </div>

      <div v-if="product.price <= 0" class="free-block">
        <p class="free-desc">该产品为完全免费软件，无需购买授权即可直接下载并使用全部功能。</p>
        <div class="free-actions">
          <a v-if="product.downloadUrl" class="btn btn-primary" :href="product.downloadUrl">免费下载</a>
          <RouterLink class="btn btn-secondary" :to="`/p/${product.slug}`">查看产品介绍</RouterLink>
        </div>
      </div>

      <form v-else class="form" @submit.prevent="submit">
        <label class="field">
          <span class="label">授权等级</span>
          <select v-model="level" :disabled="submitting" required>
            <option v-for="l in levelOptions" :key="l.name" :value="l.name">
              {{ l.label || l.name }}
            </option>
          </select>
          <span class="hint">{{ levelDescription || '该产品暂无可购买的授权等级' }}</span>
        </label>

        <label class="field">
          <span class="label">接收激活码的邮箱</span>
          <input
            v-model.trim="email"
            type="email"
            placeholder="you@example.com"
            autocomplete="email"
            :disabled="submitting"
          />
          <span class="hint">支付成功后，激活码将展示在结果页并发送到该邮箱</span>
        </label>

        <label class="agree">
          <input v-model="agreed" type="checkbox" :disabled="submitting" />
          <span>我已阅读并同意：<em>激活后不支持退款</em> · <em>暂不提供发票</em></span>
        </label>

        <button class="btn btn-primary submit" type="submit" :disabled="!canSubmit">
          {{ submitting ? '正在创建订单…' : '前往支付' }}
        </button>

        <p v-if="error" class="error" role="alert">{{ error }}</p>
      </form>
    </div>
  </section>
</template>

<style scoped>
.buy {
  display: flex;
  justify-content: center;
  padding: 96px 24px 120px;
}

.card {
  width: 100%;
  max-width: 480px;
  padding: 36px;
  border-radius: var(--radius-card);
  background: var(--bg-primary);
  box-shadow: var(--shadow-float);
}

.summary {
  display: flex;
  align-items: center;
  gap: 14px;
  padding-bottom: 24px;
  border-bottom: 1px solid rgba(0, 0, 0, 0.06);
}

.icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 48px;
  height: 48px;
  border-radius: 12px;
  color: #fff;
  font-size: 22px;
  font-weight: 700;
  flex-shrink: 0;
}

.summary-text .name {
  font-size: 18px;
  font-weight: 600;
}

.summary-text .term {
  font-size: 13px;
  color: var(--text-secondary);
}

.summary .price {
  margin-left: auto;
  font-size: 22px;
  font-weight: 600;
}

.form {
  display: flex;
  flex-direction: column;
}

.field {
  display: flex;
  flex-direction: column;
  margin-top: 24px;
}

.label {
  font-size: 14px;
  font-weight: 600;
}

.field input,
.field select {
  margin-top: 8px;
  height: 48px;
  padding: 0 16px;
  border: 1px solid transparent;
  border-radius: var(--radius-field);
  background: var(--bg-alt);
  font-family: inherit;
  font-size: 16px;
  outline: none;
  transition: border-color 0.2s ease, background-color 0.2s ease;
}

.field input:focus,
.field select:focus {
  border-color: var(--accent);
  background: #fff;
}

.hint {
  margin-top: 8px;
  font-size: 13px;
  color: var(--text-secondary);
}

.agree {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  margin-top: 20px;
  font-size: 13px;
  color: var(--text-secondary);
  cursor: pointer;
}

.agree input {
  margin-top: 3px;
  accent-color: var(--accent);
}

.agree em {
  font-style: normal;
  color: var(--text-primary);
}

.submit {
  width: 100%;
  margin-top: 26px;
}

.submit:disabled {
  background: #b8d4f0;
  cursor: not-allowed;
  transform: none;
}

.error {
  margin-top: 14px;
  font-size: 14px;
  color: var(--danger);
  text-align: center;
}

.not-found {
  padding: 160px 24px;
  text-align: center;
}

.not-found h1 {
  font-size: 40px;
  font-weight: 700;
}

.not-found p {
  margin: 16px 0 32px;
  color: var(--text-secondary);
}

.free-block {
  margin-top: 32px;
  text-align: center;
}

.free-desc {
  font-size: 15px;
  color: var(--text-secondary);
  line-height: 1.6;
}

.free-actions {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 24px;
}

.free-actions .btn {
  width: 100%;
}

@media (max-width: 767px) {
  .buy {
    padding: 48px 16px 72px;
  }

  .card {
    padding: 24px 20px;
  }
}
</style>
