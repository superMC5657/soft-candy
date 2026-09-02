import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

/**
 * 将 ref 状态与 URL query 参数及 localStorage 双向同步。
 * 刷新页面 / 分享链接 / 重新访问后保持选中，不回退到默认值。
 *
 * 优先级：URL query 参数 > localStorage > defaultValue
 *
 * @param {string} paramKey - URL query 参数名
 * @param {any} defaultValue - 默认值
 * @param {object} [options]
 * @param {string} [options.storageKey] - localStorage 键名，默认 soft_candy_<paramKey>
 * @param {Function} [options.validator] - 校验函数 (val) => boolean
 * @param {boolean} [options.isNumber] - 是否为数值
 * @returns {import('vue').Ref}
 */
export function useParamSync(paramKey, defaultValue, options = {}) {
  const route = useRoute()
  const router = useRouter()
  const storageKey = options.storageKey || `soft_candy_${paramKey}`
  const validator = options.validator || (() => true)
  const isNumber = !!options.isNumber

  const parseVal = (raw) => {
    if (raw === null || raw === undefined || raw === '') return null
    if (isNumber) {
      const n = Number(raw)
      return Number.isNaN(n) ? null : n
    }
    return String(raw)
  }

  // 1. 读取初始值：query -> storage -> defaultValue
  let initial = parseVal(route.query[paramKey])
  if (initial === null || !validator(initial)) {
    const fromStorage = parseVal(localStorage.getItem(storageKey))
    if (fromStorage !== null && validator(fromStorage)) {
      initial = fromStorage
    } else {
      initial = defaultValue
    }
  }

  const state = ref(initial)

  // 2. 监听状态变化：写回 URL query 与 localStorage
  watch(
    state,
    (val) => {
      // 写入 localStorage
      if (val !== null && val !== undefined && val !== '') {
        try {
          localStorage.setItem(storageKey, String(val))
        } catch (_) {}
      } else {
        try {
          localStorage.removeItem(storageKey)
        } catch (_) {}
      }

      // 写入 URL query（replace 模式，不产生历史栈）
      const query = { ...route.query }
      if (val !== null && val !== undefined && val !== '' && val !== defaultValue) {
        query[paramKey] = String(val)
      } else {
        delete query[paramKey]
      }
      router.replace({ query })
    },
    { immediate: false }
  )

  return state
}
