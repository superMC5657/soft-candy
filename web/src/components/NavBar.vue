<script setup>
import { ref } from 'vue'
import { SUPPORT_EMAIL } from '../config'

const menuOpen = ref(false)

const links = [
  { label: '产品', to: '/' },
  { label: '常见问题', to: '/faq' }
]

const closeMenu = () => {
  menuOpen.value = false
}
</script>

<template>
  <header class="nav">
    <div class="nav-inner container">
      <RouterLink to="/" class="brand" @click="closeMenu">软糖铺</RouterLink>

      <nav class="links">
        <RouterLink v-for="link in links" :key="link.to" :to="link.to">{{ link.label }}</RouterLink>
        <a :href="`mailto:${SUPPORT_EMAIL}`">支持</a>
      </nav>

      <button
        class="hamburger"
        :class="{ open: menuOpen }"
        aria-label="切换菜单"
        aria-expanded="false"
        @click="menuOpen = !menuOpen"
      >
        <span></span>
        <span></span>
      </button>
    </div>

    <!-- 移动端下拉菜单 -->
    <Transition name="menu">
      <nav v-if="menuOpen" class="mobile-menu">
        <RouterLink v-for="link in links" :key="link.to" :to="link.to" @click="closeMenu">
          {{ link.label }}
        </RouterLink>
        <a :href="`mailto:${SUPPORT_EMAIL}`" @click="closeMenu">支持</a>
      </nav>
    </Transition>
  </header>
</template>

<style scoped>
.nav {
  position: sticky;
  top: 0;
  z-index: 100;
  background: rgba(255, 255, 255, 0.72);
  backdrop-filter: blur(20px);
  -webkit-backdrop-filter: blur(20px);
  border-bottom: 1px solid rgba(0, 0, 0, 0.06);
}

.nav-inner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 48px;
}

.brand {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: 0.02em;
  color: var(--text-primary);
}

.links {
  display: flex;
  gap: 32px;
}

.links a {
  font-size: 14px;
  color: var(--text-primary);
  opacity: 0.85;
  transition: opacity 0.2s ease;
}

.links a:hover,
.links a.router-link-active {
  opacity: 1;
  color: var(--accent);
}

.hamburger {
  display: none;
  flex-direction: column;
  justify-content: center;
  gap: 6px;
  width: 32px;
  height: 32px;
  padding: 6px;
  background: none;
  border: none;
  cursor: pointer;
}

.hamburger span {
  display: block;
  height: 1.5px;
  width: 100%;
  background: var(--text-primary);
  transition: transform 0.25s ease;
}

.hamburger.open span:first-child {
  transform: translateY(3.75px) rotate(45deg);
}

.hamburger.open span:last-child {
  transform: translateY(-3.75px) rotate(-45deg);
}

.mobile-menu {
  display: none;
}

.menu-enter-active,
.menu-leave-active {
  transition: opacity 0.2s ease;
}

.menu-enter-from,
.menu-leave-to {
  opacity: 0;
}

@media (max-width: 767px) {
  .links {
    display: none;
  }

  .hamburger {
    display: flex;
  }

  .mobile-menu {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 12px 24px 20px;
    background: rgba(255, 255, 255, 0.92);
    backdrop-filter: blur(20px);
    -webkit-backdrop-filter: blur(20px);
    border-bottom: 1px solid rgba(0, 0, 0, 0.06);
  }

  .mobile-menu a {
    padding: 10px 0;
    font-size: 16px;
    color: var(--text-primary);
    border-bottom: 1px solid rgba(0, 0, 0, 0.05);
  }
}
</style>
