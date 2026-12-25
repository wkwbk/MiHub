import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import tailwindcss from '@tailwindcss/vite';

const masterTarget = process.env.MIHUB_DEV_MASTER_URL || 'http://127.0.0.1:18080';

function preserveDistGitkeep() {
  let outDir = 'dist';
  return {
    name: 'preserve-dist-gitkeep',
    configResolved(config) {
      outDir = path.resolve(config.root, config.build.outDir);
    },
    closeBundle() {
      fs.mkdirSync(outDir, { recursive: true });
      fs.writeFileSync(path.join(outDir, '.gitkeep'), '\n');
    },
  };
}

function precompressDistAssets() {
  let outDir = 'dist';
  const targetExts = new Set(['.js', '.css', '.svg', '.json']);
  const walk = (dir) => {
    for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
      const fullPath = path.join(dir, ent.name);
      if (ent.isDirectory()) {
        walk(fullPath);
        continue;
      }
      if (!ent.isFile()) {
        continue;
      }
      const ext = path.extname(ent.name).toLowerCase();
      if (!targetExts.has(ext) || ent.name === 'index.html' || ent.name.endsWith('.gz') || ent.name.endsWith('.br')) {
        continue;
      }
      const raw = fs.readFileSync(fullPath);
      if (raw.length < 1024) {
        continue;
      }
      const gz = zlib.gzipSync(raw, { level: 9 });
      if (gz.length < raw.length) {
        fs.writeFileSync(fullPath + '.gz', gz);
      }
      const br = zlib.brotliCompressSync(raw, {
        params: {
          [zlib.constants.BROTLI_PARAM_QUALITY]: 11,
        },
      });
      if (br.length < raw.length) {
        fs.writeFileSync(fullPath + '.br', br);
      }
    }
  };
  return {
    name: 'precompress-dist-assets',
    configResolved(config) {
      outDir = path.resolve(config.root, config.build.outDir);
    },
    closeBundle() {
      if (fs.existsSync(outDir)) {
        walk(outDir);
      }
    },
  };
}

export default defineConfig({
  plugins: [vue(), tailwindcss(), preserveDistGitkeep(), precompressDistAssets()],
  // 性能优化构建配置
  build: {
    // 合并 CSS 到单一主包，消除大量微型 CSS 请求
    cssCodeSplit: false,
    sourcemap: false,
    // 优化依赖预构建
    commonjsOptions: {
      include: [/node_modules/],
    },
    rolldownOptions: {
      output: {
        // Vite 8 (Rolldown) 原生分包策略：
        // 按优先级先捕获重型按需库与稳定第三方 vendor，再归并应用共享核心，
        // 避免 app-core 递归吞并 Vue / UI 原语，并确保 reka-ui 的静态与动态模块同处 vendor-ui
        codeSplitting: {
          groups: [
            // 1. 核心框架与路由状态库（最高优先级，避免被 vuedraggable 等按需库递归吸入懒加载包）
            {
              name: 'vendor-vue',
              test: /[\\/]node_modules[\\/](vue|@vue|vue-router|pinia)[\\/]/,
              priority: 60,
            },

            // 2. 重型按需懒加载依赖（高优先级，避免被提前打入首屏包）
            {
              name: 'vendor-yaml',
              test: /[\\/]node_modules[\\/]js-yaml[\\/]/,
              priority: 50,
            },
            {
              name: 'vendor-dompurify',
              test: /[\\/]node_modules[\\/]dompurify[\\/]/,
              priority: 50,
            },
            {
              name: 'vendor-qrcode',
              test: /[\\/]node_modules[\\/]qrcode[\\/]/,
              priority: 50,
            },
            {
              name: 'vendor-dnd',
              test: /[\\/]node_modules[\\/](vuedraggable|sortablejs)[\\/]/,
              priority: 50,
            },
            {
              name: 'vendor-charts',
              test: /[\\/]node_modules[\\/](echarts|zrender)[\\/]/,
              priority: 50,
            },
            {
              name: 'vendor-world-map',
              test: /[\\/]node_modules[\\/](world-atlas|topojson-client)[\\/]/,
              priority: 50,
            },

            // 3. 首屏静态使用的 UI 原语内核（非递归，不拖入日期选择器/表单等后台组件）
            {
              name: 'vendor-ui-core',
              test: /[\\/]node_modules[\\/]reka-ui[\\/]dist[\\/](?:shared[\\/](?!(?:useDateFormatter|useCalendarKeyboardNavigation|arrays|isValueEqualOrExist|useSingleOrMultipleValue|useHideOthers)\b)|Primitive[\\/]|Presence[\\/]|ConfigProvider[\\/]|Teleport[\\/]|Popper[\\/]Popper(?:Root|Anchor)|Popover[\\/]PopoverRoot)/,
              includeDependenciesRecursively: false,
              priority: 40,
            },

            // 4. 图标库合并，避免按单个图标分裂为数十个 <1 kB chunk
            {
              name: 'vendor-icons',
              test: /[\\/]node_modules[\\/]@lucide[\\/]vue[\\/]/,
              priority: 30,
            },

            // 5. 常用第三方工具与请求库
            {
              name: 'vendor-common',
              test: /[\\/]node_modules[\\/](@tanstack[\\/](vue-query|query-core)|@vueuse|clsx|tailwind-merge|class-variance-authority)[\\/]/,
              priority: 25,
            },

            // 6. 首屏共享核心（非递归，排除后台专用模块避免反向拖入首屏）
            {
              name: 'app-core',
              test(id) {
                const normalized = id.replace(/\\/g, '/');
                if (
                  normalized.includes('/src/i18n/index') ||
                  normalized.includes('/src/i18n/locales/zh-CN-public') ||
                  normalized.includes('/src/constants/api-endpoints') ||
                  normalized.includes('/src/constants/default-settings') ||
                  normalized.includes('/src/constants/navigation')
                ) {
                  return true;
                }
                if (
                  normalized.includes('/src/stores/') &&
                  !normalized.includes('/src/stores/useAgentStore') &&
                  !normalized.includes('/src/stores/useSessionStore')
                ) {
                  return true;
                }
                if (
                  normalized.includes('/src/lib/') &&
                  !normalized.includes('/src/lib/utils') &&
                  !normalized.includes('/src/lib/agent-api') &&
                  !normalized.includes('/src/lib/system-logs-api') &&
                  !normalized.includes('/src/lib/api/backup') &&
                  !normalized.includes('/src/lib/api/members')
                ) {
                  return true;
                }
                if (
                  normalized.includes('/src/core/') &&
                  !normalized.includes('/src/core/node/') &&
                  !normalized.includes('/src/core/domain/public-release') &&
                  !normalized.includes('/src/core/domain/visual-rules-catalog')
                ) {
                  return true;
                }
                if (normalized.includes('/src/components/ui/overlay-stack')) {
                  return true;
                }
                if (
                  normalized.includes('/src/utils/') &&
                  !normalized.includes('/src/utils/async-panel') &&
                  !normalized.includes('/src/utils/changelog-markdown') &&
                  !normalized.includes('/src/utils/custom-page-') &&
                  !normalized.includes('/src/utils/portal-page-') &&
                  !normalized.includes('/src/utils/dashboard-health') &&
                  !normalized.includes('/src/utils/node-detail') &&
                  !normalized.includes('/src/utils/qrcode') &&
                  !normalized.includes('/src/utils/sanitize') &&
                  !normalized.includes('/src/utils/world-map') &&
                  !normalized.includes('/src/utils/access-log-format')
                ) {
                  return true;
                }
                return false;
              },
              includeDependenciesRecursively: false,
              priority: 10,
            },
          ],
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
    allowedHosts: process.env.MIHUB_DEV_ALLOWED_HOSTS === 'true' ? true : undefined,
    proxy: {
      '/api': {
        target: masterTarget,
        changeOrigin: true,
        ws: true,
      },
      '/cron': {
        target: masterTarget,
        changeOrigin: true,
      },
      '/sub/': {
        target: masterTarget,
        changeOrigin: true,
      },
      '^/(?!@|api/|cron/|sub/|panel/|dev/|assets/|@vite/|src/|icons/|images/)[^/]+/[^/]+$': {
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
