import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import tailwindcss from '@tailwindcss/vite';

const masterTarget = process.env.MIHUB_DEV_MASTER_URL || 'http://127.0.0.1:18080';

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  // 性能优化构建配置
  build: {
    // 合并 CSS 到单一主包，消除大量微型 CSS 请求
    cssCodeSplit: false,
    sourcemap: false,
    // 优化依赖预构建
    commonjsOptions: {
      include: [/node_modules/],
    },
    rollupOptions: {
      output: {
        // 手动代码分割：优先隔离重型按需库，再合并核心框架、UI 原语与基础应用模块以消除微型 chunk
        manualChunks(id) {
          const normalized = id.replace(/\\/g, '/');

          // 1. 重型按需懒加载依赖（必须先于核心分组判断，避免被提前打入首屏包）
          if (normalized.includes('/node_modules/js-yaml/')) return 'vendor-yaml';
          if (normalized.includes('/node_modules/dompurify/')) return 'vendor-dompurify';
          if (normalized.includes('/node_modules/qrcode/')) return 'vendor-qrcode';
          if (
            normalized.includes('/node_modules/vuedraggable/') ||
            normalized.includes('/node_modules/sortablejs/')
          ) {
            return 'vendor-dnd';
          }

          // 2. 核心框架与路由状态库
          if (
            normalized.includes('/node_modules/vue/') ||
            normalized.includes('/node_modules/@vue/') ||
            normalized.includes('/node_modules/vue-router/') ||
            normalized.includes('/node_modules/pinia/')
          ) {
            return 'vendor-vue';
          }

          // 3. UI 原语与定位库
          if (
            normalized.includes('/node_modules/reka-ui/') ||
            normalized.includes('/node_modules/@floating-ui/') ||
            normalized.includes('/node_modules/aria-hidden/') ||
            normalized.includes('/node_modules/@internationalized/')
          ) {
            return 'vendor-ui';
          }

          // 4. 图标库合并，避免按单个图标分裂为数十个 <1 kB chunk
          if (normalized.includes('/node_modules/@lucide/vue/')) {
            return 'vendor-icons';
          }

          // 5. 常用第三方工具与请求库
          if (
            normalized.includes('/node_modules/@tanstack/vue-query/') ||
            normalized.includes('/node_modules/@tanstack/query-core/') ||
            normalized.includes('/node_modules/@vueuse/') ||
            normalized.includes('/node_modules/clsx/') ||
            normalized.includes('/node_modules/tailwind-merge/') ||
            normalized.includes('/node_modules/class-variance-authority/')
          ) {
            return 'vendor-common';
          }

          // 6. 核心应用共享模块（排除依赖重型按需库的工具文件）
          if (
            normalized.includes('/src/stores/') ||
            normalized.includes('/src/lib/') ||
            normalized.includes('/src/core/') ||
            normalized.includes('/src/components/ui/')
          ) {
            return 'app-core';
          }
          if (
            normalized.includes('/src/utils/') &&
            !normalized.includes('/src/utils/changelog-markdown') &&
            !normalized.includes('/src/utils/custom-page-preview') &&
            !normalized.includes('/src/utils/custom-page-source') &&
            !normalized.includes('/src/utils/node-detail') &&
            !normalized.includes('/src/utils/qrcode')
          ) {
            return 'app-core';
          }
        },
        // 优化文件名
        chunkFileNames: 'assets/js/[name]-[hash].js',
        entryFileNames: 'assets/js/[name]-[hash].js',
        assetFileNames: (assetInfo) => {
          const info = assetInfo.name.split('.');
          const ext = info[info.length - 1];
          if (/\.(mp4|webm|ogg|mp3|wav|flac|aac)(\?.*)?$/i.test(assetInfo.name)) {
            return `assets/media/[name]-[hash][extname]`;
          }
          if (/\.(png|jpe?g|gif|svg)(\?.*)?$/i.test(assetInfo.name)) {
            return `assets/img/[name]-[hash][extname]`;
          }
          if (/\.(woff2?|eot|ttf|otf)(\?.*)?$/i.test(assetInfo.name)) {
            return `assets/fonts/[name]-[hash][extname]`;
          }
          return `assets/${ext}/[name]-[hash][extname]`;
        },
      },
    },
    // 压缩配置（使用 Vite 8 默认原生压缩器，速度更快）
    minify: true,
  },
  // 开发服务器配置
  server: {
    proxy: {
      '/api': {
        target: masterTarget,
        changeOrigin: true,
      },
      '/cron': {
        target: masterTarget,
        changeOrigin: true,
      },
      '/sub/': {
        target: masterTarget,
        changeOrigin: true,
      },
      '^/(?!@|api/|cron/|sub/|assets/|@vite/|src/|icons/|images/)[^/]+/[^/]+$': {
        target: masterTarget,
        changeOrigin: true,
      },
      // Catch-all proxy removed to fix SPA fallback
    },
  },
  // 依赖优化
  optimizeDeps: {
    include: ['vue', 'pinia'],
  },
  // 路径解析
  resolve: {
    alias: [
      { find: '@', replacement: '/src' },
      {
        // vuedraggable 的 package.json main 指向 dist/vuedraggable.umd.min.js，
        // 该 UMD 构建把 Vue 完整版（含 runtime compiler）一并打包，并在运行时
        // 调用 registerRuntimeCompiler()。此后任何运行时模板字符串都会走
        // new Function("Vue", code) 编译，在启用严格 CSP（无 unsafe-eval）的
        // 部署上被拦截，抛 EvalError 并以错误提示弹窗暴露给用户。
        // 改指向 ESM 源码（仅 import { h } from 'vue'），不再打包编译器。
        // 见 tests/unit/runtime-compiler-csp.test.js
        find: /^vuedraggable$/,
        replacement: 'vuedraggable/src/vuedraggable',
      },
    ],
  },
});
