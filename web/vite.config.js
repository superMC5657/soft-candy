import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 商店前台 + /admin 管理后台同仓（共识第 5 节），构建产物 dist 由 Go go:embed 打包
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    // 开发期把 /api 与 /uploads（管理端上传的图片）代理到 Go 后端（默认 :8080）；
    // 不代理 /uploads 时 vite 会以 SPA fallback 返回 HTML，前台图片解码失败触发 @error 回退
    proxy: {
      '/api': 'http://localhost:8080',
      '/uploads': 'http://localhost:8080'
    }
  },
  build: {
    outDir: 'dist'
  }
})
