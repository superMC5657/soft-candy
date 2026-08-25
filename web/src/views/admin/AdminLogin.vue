<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { getAuthConfig, login, setToken } from '../../api/admin'

const router = useRouter()
const password = ref('')
const code = ref('')
const totpEnabled = ref(false)
const configReady = ref(false)
const loading = ref(false)
const error = ref('')

async function loadAuthConfig() {
  try {
    const config = await getAuthConfig()
    totpEnabled.value = config.totpEnabled !== false
  } catch {
    // 请求失败时按启用处理，避免后端要求动态码时前端误判
    totpEnabled.value = true
  } finally {
    configReady.value = true
  }
}

onMounted(loadAuthConfig)

async function submit() {
  error.value = ''
  loading.value = true
  try {
    const data = await login({
      password: password.value,
      code: totpEnabled.value ? code.value.trim() : ''
    })
    setToken(data.token)
    router.push('/admin')
  } catch (e) {
    error.value = e.message ?? '登录失败'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="login-screen">
    <form class="login-card" @submit.prevent="submit">
      <p class="login-eyebrow">软糖铺</p>
      <h1>管理后台</h1>
      <label>
        <span>密码</span>
        <input v-model="password" type="password" autocomplete="current-password" required />
      </label>
      <label v-if="configReady && totpEnabled">
        <span>动态码（TOTP）</span>
        <input v-model="code" inputmode="numeric" maxlength="6" placeholder="6 位数字" required />
      </label>
      <p v-if="error" class="login-error" role="alert">{{ error }}</p>
      <button class="btn btn-primary login-btn" type="submit" :disabled="loading">
        {{ loading ? '登录中…' : '登录' }}
      </button>
    </form>
  </div>
</template>

<style scoped>
.login-screen {
  min-height: 100vh;
  display: grid;
  place-items: center;
  background: var(--bg-alt);
  padding: 24px;
}

.login-card {
  width: min(380px, 100%);
  background: var(--bg-primary);
  border-radius: var(--radius-card);
  box-shadow: var(--shadow-float);
  padding: 48px 40px;
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.login-eyebrow {
  font-size: 14px;
  color: var(--text-secondary);
  letter-spacing: 0.1em;
}

h1 {
  font-size: 28px;
  font-weight: 700;
  margin-bottom: 8px;
}

label {
  display: flex;
  flex-direction: column;
  gap: 8px;
  font-size: 14px;
  color: var(--text-secondary);
}

input {
  height: 44px;
  padding: 0 16px;
  border: 1px solid #d2d2d7;
  border-radius: var(--radius-field);
  font-family: inherit;
  font-size: 16px;
  color: var(--text-primary);
}

input:focus {
  outline: none;
  border-color: var(--accent);
  box-shadow: 0 0 0 4px rgba(0, 113, 227, 0.15);
}

.login-error {
  font-size: 14px;
  color: var(--danger);
}

.login-btn {
  margin-top: 8px;
  width: 100%;
}

.login-btn:disabled {
  opacity: 0.6;
  cursor: default;
  transform: none;
}
</style>
