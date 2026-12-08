import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import { fetchGithubLatestRelease } from '@/lib/api.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { readRawPreference, writeRawPreference } from '@/utils/local-preference.js';
import { APP_VERSION } from '@/config/version.js';

export interface GithubReleaseInfo {
  tag_name: string;
  html_url?: string;
  body?: string;
  name?: string;
  published_at?: string;

  [key: string]: unknown;
}

const VERSION_QUERY_STALE_MS = 60 * 60 * 1000;
const UPDATE_NOTICE_DISMISSED_KEY = 'mihub_update_notice_dismissed_version';

export const useVersionStore = defineStore('version', () => {
  const currentVersion = ref(APP_VERSION);
  const latestRelease = ref<GithubReleaseInfo | null>(null);
  const showModal = ref(false);
  const showUpdateNotice = ref(false);
  const isChecking = ref(false);
  const upstreamRepo = 'wkwbk/MiHub';

  // 当前版本本地更新日志 (v1.4.0)
  const localChangelog = `🚀 **多内核入站驱动扩展、独立订阅分享链接、全链路性能优化与架构安全加固**
- **多内核可插拔入站驱动与协议矩阵扩展**：引入多内核入站驱动注册表与能力驱动编辑器，支持声明式传输层表单、Xray \`XDrive\` 传输与原始 \`streamSettings\` JSON 补丁、VLESS 加密密钥对生成与校验；扩展 Xray（\`hysteria\`、\`masque\`）与 sing-box（\`naive\`、\`shadowtls\`、\`snell\`、\`direct\`、\`wireguard\`、\`tailscale\`、\`masque\`）入站协议，REALITY 扫描器自动排除 Cloudflare 及托管站点。
- **独立 1 对 N 订阅分享链接、访问防护与标识收口**：支持为订阅组签发独立分享短链（阅后即焚、总次数上限、首次拉取激活/限时/截止过期、提取码解锁与防爆破锁定、独立 IP 滑窗、客户端策略、隐藏流量头、锁定格式与备份恢复）；新增全局「仅允许主流代理客户端拉取」（\`subClientWhitelistOnly\`）与「拦截中国大陆云厂商/IDC IP 拉取」（\`blockCnCloudSubAccess\`）；订阅组公开标识统一收口至单一可编辑 \`linkId\`（迁移 \`0006\` 移除 \`custom_id\` 列并关闭 UUID 回退）。
- **订阅组交互重构与工作区体验统一**：主导航与路由规范化为「订阅组」（\`/profiles\`），编辑弹窗重构为 4 页签布局并统一卡片与右键菜单分享入口；同步优化日志中心顶部工作区栏、主机详情 \`v-if\` 按需挂载、移动端主机网格间距、Agent Hub 工具栏分卡、模态框滚动锁定顶栏固定与订阅卡片缓存状态。
- **Master / Worker 全链路性能调优与前端 SWR 缓存**：落地三阶段 CPU 与内存优化（SQLite 连接池与 PRAGMA、无 STW 的 \`runtime/metrics\` 采集、O(1) 环形日志缓冲、SNI Mux Linux \`splice(2)\` 零拷贝、Xray 统计纯 Go \`h2c\` gRPC、WebUI 预压缩与 \`gzip\` 复用池、订阅渲染/正则/SSE 载荷缓存、差分持久化与消除 N+1 查询）；前端引入 \`TanStack Query\` SWR 缓存与跨模块失效联动；systemd / Docker 默认启用 \`GOGC=50\`、\`GOMEMLIMIT\` 与可选 \`--pprof-listen\`，Worker 镜像补齐 \`nftables\` 与 \`iputils-tracepath\`。
- **全栈架构统一与安全并发加固**：将 Surge / Quantumult X 解析统一收口至 Go 后端并移除旧 TS 解析器；引入 \`netutil.OutboundPolicy\` 消除全局可变状态，统一 \`geoip\`、\`SafeDialContext\`、\`releaseutil\` 与 \`workerinstall\` 公共原语；修复多跳重定向敏感头剥离（含 \`X-MiHub-Secret\`）、ZIP 符号链接拦截、Windows 清理路径校验、并发锁保护及中国大陆 IP 归属地国内回退查询。`;

  function normalizeVersion(version: string | number | null | undefined): string {
    return String(version || '')
      .trim()
      .replace(/^v/i, '');
  }

  function compareVersions(
    left: string | number | null | undefined,
    right: string | number | null | undefined,
  ): number {
    const a = normalizeVersion(left)
      .split('.')
      .map((n) => parseInt(n, 10) || 0);
    const b = normalizeVersion(right)
      .split('.')
      .map((n) => parseInt(n, 10) || 0);
    const maxLen = Math.max(a.length, b.length);
    for (let i = 0; i < maxLen; i += 1) {
      const av = a[i] || 0;
      const bv = b[i] || 0;
      if (av > bv) return 1;
      if (av < bv) return -1;
    }
    return 0;
  }

  const hasUpdate = computed(() => {
    if (!latestRelease.value?.tag_name) return false;
    return compareVersions(latestRelease.value.tag_name, currentVersion.value) > 0;
  });

  function getDismissKey(releaseTag: string): string {
    return `mihub_release_notes_hidden:${normalizeVersion(currentVersion.value)}:${normalizeVersion(releaseTag)}`;
  }

  function applyReleaseState(release: GithubReleaseInfo | null | undefined, suppressModal: boolean): void {
    if (!release?.tag_name) return;
    latestRelease.value = release;
    const comparison = compareVersions(release.tag_name, currentVersion.value);

    if (comparison > 0) {
      const dismissedVersion = readRawPreference(UPDATE_NOTICE_DISMISSED_KEY);
      if (dismissedVersion !== normalizeVersion(release.tag_name)) {
        showUpdateNotice.value = true;
      }
    } else if (comparison === 0 && !suppressModal) {
      const dismissKey = getDismissKey(release.tag_name);
      if (readRawPreference(dismissKey) !== 'true') {
        showModal.value = true;
      }
    }
  }

  async function checkVersion(suppressModal = false, options: { force?: boolean } = {}): Promise<void> {
    const force = options?.force === true;
    try {
      const queryClient = resolvePiniaQueryClient();
      isChecking.value = true;
      try {
        if (force) {
          await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.githubRelease(upstreamRepo) });
        }
        const release = (await queryClient.fetchQuery({
          queryKey: QUERY_KEYS.githubRelease(upstreamRepo),
          staleTime: force ? 0 : VERSION_QUERY_STALE_MS,
          queryFn: () => fetchGithubLatestRelease(upstreamRepo, force ? { force: true } : undefined),
        })) as GithubReleaseInfo | null | undefined;

        if (release?.tag_name) {
          applyReleaseState(release, suppressModal);
        }
      } finally {
        isChecking.value = false;
      }
    } catch (error: unknown) {
      console.error('[VersionStore] Failed to check version:', error);
    }
  }

  function openModal(): void {
    showModal.value = true;
  }

  function closeModal(): void {
    showModal.value = false;
  }

  function dismissUpdateNotice(): void {
    showUpdateNotice.value = false;
    if (latestRelease.value?.tag_name) {
      const persisted = writeRawPreference(UPDATE_NOTICE_DISMISSED_KEY, normalizeVersion(latestRelease.value.tag_name));
      if (!persisted) useToastStore().showToast(t('errors.preferenceNotSaved'), 'error');
    }
  }

  function suppressUpdateModal(): void {
    if (latestRelease.value?.tag_name) {
      const persisted = writeRawPreference(getDismissKey(latestRelease.value.tag_name), 'true');
      if (!persisted) useToastStore().showToast(t('errors.preferenceNotSaved'), 'error');
    }
    showModal.value = false;
  }

  return {
    currentVersion,
    latestRelease,
    localChangelog,
    hasUpdate,
    showModal,
    showUpdateNotice,
    isChecking,
    compareVersions,
    checkVersion,
    openModal,
    closeModal,
    dismissUpdateNotice,
    suppressUpdateModal,
  };
});
