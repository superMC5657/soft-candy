import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

// 管理后台「产品选择」下拉与 URL ?app= 参数双向同步：
// 刷新页面 / 分享链接 / 浏览器回退后保持选中，不再回落到第一个产品。
//
// 用法：
//   const { slug, resolveSlug } = useAppSlugParam()
//   loadApps 后调用 slug.value = resolveSlug(apps.value)
//   （数据看板等「空 = 全部应用」的场景传 { fallbackFirst: false }）
export function useAppSlugParam({ fallbackFirst = true } = {}) {
  const route = useRoute()
  const router = useRouter()

  const initialSlug =
    typeof route.query.app === 'string' && route.query.app
      ? route.query.app
      : (localStorage.getItem('soft_candy_app_slug') || '')

  const slug = ref(initialSlug)

  // 选择变化写回 URL 与 localStorage；replace 不产生历史记录，空值移除参数
  watch(slug, (val) => {
    try {
      if (val) localStorage.setItem('soft_candy_app_slug', val)
      else localStorage.removeItem('soft_candy_app_slug')
    } catch (_) {}
    const query = { ...route.query }
    if (val) query.app = val
    else delete query.app
    router.replace({ query })
  })

  // apps 列表加载后校验 URL 参数：指向的产品不存在时回落
  const resolveSlug = (apps) => {
    if (slug.value && apps.some((a) => a.slug === slug.value)) return slug.value
    if (fallbackFirst && apps.length > 0) return apps[0].slug
    return ''
  }

  return { slug, resolveSlug }
}
