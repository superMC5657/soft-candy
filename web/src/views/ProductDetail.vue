<script setup>
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute } from 'vue-router'
import { fetchAppBySlug, fetchLatestVersion } from '../api/products'
import AppWindowMock from '../components/AppWindowMock.vue'
import { useReveal } from '../composables/useReveal'

const route = useRoute()
const product = ref(null)
const loaded = ref(false)
const latestVersion = ref(null)

// 图片加载失败时回退：封面 → 自动生成的示意窗口，功能配图 → 纯文字布局
const coverFailed = ref(false)
const failedImages = ref(new Set())

function markImageFailed(url) {
  failedImages.value = new Set(failedImages.value).add(url)
}

// 版本信号：仅陈述"当前版本 vX.Y.Z（日期更新）"，无发布版本时整行隐藏
const versionLabel = computed(() => {
  const v = latestVersion.value
  if (!v) return ''
  if (!v.publishedAt) return `当前版本 ${v.version}`
  const d = new Date(v.publishedAt)
  const date = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  return `当前版本 ${v.version} · ${date} 更新`
})

const load = async () => {
  loaded.value = false
  coverFailed.value = false
  failedImages.value = new Set()
  latestVersion.value = null
  product.value = await fetchAppBySlug(route.params.slug)
  loaded.value = true
  if (product.value) {
    fetchLatestVersion(product.value.slug).then((v) => (latestVersion.value = v))
  }
}

onMounted(load)
watch(() => route.params.slug, load)

useReveal(loaded)
</script>

<template>
  <!-- slug 无效或产品已下架 -->
  <section v-if="loaded && !product" class="not-found container">
    <h1>未找到该产品</h1>
    <p>它可能已下架，或链接有误。</p>
    <RouterLink class="btn btn-primary" to="/">返回产品列表</RouterLink>
  </section>

  <template v-else-if="product">
    <!-- 首屏：左侧截图，右侧下载信息。免费优先，不出现价格与购买入口 -->
    <section class="hero">
      <div class="container hero-grid">
        <div class="shot" data-reveal>
          <img
            v-if="product.coverImageUrl && !coverFailed"
            class="cover"
            :src="product.coverImageUrl"
            :alt="`${product.name} 封面`"
            @error="coverFailed = true"
          />
          <AppWindowMock v-else :accent="product.accent" :title="product.name" large />
        </div>
        <div class="info" data-reveal>
          <p class="eyebrow">{{ product.category }}</p>
          <h1>{{ product.name }}</h1>
          <p class="tagline">{{ product.tagline }}</p>
          <div class="actions">
            <!-- 未配置下载地址时隐藏按钮，不渲染空 href -->
            <a v-if="product.downloadUrl" class="btn btn-primary" :href="product.downloadUrl">免费下载</a>
          </div>
          <p class="platform">无需注册 · Windows 10/11 · macOS 即将支持</p>
          <p v-if="versionLabel" class="version">{{ versionLabel }}</p>
        </div>
      </div>
    </section>

    <!-- 功能分区：白底 / 灰底交替；有配图时图文两栏并左右交替，无图保持窄栏居中 -->
    <section
      v-for="(feature, index) in product.features"
      :key="feature.title"
      class="feature"
      :class="{ alt: index % 2 === 1 }"
    >
      <div
        v-if="feature.imageUrl && !failedImages.has(feature.imageUrl)"
        class="container split"
        :class="{ flip: index % 2 === 1 }"
        data-reveal
      >
        <div class="split-text">
          <h2>{{ feature.title }}</h2>
          <p>{{ feature.text }}</p>
        </div>
        <div class="split-media">
          <img :src="feature.imageUrl" :alt="feature.title" loading="lazy" @error="markImageFailed(feature.imageUrl)" />
        </div>
      </div>
      <div v-else class="container narrow" data-reveal>
        <h2>{{ feature.title }}</h2>
        <p>{{ feature.text }}</p>
      </div>
    </section>

    <!-- 收尾 CTA：重复下载行动；完整授权入口收在此处，浏览动线不感知付费 -->
    <section class="closing">
      <div class="container">
        <div class="closing-card" data-reveal>
          <h2>免费开始使用 {{ product.name }}</h2>
          <p class="closing-sub">下载安装，开箱即用。</p>
          <a v-if="product.downloadUrl" class="btn btn-primary" :href="product.downloadUrl">免费下载</a>
          <p class="license-link">
            已是用户？<RouterLink :to="`/buy/${product.slug}`">获取完整授权 →</RouterLink>
          </p>
        </div>
      </div>
    </section>
  </template>
</template>

<style scoped>
.hero {
  padding: 80px 0 100px;
}

.hero-grid {
  display: grid;
  grid-template-columns: 1.1fr 1fr;
  gap: 60px;
  align-items: center;
}

.shot {
  transform: translateY(4px);
}

.cover {
  display: block;
  width: 100%;
  aspect-ratio: 16 / 10;
  object-fit: cover;
  border-radius: var(--radius-card);
  box-shadow: var(--shadow-float);
}

.eyebrow {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: var(--text-secondary);
  text-transform: uppercase;
}

.info h1 {
  margin-top: 8px;
  font-size: 48px;
  font-weight: 700;
  line-height: 1.1;
  letter-spacing: -0.02em;
}

.tagline {
  margin-top: 12px;
  font-size: 19px;
  color: var(--text-secondary);
}

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  margin-top: 30px;
}

/* 页面唯一主行动，较标准按钮放大一档 */
.actions .btn {
  height: 50px;
  min-width: 200px;
  padding: 0 34px;
  font-size: 17px;
}

.platform {
  margin-top: 18px;
  font-size: 13px;
  color: var(--text-secondary);
}

.version {
  margin-top: 6px;
  font-size: 13px;
  color: var(--text-secondary);
}

.feature {
  padding: 90px 0;
  background: var(--bg-primary);
}

.feature.alt {
  background: var(--bg-alt);
}

.feature h2 {
  font-size: 32px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.feature p {
  margin-top: 14px;
  font-size: 17px;
  color: var(--text-secondary);
}

/* 图文两栏功能分区：偶数段文左图右，奇数段翻转 */
.container.split {
  display: grid;
  grid-template-columns: 1fr 1.1fr;
  gap: 56px;
  align-items: center;
}

.split.flip .split-media {
  order: -1;
}

.split-media img {
  display: block;
  width: 100%;
  border-radius: var(--radius-card);
  box-shadow: var(--shadow-float);
}

.closing {
  padding: 0 0 110px;
  background: var(--bg-primary);
}

.closing-card {
  padding: 64px 32px;
  border-radius: var(--radius-card);
  background: var(--bg-alt);
  text-align: center;
}

.closing-card h2 {
  font-size: 32px;
  font-weight: 700;
  letter-spacing: -0.01em;
}

.closing-sub {
  margin-top: 10px;
  font-size: 17px;
  color: var(--text-secondary);
}

.closing-card .btn {
  margin-top: 28px;
}

.license-link {
  margin-top: 20px;
  font-size: 14px;
  color: var(--text-secondary);
}

.container.narrow {
  max-width: 680px;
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

@media (max-width: 1023px) {
  .hero-grid {
    grid-template-columns: 1fr;
    gap: 40px;
  }

  .shot {
    max-width: 560px;
    margin: 0 auto;
  }

  .info h1 {
    font-size: 40px;
  }

  .container.split {
    grid-template-columns: 1fr;
    gap: 28px;
  }

  .split-media {
    order: -1; /* 窄屏图上文下 */
  }
}

@media (max-width: 767px) {
  .hero {
    padding: 48px 0 64px;
  }

  .info h1 {
    font-size: 34px;
  }

  .actions .btn {
    width: 100%;
  }

  .feature {
    padding: 64px 0;
  }

  .feature h2 {
    font-size: 26px;
  }

  .closing {
    padding-bottom: 72px;
  }

  .closing-card {
    padding: 48px 24px;
  }

  .closing-card h2 {
    font-size: 26px;
  }
}
</style>
