<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import NavBar from './components/NavBar.vue'
import SiteFooter from './components/SiteFooter.vue'

const route = useRoute()
// 管理后台使用独立布局，不显示前台导航与页脚
const isAdmin = computed(() => route.path.startsWith('/admin'))
</script>

<template>
  <template v-if="isAdmin">
    <RouterView />
  </template>
  <template v-else>
    <NavBar />
    <main>
      <RouterView />
    </main>
    <SiteFooter />
  </template>
</template>

<style scoped>
main {
  min-height: calc(100vh - 48px);
}
</style>
