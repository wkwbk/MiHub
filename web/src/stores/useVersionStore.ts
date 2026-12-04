import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import { fetchGithubLatestRelease } from '@/lib/api.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { readPreference, readRawPreference, writePreference, writeRawPreference } from '@/utils/local-preference.js';
import { APP_VERSION } from '@/config/version.js';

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
  const currentVersion = ref(APP_VERSION);
  const latestRelease = ref<GithubReleaseInfo | null>(null);
  const showModal = ref(false);
  const showUpdateNotice = ref(false);
  const isChecking = ref(false);
  const upstreamRepo = 'wkwbk/MiHub';

  // 当前版本本地更新日志 (v1.2.0)
  const localChangelog = `✨ **sing-box / Xray 双核探测与多版本内核管理、统一日志中心与 Telegram 交互升级**
- **双核真协议探测与自动分流**：新增 Xray 探测引擎（支持 \`VLESS + XHTTP\`、Xray 格式 \`ECH\`、\`KCP\`），按协议与传输特性自动分流至 \`sing-box\` 或 \`xray\`，诊断弹窗支持手动切换探测引擎，Master Docker 镜像同步内置双核。
- **WebUI 多版本内核管理**：支持 \`sing-box\` / \`xray\` 在线拉取 Release（含 Pre-Release 开关）、一键下载启用、版本切换与删除，支持配置 GitHub Token 与下载代理前缀，并完善多级内核查找与 Windows 无黑框执行。
- **统一日志系统与诊断导出**：新增 \`slog\` 统一日志、WebUI 日志中心、Worker 按需实时日志、安全审计日志与脱敏诊断包（\`.zip\`）导出。
- **Telegram 交互与订阅体验完善**：新增 Telegram 内联键盘交互菜单、订阅访问通知与 IP 归属地日志，优化订阅拉取冷却与前端加载性能。`;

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
