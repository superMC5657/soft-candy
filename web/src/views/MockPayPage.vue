<script setup>
// 仅 mock 阶段存在：模拟虎皮椒收银台，后端联调时删除本页与 /mock-pay 路由
import { ref, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { fetchOrder, mockPayOrder } from '../api/orders'

const route = useRoute()
const router = useRouter()
const orderNo = route.params.orderNo

const order = ref(null)
const paying = ref(false)

onMounted(async () => {
  order.value = await fetchOrder(orderNo)
})

const pay = async () => {
  paying.value = true
  await mockPayOrder(orderNo) // 模拟支付回调：生成 CDK、置 paid
  router.push(`/order/${orderNo}`) // 模拟收银台回跳 return_url
}

const cancel = () => {
  router.push(`/order/${orderNo}`) // 未支付回跳，结果页保持 pending 轮询
}
</script>

<template>
  <section class="mock-pay">
    <div class="card">
      <p class="badge">模拟收银台 · 后端接入虎皮椒后本页自动消失</p>
      <template v-if="order">
        <h1>{{ order.appName }}</h1>
        <p class="price">¥ {{ order.price }}</p>
        <p class="desc">订单号：{{ order.orderNo }}</p>
        <div class="actions">
          <button class="btn btn-primary" :disabled="paying" @click="pay">
            {{ paying ? '支付中…' : '模拟支付成功' }}
          </button>
          <button class="btn btn-secondary" :disabled="paying" @click="cancel">放弃支付</button>
        </div>
      </template>
      <template v-else>
        <p class="desc">订单不存在。</p>
        <RouterLink class="btn btn-primary" to="/">返回首页</RouterLink>
      </template>
    </div>
  </section>
</template>

<style scoped>
.mock-pay {
  display: flex;
  justify-content: center;
  padding: 96px 24px 120px;
}

.card {
  width: 100%;
  max-width: 420px;
  padding: 40px;
  border: 1px dashed #d0d0d5;
  border-radius: var(--radius-card);
  text-align: center;
}

.badge {
  display: inline-block;
  margin-bottom: 20px;
  padding: 4px 12px;
  border-radius: 980px;
  background: var(--bg-alt);
  font-size: 12px;
  color: var(--text-secondary);
}

h1 {
  font-size: 26px;
  font-weight: 700;
}

.price {
  margin-top: 10px;
  font-size: 36px;
  font-weight: 600;
}

.desc {
  margin-top: 10px;
  font-size: 13px;
  color: var(--text-secondary);
  font-family: var(--font-mono);
}

.actions {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin-top: 28px;
}
</style>
