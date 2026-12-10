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

  // 当前版本本地更新日志 (v1.5.0)
  const localChangelog = `✨ **MiHub v1.5.0 正式版：全链路运维闭环、多内核路由对齐、多 DNS / DDNS 自动化与全仓架构收口**
- **Agent 主机分组、多 DNS 服务商与 Worker DDNS**：新增主机自定义分组管理（\`HostGroupsModal\`）、全站统一 \`CountryFlag\` 与自托管 Windows 国旗 Emoji 兼容、两位小数精度遥测；DNS 管理与 ACME DNS-01 扩展支持阿里云 DNS 与 DNSPod，支持 Cloudflare DNS 备注/列筛选与 Worker 公网 IP 周期探测及 DDNS 自动同步；简化主机接入、主控证书自动分发与面板 TLS 复用。
- **sing-box 服务端路由对齐与规则模板增强**：服务端 sing-box 路由自动编译 \`geosite\`/\`geoip\` 为 \`.srs\` \`rule_set\` 并支持 \`regexp\`，路由模拟器按内核语义真实评测；补齐 15 个模板变量、支持自定义 Clash YAML 模板与可视规则集编辑；升级门户多客户端导入、UA 预检模拟与订阅头规范化，并支持 Agent 用户绑定自动同步订阅与托管节点保护。
- **仪表盘运维闭环、Telegram 交互与分享/在线 IP 管控**：仪表盘健康面板接入主机/证书/备份告警；Telegram Bot 新增 \`/workers\`/\`/certs\`/\`/restart\` 与 Long Polling 模式；新增定时节点探活、Worker 侧 Reality 扫描、Xray/sing-box 在线 IP 实时查看与踢下线及超限自动停用；分享支持批量停用/清理、单 IP 踢出、Sink 短链及访问日志按分享过滤。
- **正式版前安全加固与全仓架构收口**：移除 Reality 扫描协议层私网放行入参并收口至服务端 \`netutil.OutboundPolicy\`；下沉 \`ValidatePortHopping\` 并在 Worker \`nftables\` 渲染与备份导入时强制校验；补齐阿里云 DNS 凭据导入回填与 \`profile_short_links\` 备份恢复；统一 \`httpx\` 错误信封、Telegram Bot 客户端、Release 下载与 sing-box SHA2-256 校验、路由匹配原语，并将前端内核能力目录收口为 Go 注册表自动生成 SSOT + 防漂移门禁。`;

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
