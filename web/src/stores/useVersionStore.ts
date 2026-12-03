import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import { fetchGithubLatestRelease } from '@/lib/api.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { readPreference, readRawPreference, writePreference, writeRawPreference } from '@/utils/local-preference.js';
import packageJson from '../../package.json';

export interface GithubReleaseInfo {
  tag_name: string;
  html_url?: string;
  body?: string;
  name?: string;
  published_at?: string;
  [key: string]: unknown;
}

interface CachedReleaseEntry {
  checkedAt: number;
  release: GithubReleaseInfo;
}

const RELEASE_CACHE_KEY = 'mihub_latest_release_cache';
const RELEASE_CACHE_TTL_MS = 60 * 60 * 1000;
const UPDATE_NOTICE_DISMISSED_KEY = 'mihub_update_notice_dismissed_version';

export const useVersionStore = defineStore('version', () => {
  const currentVersion = ref(packageJson.version);
  const latestRelease = ref<GithubReleaseInfo | null>(null);
  const showModal = ref(false);
  const showUpdateNotice = ref(false);
  const isChecking = ref(false);
  const upstreamRepo = 'wkwbk/MiHub';

  // 当前版本本地更新日志 (v1.1.0)
  const localChangelog = `✨ **Cloudflare R2 备份恢复、统一通知渠道与交互式 Telegram Bot、全面体验与架构升级**
- **Cloudflare R2 对象存储备份**：新增 S3 兼容 Cloudflare R2 备份与恢复能力，支持定时备份、手动上传与一键还原，完善多端数据容灾方案。
- **统一通知渠道与交互式 Telegram Bot**：重构并统一通知中心，集成交互式 Telegram Bot 指令与告警推送，覆盖订阅、节点与 Agent 运维通知。
- **UI 一致性与移动端体验升级**：统一 \`Tabs\`、语义状态 Token、卡片阴影与 Toast 浮层视觉；将 Agent Hub 告警/Cloudflare 凭据/备份迁移至设置页，消除异步首屏闪烁，全面修复移动端布局错位，并补齐 i18n 静态键契约校验。
- **性能优化与桌面端加固**：图标转换为 \`WebP\` 并懒加载，优化前端分包与 Gzip 静态资源分发；Windows 桌面端嵌入窗口图标、修复 WebView2 排版并新增启动失败日志与原生错误弹窗。
- **后端安全、并发与架构重构**：加固并发锁、\`SafeFetch\` 重定向安全、退出登录状态清理与部署脚本；合并 SQLite 迁移、优化查询索引、拆分大型 Go/Vue 模块并清理历史兼容垫片。`;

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

  function readCachedRelease(now: number): GithubReleaseInfo | null {
    const cached = readPreference(
      RELEASE_CACHE_KEY,
      (value: unknown): CachedReleaseEntry | undefined => {
        if (!value || typeof value !== 'object') return undefined;
        const candidate = value as { checkedAt?: unknown; release?: unknown };
        if (typeof candidate.checkedAt !== 'number' || !Number.isFinite(candidate.checkedAt)) return undefined;
        if (!candidate.release || typeof candidate.release !== 'object') return undefined;
        const release = candidate.release as { tag_name?: unknown };
        if (typeof release.tag_name !== 'string' || !release.tag_name) return undefined;
        return {
          checkedAt: candidate.checkedAt,
          release: candidate.release as GithubReleaseInfo,
        };
      },
      null,
    ) as CachedReleaseEntry | null;
    if (!cached) return null;
    if (now - cached.checkedAt >= RELEASE_CACHE_TTL_MS) return null;
    return cached.release;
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
      const now = Date.now();
      if (!force) {
        const cachedRelease = readCachedRelease(now);
        if (cachedRelease) {
          applyReleaseState(cachedRelease, suppressModal);
          return;
        }
      }

      const queryClient = resolvePiniaQueryClient();
      isChecking.value = true;
      try {
        if (force) {
          await queryClient.invalidateQueries({ queryKey: QUERY_KEYS.githubRelease(upstreamRepo) });
        }
        const release = (await queryClient.fetchQuery({
          queryKey: QUERY_KEYS.githubRelease(upstreamRepo),
          staleTime: force ? 0 : RELEASE_CACHE_TTL_MS,
          queryFn: () => fetchGithubLatestRelease(upstreamRepo),
        })) as GithubReleaseInfo | null | undefined;

        if (release?.tag_name) {
          writePreference(RELEASE_CACHE_KEY, {
            checkedAt: now,
            release,
          });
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
