import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import { fetchGithubLatestRelease } from '@/lib/api.js';
import { QUERY_KEYS, resolvePiniaQueryClient } from '@/lib/query-client.js';
import { t } from '@/i18n/index.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { readRawPreference, writeRawPreference } from '@/utils/local-preference.js';

const rawVersion = (import.meta.env.VITE_APP_VERSION || '').trim().replace(/^v/i, '');
export const APP_VERSION = rawVersion || '0.0.0-dev';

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

  // 当前版本本地更新日志 (v1.6.0)
  const localChangelog = `🚀 **MiHub v1.6.0：以用户为中心的动态节点聚合、多 DNS/DDNS 与全量加密备份（正式版）**
- **以用户为中心的自建节点动态聚合与成员独立分发**：彻底解耦自建入站与独立节点库并废除默认 \`usr_owner\` 账号概念；订阅组四类来源卡片（自建节点 / 机场订阅 / 独立节点 / 嵌套订阅组）统一折叠交互与统计徽标，支持跨订阅组成员独立链接、节点凭据、配额/到期/在线 IP 限制及授权 Diff 实时下发。
- **主机标签体系、多 DNS 服务商 / DDNS 与原子乐观锁（OCC）**：服务器分组全面升级为「主机标签（Host Tags）」筛选体系；支持多 DNS 服务商（Cloudflare / 阿里云 / DNSPod 等）配置与 DDNS 联动，强制后端设置与资源保存原子乐观锁校验并优化 TLS 证书列表展示。
- **全量无过滤 v3 加密备份与纯净初始 Schema**：新增 Argon2id + AES-256-GCM 密码加密全量导出与原子事务恢复（覆盖全部持久化表、设置、凭据、证书 PEM 与流量历史），历史 v1/v2 备份转换统一收口至 \`internal/backup/legacy_compat.go\` 并收敛为纯净初始数据库 Schema。
- **Go 单源节点解析（SSOT）、契约统一与全仓工程加固**：确立 Go 后端作为节点解析与算子唯一事实来源并与 Golden Fixture 对齐；完成五批次全栈内部历史兼容清零与错误体/API 契约收口，并落实全仓 \`gofmt\`、Prettier 与 \`oxlint --deny-warnings\` 零警告检查。`;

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
