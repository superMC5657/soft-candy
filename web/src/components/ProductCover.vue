<script setup>
import { ref } from 'vue'
import AppWindowMock from './AppWindowMock.vue'

defineProps({
  product: { type: Object, required: true },
  large: { type: Boolean, default: false }
})

// 封面加载失败时回退自动生成的示意窗口；需要跨产品切换时由父组件按 key 重挂载以重置该状态
const coverFailed = ref(false)
</script>

<template>
  <img
    v-if="product.coverImageUrl && !coverFailed"
    class="cover"
    :src="product.coverImageUrl"
    :alt="`${product.name} 封面`"
    @error="coverFailed = true"
  />
  <AppWindowMock v-else :accent="product.accent" :title="product.name" :large="large" />
</template>

<style scoped>
.cover {
  display: block;
  width: 100%;
  aspect-ratio: 16 / 10;
  object-fit: cover;
  border-radius: var(--radius-card);
  box-shadow: var(--shadow-float);
}
</style>
