<script setup>
defineProps({
  // 产品主题色，用于窗口内容区的点缀
  accent: { type: String, default: '#0071E3' },
  title: { type: String, default: '' },
  large: { type: Boolean, default: false }
})
</script>

<template>
  <!-- 真实产品截图就绪前，用 CSS 模拟应用窗口占位；替换时改为 <img> 即可 -->
  <div class="window" :class="{ large }" role="img" :aria-label="`${title} 应用界面示意`">
    <div class="titlebar">
      <span class="dot close"></span>
      <span class="dot min"></span>
      <span class="dot max"></span>
      <span class="title">{{ title }}</span>
    </div>
    <div class="body">
      <aside class="sidebar">
        <div class="nav-item active" :style="{ background: accent }"></div>
        <div class="nav-item"></div>
        <div class="nav-item"></div>
        <div class="nav-item"></div>
      </aside>
      <div class="content">
        <div class="line w80"></div>
        <div class="line w60"></div>
        <div class="block" :style="{ background: `${accent}22` }">
          <div class="chip" :style="{ background: accent }"></div>
          <div class="line w40"></div>
        </div>
        <div class="line w70"></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.window {
  overflow: hidden;
  border-radius: 12px;
  background: #fff;
  box-shadow: var(--shadow-float);
}

.titlebar {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 32px;
  padding: 0 12px;
  background: var(--bg-alt);
}

.dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
}

.dot.close {
  background: #ff5f57;
}

.dot.min {
  background: #febc2e;
}

.dot.max {
  background: #28c840;
}

.title {
  margin-left: auto;
  margin-right: auto;
  font-size: 11px;
  color: var(--text-secondary);
}

.body {
  display: flex;
  height: 200px;
}

.window.large .body {
  height: 300px;
}

.sidebar {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 64px;
  padding: 14px 12px;
  background: #fafafa;
  border-right: 1px solid rgba(0, 0, 0, 0.05);
}

.nav-item {
  height: 10px;
  border-radius: 5px;
  background: #e5e5ea;
}

.nav-item.active {
  opacity: 0.9;
}

.content {
  display: flex;
  flex-direction: column;
  gap: 12px;
  flex: 1;
  padding: 18px 20px;
}

.line {
  height: 10px;
  border-radius: 5px;
  background: #e5e5ea;
}

.w80 {
  width: 80%;
}

.w70 {
  width: 70%;
}

.w60 {
  width: 60%;
}

.w40 {
  width: 40%;
}

.block {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 10px;
  flex: 1;
  padding: 16px;
  border-radius: 10px;
}

.chip {
  width: 48px;
  height: 12px;
  border-radius: 6px;
}
</style>
