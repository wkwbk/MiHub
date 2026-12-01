import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import tailwindcss from '@tailwindcss/vite';

const masterTarget = process.env.MIHUB_DEV_MASTER_URL || 'http://127.0.0.1:18080';

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  // 性能优化构建配置
  build: {
    // 启用CSS代码分割
    cssCodeSplit: true,
    // 优化依赖预构建
    commonjsOptions: {
      include: [/node_modules/],
    },
    rollupOptions: {
      output: {
        // 手动代码分割（保守策略，避免循环依赖导致空白页）
        manualChunks(id) {
          const normalized = id.replace(/\\/g, '/');
          if (normalized.includes('/node_modules/vue/') || normalized.includes('/node_modules/@vue/')) return 'vue';
          if (normalized.includes('/node_modules/vue-router/')) return 'router';
          if (normalized.includes('/node_modules/pinia/')) return 'pinia';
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
