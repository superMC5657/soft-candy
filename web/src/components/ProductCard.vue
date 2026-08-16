<script setup>
import { ref } from 'vue'
import AppWindowMock from './AppWindowMock.vue'

defineProps({
  product: { type: Object, required: true }
})

// 封面加载失败时回退自动生成的示意窗口
const coverFailed = ref(false)
</script>

<template>
  <article class="card" data-reveal>
    <div class="shot">
      <img
        v-if="product.coverImageUrl && !coverFailed"
        class="cover"
        :src="product.coverImageUrl"
        :alt="`${product.name} 封面`"
        @error="coverFailed = true"
      />
      <AppWindowMock v-else :accent="product.accent" :title="product.name" />
    </div>
    <h3 class="name">{{ product.name }}</h3>
    <p class="tagline">{{ product.tagline }}</p>
    <p class="price">¥ {{ product.price }} <span class="term">· 一次买断</span></p>
    <div class="actions">
      <a class="btn btn-primary" :href="product.downloadUrl">免费下载</a>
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

.cover {
  display: block;
  width: 100%;
  aspect-ratio: 16 / 10;
  object-fit: cover;
  border-radius: var(--radius-card);
  box-shadow: var(--shadow-float);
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

.price {
  margin-top: 14px;
  font-size: 20px;
  font-weight: 600;
}

.price .term {
  font-size: 14px;
  font-weight: 400;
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
