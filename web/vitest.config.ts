import { defineConfig } from 'vitest/config'
import path from 'path'

// 前端单元测试只覆盖纯函数（商户交接文本、字段校验等）。
// 组件级交互目前靠 tsc + vite build + 人工回归，不在这里引入 jsdom/RTL 的复杂度。
export default defineConfig({
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  test: {
    environment: 'node',
    include: ['src/**/*.test.ts'],
  },
})
