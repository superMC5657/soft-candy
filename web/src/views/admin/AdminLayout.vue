<script setup>
import { useRouter } from 'vue-router'
import { clearToken } from '../../api/admin'

const router = useRouter()

function logout() {
  clearToken()
  router.push('/admin/login')
}
</script>

<template>
  <div class="admin-shell">
    <aside class="admin-side">
      <div class="admin-brand">
        <span class="admin-brand-name">软糖铺</span>
        <span class="admin-brand-sub">管理后台</span>
      </div>
      <nav class="admin-nav">
        <RouterLink to="/admin" class="admin-nav-item" exact-active-class="is-active">订单</RouterLink>
        <RouterLink to="/admin/apps" class="admin-nav-item" active-class="is-active">产品上架</RouterLink>
        <RouterLink to="/admin/licenses" class="admin-nav-item" active-class="is-active">激活授权</RouterLink>
        <RouterLink to="/admin/versions" class="admin-nav-item" active-class="is-active">版本发布</RouterLink>
        <RouterLink to="/admin/analytics" class="admin-nav-item" active-class="is-active">数据看板</RouterLink>
        <RouterLink to="/admin/analytics-outbox" class="admin-nav-item" active-class="is-active">埋点队列</RouterLink>
        <RouterLink to="/admin/mail" class="admin-nav-item" active-class="is-active">邮件队列</RouterLink>
      </nav>
      <div class="admin-side-foot">
        <RouterLink to="/">返回商店前台</RouterLink>
        <button type="button" @click="logout">退出登录</button>
      </div>
    </aside>
    <main class="admin-main">
      <RouterView />
    </main>
  </div>
</template>

<style scoped>
.admin-shell {
  display: flex;
  min-height: 100vh;
  background: var(--bg-alt);
}

.admin-side {
  width: 220px;
  flex-shrink: 0;
  background: var(--bg-primary);
  border-right: 1px solid #e8e8ed;
  padding: 32px 20px;
  display: flex;
  flex-direction: column;
  gap: 32px;
}

.admin-brand {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 0 12px;
}

.admin-brand-name {
  font-size: 20px;
  font-weight: 700;
}

.admin-brand-sub {
  font-size: 13px;
  color: var(--text-secondary);
}

.admin-nav {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.admin-nav-item {
  padding: 10px 12px;
  border-radius: 10px;
  font-size: 15px;
  color: var(--text-primary);
}

.admin-nav-item:hover {
  background: var(--bg-alt);
}

.admin-nav-item.is-active {
  background: rgba(0, 113, 227, 0.1);
  color: var(--accent);
  font-weight: 600;
}

.admin-side-foot {
  margin-top: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 0 12px;
  font-size: 14px;
}

.admin-side-foot button {
  all: unset;
  cursor: pointer;
  color: var(--text-secondary);
  font-size: 14px;
}

.admin-side-foot button:hover {
  color: var(--danger);
}

.admin-main {
  flex: 1;
  padding: 40px 48px;
  overflow-x: auto;
}

@media (max-width: 720px) {
  .admin-shell {
    flex-direction: column;
  }
  .admin-side {
    width: 100%;
    flex-direction: row;
    align-items: center;
    padding: 16px 20px;
    gap: 16px;
  }
  .admin-side-foot {
    margin-top: 0;
    margin-left: auto;
    flex-direction: row;
    gap: 12px;
  }
  .admin-main {
    padding: 24px;
  }
}
</style>
