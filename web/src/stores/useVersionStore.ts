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

  // 当前版本本地更新日志 (v1.4.0-rc.5)
  const localChangelog = `🚀 **独立订阅分享链接、标识体系简化与订阅安全防护（预览版）**
- **新增独立 1 对 N 订阅分享链接**：支持为同一订阅组按人签发独立分享短链，提供阅后即焚、总次数上限与防客户端连发宽限窗、首次拉取激活/固定时长/指定截止时间过期、提取码及门户页交互解锁与防爆破锁定、独立 IP 滑窗、客户端家族策略、隐藏上游流量/到期头、锁定目标格式、超限提示节点以及完整备份导出/导入支持。
- **增强订阅访问安全防护**：新增全局「仅允许主流代理客户端拉取」（\`subClientWhitelistOnly\`）与「拦截中国大陆云厂商/IDC IP 拉取」（\`blockCnCloudSubAccess\`）开关，强化公开订阅接口防爬虫与防滥用能力。
- **订阅组公开标识深度简化**：将原有的 \`customId\` / \`linkId\` / \`shareId\` 统一收口为单一可编辑 \`linkId\`（含数据库迁移 \`0006\` 移除冗余 \`custom_id\` 列），关闭公开订阅与预览接口的内部 UUID 回退，公开订阅页接口不再暴露内部 UUID。
- **Agent Hub 与入站配置优化**：新增 \`VLESS\` 加密密钥对生成与 \`XDrive\` 加密配置校验；将 Agent Hub 各标签页工具栏与列表卡片分离，并将路由子标签合并至卡片顶栏、Observatory 设置迁移至弹窗。
- **精简构建产物与内嵌 WebUI**：将仓库追踪的 \`web/dist/index.html\` 替换为 \`.gitkeep\` 占位并改为运行时内联兜底页，减少无关构建产物噪音。`;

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
