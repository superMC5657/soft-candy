<script setup>
import ProductCover from './ProductCover.vue'

defineProps({
  product: { type: Object, required: true }
})
</script>

<template>
  <article class="card" data-reveal>
    <div class="shot">
      <ProductCover :product="product" />
    </div>
    <h3 class="name">{{ product.name }}</h3>
    <p class="tagline">{{ product.tagline }}</p>
    <div class="actions">
      <!-- 未配置下载地址时隐藏按钮，不渲染空 href -->
      <a v-if="product.downloadUrl" class="btn btn-primary" :href="product.downloadUrl">免费下载</a>
      <RouterLink class="more" :to="`/p/${product.slug}`">了解更多 →</RouterLink>
    </div>
  </article>
</template>

<style scoped>
.card {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 40px;
  border-radius: var(--radius-card);
  background: var(--bg-primary);
  text-align: center;
}

.shot {
  width: 100%;
  max-width: 400px;
  margin-bottom: 28px;
}

.name {
  font-size: 26px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.tagline {
  margin-top: 6px;
  font-size: 17px;
  color: var(--text-secondary);
}

.actions {
  display: flex;
  align-items: center;
  gap: 20px;
  margin-top: 22px;
}

.more {
  font-size: 16px;
}

.more:hover {
  text-decoration: underline;
}

@media (max-width: 767px) {
  .card {
    padding: 28px 20px;
  }

  .actions {
    flex-direction: column;
    gap: 14px;
  }

  .actions .btn {
    width: 100%;
  }
}
</style>
