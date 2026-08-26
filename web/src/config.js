// 全站配置：优先取构建期 VITE_ 环境变量，未配置时保留占位值。
export const SUPPORT_EMAIL = import.meta.env.VITE_SUPPORT_EMAIL || 'support@example.com'
export const ICP_NO = import.meta.env.VITE_ICP_NO || '京ICP备00000000号-1'
