import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import { fetchGithubLatestRelease } from '@/lib/api/resources.js';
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

  // 当前版本本地更新日志 (v2.0.2)
  const localChangelog = `✨ **MiHub v2.0.2：全站架构洁净化重构、单事务原子恢复、Worker 真实 IP 透传与流式流量统计**
- **用户订阅出口与多短链管理**：彻底清理旧版订阅出口残余参数与占位统计字段；用户导出支持自动携带访问口令并优先使用短链，支持查看与按条删除名下多条 Sink 短链，并在口令变更、令牌轮换与删除用户时自动联动同步。
- **设置分域存储与单事务原子备份**：将两步验证（2FA）与远端备份运行状态分别独立拆分至 \`auth\` 与 \`backup_status\` 设置域（启动时自动无感迁移），消除后台定时备份引发的主设置保存冲突；备份恢复升级为单 SQLite 事务原子写入与异常完整回滚，WebDAV 切换为 RFC 4918 标准 XML 解析，机场订阅与手动节点改为显式分表仓储。
- **Worker 网络、证书与流式计费增强**：同端口 SNI 复用（\`snimux\`）迁至 \`20000+\` 非临时回环端口段并通过 PROXY Protocol v1 向后端内核透传真实客户端 IP；\`sing-box\` 改为基于 Clash API WebSocket 实时流累计短连接流量与在线 IP；Hysteria2 \`nftables\` 端口跳跃限定 \`fib daddr type local\` 避免劫持过境流量；ACME DNS-01 支持主域与泛域名多 TXT 记录同时下发校验，移除外部 \`acme.sh\` 依赖，并实现 Xray 与 \`sing-box\` 对称的结构化自签 TLS 证书按需签发。`;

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
        if (force && queryClient.getQueryState(QUERY_KEYS.githubRelease(upstreamRepo))?.fetchStatus !== 'fetching') {
          void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.githubRelease(upstreamRepo), refetchType: 'none' });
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
