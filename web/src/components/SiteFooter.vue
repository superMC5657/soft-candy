<script setup>
import { SUPPORT_EMAIL, ICP_NO } from '../config'
</script>

<template>
  <footer class="footer">
    <div class="container">
      <p class="links">
        <a :href="`mailto:${SUPPORT_EMAIL}`">联系邮箱 {{ SUPPORT_EMAIL }}</a>
        <span>激活后不支持退款</span>
        <span>暂不提供发票</span>
      </p>
      <p class="meta">© 2026 软糖铺 · {{ ICP_NO }}</p>
    </div>
  </footer>
</template>

<style scoped>
.footer {
  padding: 32px 0 40px;
  background: var(--bg-alt);
}

.footer .links {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 24px;
  font-size: 13px;
  color: var(--text-secondary);
}

.footer .links a {
  color: var(--text-secondary);
}

.footer .links a:hover {
  color: var(--accent);
}

.footer .meta {
  margin-top: 12px;
  font-size: 12px;
  color: var(--text-secondary);
}

@media (max-width: 767px) {
  .footer .links {
    flex-direction: column;
    gap: 6px;
  }
}
</style>
