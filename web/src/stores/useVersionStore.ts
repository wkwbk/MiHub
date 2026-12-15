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

  // 当前版本本地更新日志 (v1.6.0-rc.1)
  const localChangelog = `🚀 **MiHub v1.6.0-rc.1：自建节点动态聚合架构、成员独立分发闭环与前端交互体验重构（预览版）**
- **彻底解耦自建节点与独立节点库（告别 \`agent:*\` 同步）**：废除将自建入站写入手工节点表的旧机制，订阅组（Profile）支持平级动态聚合「自建节点、机场订阅、独立节点与嵌套订阅组」，并内置默认身份 \`usr_owner\` 实现个人自用零配置直出；启动时自动备份并幂等执行 \`MigrateDualModeV2\` 无损迁移历史数据与备份。
- **成员独立分发与 Master↔Worker 授权闭环**：基于 \`profile_members\` 与 \`profile_shares\` 打通跨订阅组成员管理，为每位成员分配独立订阅链接、独立节点凭据、流量配额、到期时间与在线 IP 限制；通过授权矩阵 Diff 推送、统一 \`TelemetryKey\` 跨主机/入站流量归因及失效即时击穿缓存并踢下线，杜绝孤儿凭据；同步适配备份恢复、\`/api/ext/v1/*\` 开放接口与 Telegram Bot。
- **信息架构、术语收口与「自建节点」选择器重做**：5 格导航统一为「仪表盘 / 订阅管理 / 外部节点 / 自建节点 / 设置」，全局术语收敛为「服务器」「独立节点」「成员」；订阅组弹窗重构为单层折叠卡片，自建节点默认支持直勾服务器与一键全选，高级条件筛选、按单个入站挑选与实时命中预览器（\`/api/profiles/preview-self-hosted-source\`）折叠收纳。
- **多页面布局与移动端体验打磨**：移除外部节点顶部冗余提示条，对齐「订阅管理 → 成员」头部卡片与空状态视觉，仪表盘内嵌「运行日志」分类收敛为单行可横向滑动条并固定右侧诊断包导出按钮，修复空态主操作按钮与历史路由断链。`;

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
          queryFn: async () => {
            const res = await fetchGithubLatestRelease(upstreamRepo, force ? { force: true } : undefined);
            if (res && typeof res === 'object' && 'success' in res && res.success === false) {
              throw new Error(typeof res.error === 'string' && res.error ? res.error : 'Failed to check version');
            }
            return res;
          },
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
