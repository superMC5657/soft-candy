import { onMounted, onUnmounted, nextTick, watch } from 'vue'

// 观察页面内所有 [data-reveal] 元素，进入视口时加 .is-visible 触发淡入
// deps：传入会延迟渲染的响应式数据（如产品列表），数据到位后重新挂载观察器
export function useReveal(deps) {
  let observer

  const observe = () => {
    observer?.disconnect()
    observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            entry.target.classList.add('is-visible')
            observer.unobserve(entry.target)
          }
        }
      },
      { threshold: 0.15 }
    )
    document
      .querySelectorAll('[data-reveal]:not(.is-visible)')
      .forEach((el) => observer.observe(el))
  }

  onMounted(() => nextTick(observe))
  if (deps) watch(deps, () => nextTick(observe))
  onUnmounted(() => observer?.disconnect())
}
