<script setup>
import { ref } from 'vue'

const props = defineProps({
  cdk: { type: String, required: true }
})

const copied = ref(false)

const copy = async () => {
  try {
    await navigator.clipboard.writeText(props.cdk)
  } catch {
    // 剪贴板 API 不可用时降级为选中文本
    const el = document.querySelector('.cdk-code')
    el?.select?.()
  }
  copied.value = true
  setTimeout(() => {
    copied.value = false
  }, 2000)
}
</script>

<template>
  <div class="cdk">
    <span class="cdk-code">{{ cdk }}</span>
    <button class="btn-copy" :class="{ copied }" @click="copy">
      {{ copied ? '已复制 ✓' : '复制' }}
    </button>
  </div>
</template>

<style scoped>
.cdk {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 20px 24px;
  border-radius: var(--radius-field);
  background: var(--bg-alt);
}

.cdk-code {
  font-family: var(--font-mono);
  font-size: 22px;
  font-weight: 600;
  letter-spacing: 0.04em;
  word-break: break-all;
}

.btn-copy {
  flex-shrink: 0;
  height: 36px;
  padding: 0 20px;
  border: none;
  border-radius: 980px;
  background: var(--accent);
  color: #fff;
  font-family: inherit;
  font-size: 14px;
  cursor: pointer;
  transition: background-color 0.2s ease;
}

.btn-copy:hover {
  background: var(--accent-hover);
}

.btn-copy.copied {
  background: var(--success);
}

@media (max-width: 767px) {
  .cdk {
    flex-direction: column;
    align-items: stretch;
    text-align: center;
  }

  .cdk-code {
    font-size: 18px;
  }
}
</style>
