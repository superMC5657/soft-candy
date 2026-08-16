<script setup>
import { ref, onMounted } from 'vue'
import { fetchApps } from '../api/products'
import ProductCard from '../components/ProductCard.vue'
import { useReveal } from '../composables/useReveal'

const products = ref([])

onMounted(async () => {
  products.value = await fetchApps()
})

useReveal(products)
</script>

<template>
  <!-- Hero：纯文字宣言（设计文档 4.1） -->
  <section class="hero">
    <div class="container">
      <h1 data-reveal>小而精的桌面工具，<br />为你而造。</h1>
      <p class="sub" data-reveal>独立开发，免费下载，专注把一件事做好。</p>
      <a class="btn btn-primary" href="#products" data-reveal>浏览全部产品</a>
    </div>
  </section>

  <!-- 首页即产品列表：灰底分区上的白色大卡片 -->
  <section id="products" class="products">
    <div class="container">
      <div class="grid">
        <ProductCard v-for="product in products" :key="product.slug" :product="product" />
      </div>
    </div>
  </section>
</template>

<style scoped>
.hero {
  padding: 140px 0 120px;
  text-align: center;
}

.hero h1 {
  font-size: 56px;
  font-weight: 700;
  line-height: 1.15;
  letter-spacing: -0.02em;
}

.hero .sub {
  margin-top: 20px;
  font-size: 21px;
  color: var(--text-secondary);
}

.hero .btn {
  margin-top: 36px;
}

.products {
  padding: 100px 0 120px;
  background: var(--bg-alt);
}

.grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 28px;
}

@media (max-width: 1023px) {
  .hero {
    padding: 100px 0 80px;
  }

  .hero h1 {
    font-size: 44px;
  }
}

@media (max-width: 767px) {
  .hero {
    padding: 80px 0 60px;
  }

  .hero h1 {
    font-size: 34px;
  }

  .hero .sub {
    font-size: 18px;
  }

  .products {
    padding: 60px 0 72px;
  }

  .grid {
    grid-template-columns: 1fr;
  }
}
</style>
