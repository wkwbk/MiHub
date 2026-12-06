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

  // 当前版本本地更新日志 (v1.3.0)
  const localChangelog = `✨ **双模 WebSocket 实时协同、SSE 状态推送、主机管理全面焕新与全栈性能优化**
- **Master–Worker 双模 WebSocket 长连接与安全 Listen TLS**：全面升级 Master 与 Worker 通信为双向 WebSocket 长连接（支持节点反连 Pull 与主控直连 Dial 模式），新增 Listen 模式零配置自签证书与 ACME 自动签发 TLS，默认 3 秒遥测频率并支持在线移除主机与吊销重连。
- **Agent Hub SSE 实时推送与统一主从视图**：用 SSE 实时推送替代 5 秒轮询；重构主机管理为桌面与移动端统一的「响应式多列主机网格 + 详情切换视图（支持返回与前后切机）」，新增统一 \`Select\` 排序下拉、主机列表与日志中心横向滑动标签栏铺平体验。
- **隐私脱敏与接入体验升级**：隐藏 IP 模式升级为高斯模糊脱敏（保留复制能力），接入主机弹窗精简文案并统一使用信息提示气泡，同步完善 Docker Compose 与 systemd 示例配置。
- **后端并发安全与热路径性能强化**：修复 Master 优雅关机 SSE 阻塞、HTTPS 重载竞态、Worker Listen 会话切换竞态及内存映射清理边界；重构正则过滤/重命名预编译与 DoH 并发探测，系统日志下载改为流式传输。
- **前端首屏分包与代码精简**：拆解 \`app-core\` 首屏依赖图（独立 \`cn\` 工具、按需加载 Agent Hub / 日志中心 / 门户 / 2FA 二维码等重型弹窗与面板），清理历史冗余代码、遗留属性与无效多语言词条。`;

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
