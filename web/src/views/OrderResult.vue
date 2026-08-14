<script setup>
import { ref, onMounted, onUnmounted, computed } from 'vue'
import { useRoute } from 'vue-router'
import { fetchOrder } from '../api/orders'
import CdkDisplay from '../components/CdkDisplay.vue'
import { SUPPORT_EMAIL } from '../config'

const route = useRoute()
const orderNo = route.params.orderNo

const order = ref(null) // null = 加载中；'NOT_FOUND' 哨兵 = 订单不存在
const pollTimedOut = ref(false)
let timer = null
let pollCount = 0

const POLL_INTERVAL = 2000 // 契约：每 2 秒轮询一次
const POLL_MAX = 90 // 最多 90 次（3 分钟）
const TERMINAL = new Set(['paid', 'expired', 'refunded'])

const load = async () => {
  const result = await fetchOrder(orderNo)
  order.value = result ?? 'NOT_FOUND'
  if (result && TERMINAL.has(result.status)) stopPolling()
}

const startPolling = () => {
  stopPolling()
  timer = setInterval(async () => {
    if (++pollCount >= POLL_MAX) {
      stopPolling()
      pollTimedOut.value = true
      return
    }
    await load()
  }, POLL_INTERVAL)
}

const stopPolling = () => {
  clearInterval(timer)
  timer = null
}

onMounted(async () => {
  await load()
  // 仅 pending 订单继续轮询（等虎皮椒回调落库）
  if (order.value !== 'NOT_FOUND' && order.value.status === 'pending') startPolling()
})
onUnmounted(stopPolling)

const status = computed(() => (order.value === 'NOT_FOUND' ? 'not-found' : order.value?.status))
</script>

<template>
  <section class="result">
    <div class="card">
      <!-- 加载中 / 等待回调 -->
      <template v-if="status === 'pending'">
        <div class="spinner" aria-hidden="true"></div>
        <h1>正在确认支付结果…</h1>
        <p class="desc">
          {{ pollTimedOut ? '等待超时。若已完成支付，激活码稍后仍会送达本页面与你的邮箱，可凭订单号找回。' : '若已完成支付，请稍候，页面将自动刷新。' }}
        </p>
        <p class="order-no">订单号：{{ orderNo }}</p>
        <button v-if="pollTimedOut" class="btn btn-primary" @click="pollCount = 0; pollTimedOut = false; startPolling()">
          我已支付，继续查询
        </button>
      </template>

      <!-- 支付成功：页面送达 CDK -->
      <template v-else-if="status === 'paid'">
        <div class="check" aria-hidden="true">✓</div>
        <h1>支付成功</h1>
        <CdkDisplay :cdk="order.cdk" />
        <p class="desc">激活码已发送至 {{ order.email }}</p>
        <ul class="notes">
          <li>授权等级：{{ order.licenseLevel || 'pro' }}</li>
          <li>每个激活码最多可激活 {{ order.activationLimit || 2 }} 台设备</li>
          <li>请妥善保管激活码；遗失可凭邮箱 + 订单号联系我们找回</li>
        </ul>
        <p class="order-no">订单号：{{ order.orderNo }}</p>
        <div class="actions">
          <RouterLink class="btn btn-primary" :to="`/p/${order.appSlug}`">返回产品页</RouterLink>
          <a class="btn btn-secondary" :href="`mailto:${SUPPORT_EMAIL}`">联系支持</a>
        </div>
      </template>

      <!-- 超时未支付 -->
      <template v-else-if="status === 'expired'">
        <div class="cross" aria-hidden="true">✕</div>
        <h1>未完成支付</h1>
        <p class="desc">订单已超时关闭，未产生任何扣款。你可以重新下单。</p>
        <p class="order-no">订单号：{{ orderNo }}</p>
        <RouterLink class="btn btn-primary" to="/">重新选购</RouterLink>
      </template>

      <!-- 已退款（CDK 已作废） -->
      <template v-else-if="status === 'refunded'">
        <h1>订单已退款</h1>
        <p class="desc">该订单已完成特殊退款，对应激活码已作废。</p>
        <p class="order-no">订单号：{{ orderNo }}</p>
        <RouterLink class="btn btn-primary" to="/">返回首页</RouterLink>
      </template>

      <!-- 订单不存在 -->
      <template v-else-if="status === 'not-found'">
        <h1>未找到该订单</h1>
        <p class="desc">请检查链接是否完整。若已支付但未收到激活码，请凭邮箱和订单号联系我们。</p>
        <div class="actions">
          <a class="btn btn-primary" :href="`mailto:${SUPPORT_EMAIL}`">联系支持</a>
          <RouterLink class="btn btn-secondary" to="/">返回首页</RouterLink>
        </div>
      </template>

      <!-- 首次加载 -->
      <template v-else>
        <div class="spinner" aria-hidden="true"></div>
      </template>
    </div>
  </section>
</template>

<style scoped>
.result {
  display: flex;
  justify-content: center;
  padding: 96px 24px 120px;
}

.card {
  width: 100%;
  max-width: 520px;
  padding: 48px 40px;
  border-radius: var(--radius-card);
  background: var(--bg-primary);
  box-shadow: var(--shadow-float);
  text-align: center;
}

h1 {
  font-size: 30px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.check,
.cross {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 64px;
  height: 64px;
  margin: 0 auto 20px;
  border-radius: 50%;
  font-size: 32px;
  font-weight: 700;
  color: #fff;
}

.check {
  background: var(--success);
}

.cross {
  background: var(--danger);
}

.spinner {
  width: 40px;
  height: 40px;
  margin: 8px auto 24px;
  border: 3px solid var(--bg-alt);
  border-top-color: var(--accent);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.desc {
  margin-top: 14px;
  font-size: 15px;
  color: var(--text-secondary);
}

.card .cdk,
.card :deep(.cdk) {
  margin-top: 24px;
  text-align: left;
}

.notes {
  margin-top: 18px;
  padding-left: 22px;
  font-size: 13px;
  color: var(--text-secondary);
  text-align: left;
}

.notes li {
  margin-top: 4px;
}

.order-no {
  margin-top: 18px;
  font-size: 13px;
  color: var(--text-secondary);
  font-family: var(--font-mono);
}

.actions {
  display: flex;
  justify-content: center;
  gap: 14px;
  margin-top: 28px;
}

.result .btn {
  margin-top: 28px;
}

.actions .btn {
  margin-top: 0;
}

@media (prefers-reduced-motion: reduce) {
  .spinner {
    animation-duration: 1.6s;
  }
}

@media (max-width: 767px) {
  .result {
    padding: 48px 16px 72px;
  }

  .card {
    padding: 32px 20px;
  }

  .actions {
    flex-direction: column;
  }
}
</style>
