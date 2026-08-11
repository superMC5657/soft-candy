import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 商店前台 + /admin 管理后台同仓（共识第 5 节），构建产物 dist 由 Go go:embed 打包
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 5173,
    // 开发期把 /api 代理到 Go 后端（默认 :8080）；生产环境前后端同源于单二进制
    proxy: {
      '/api': 'http://localhost:8080'
    }
  },
  build: {
    outDir: 'dist'
  }
})
