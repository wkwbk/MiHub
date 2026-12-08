<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import type { ExternalApiConfig, ExternalApiToken } from '@/core/types.js';
import { AlertTriangle, Archive, Loader2, Lock, ScrollText } from '@lucide/vue';
import { downloadLocalSqliteBackup, type LocalBackupExportParams } from '@/lib/api.js';
import { request } from '@/lib/http.js';
import { API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { Button } from '@/components/ui/button/index.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SecretInput from '@/components/settings/SecretInput.vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import AdminPasswordCard from '@/components/settings/sections/AdminPasswordCard.vue';
import PanelTlsSettingsCard from '@/components/settings/sections/PanelTlsSettingsCard.vue';
import TwoFactorSettingsCard from '@/components/settings/sections/TwoFactorSettingsCard.vue';
import { useI18n } from '@/i18n/index.js';
import type { BackupScope } from '@/composables/useBackupLogic.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { extractErrorMessage } from '@/utils/error-handler.js';
import { downloadBlobFile, downloadJsonFile } from '@/utils/import-file.js';
import { buildPanelPath } from '@/utils/panel-path.js';
import type { PendingImportSummary } from '@/components/agents/types.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const props = defineProps<{
  settings: AppSettingsConfig;
  exportBackup?: ((options?: BackupScope | LocalBackupExportParams) => unknown) | undefined;
  importBackup?: (() => unknown) | undefined;
  handleReset?: (() => unknown) | undefined;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const exportIncludeSettings = ref(false);
const downloadingSqlite = ref(false);

const onExportBackup = () =>
  props.exportBackup?.({
    scope: exportIncludeSettings.value ? 'dataAndSettings' : 'dataOnly',
  });
const onImportBackup = () => props.importBackup?.();
const onHandleReset = () => props.handleReset?.();

async function handleDownloadSqliteBackup(): Promise<void> {
  if (downloadingSqlite.value) return;
  downloadingSqlite.value = true;
  try {
    const { blob, filename } = await downloadLocalSqliteBackup();
    downloadBlobFile(blob, filename || 'mihub-backup.db.gz');
    showToast(t('systemSettings.sqliteBackupSuccess'), 'success');
  } catch (err: unknown) {
    showToast(
      t('systemSettings.sqliteBackupFailedWithMessage', {
        message: extractErrorMessage(err, t('systemSettings.sqliteBackupFailed')),
      }),
      'error',
    );
  } finally {
    downloadingSqlite.value = false;
  }
}

const { showToast } = useToastStore();
const { t } = useI18n();
const router = useRouter();

function openLogsCenter(): void {
  const target = buildPanelPath('/logs');
  if (router) {
    void router.push(target);
  } else if (typeof window !== 'undefined') {
    window.location.assign(target);
  }
}

const normalizeExternalApi = (raw?: Partial<ExternalApiConfig> | null): ExternalApiConfig => {
  const tokens: ExternalApiToken[] =
    Array.isArray(raw?.tokens) && raw.tokens.length > 0
      ? raw.tokens.map((item, index) => ({
          ...(typeof item?.id === 'string' && item.id.trim() ? { id: item.id.trim() } : {}),
          name: String(item?.name ?? '').trim() || `token-${index + 1}`,
          token: String(item?.token ?? '').trim(),
          ...(item?.hasToken ? { hasToken: true } : {}),
          ...(typeof item?.tokenPreview === 'string' && item.tokenPreview.trim()
            ? { tokenPreview: item.tokenPreview.trim() }
            : {}),
        }))
      : [{ name: 'default', token: '' }];

  return {
    enabled: Boolean(raw?.enabled),
    tokens,
  };
};

const externalApi = computed<ExternalApiConfig>(() => normalizeExternalApi(props.settings?.externalApi));
const primaryToken = computed<ExternalApiToken>(() => externalApi.value.tokens[0] || { name: 'default', token: '' });
const lastEditedExternalToken = ref('');
const savedSessionExternalToken = ref('');

watch(
  () => primaryToken.value.token,
  (next, prev) => {
    const nextTrimmed = (next || '').trim();
    const prevTrimmed = (prev || '').trim();
    if (!nextTrimmed && prevTrimmed && primaryToken.value.hasToken && lastEditedExternalToken.value === prevTrimmed) {
      savedSessionExternalToken.value = prevTrimmed;
      lastEditedExternalToken.value = '';
    }
  },
);

watch(
  () => primaryToken.value.hasToken,
  (hasToken) => {
    if (!hasToken) {
      savedSessionExternalToken.value = '';
    }
  },
);

const externalApiTokenStatusText = computed(() => {
  if (!primaryToken.value.hasToken) return '';
  const preview = primaryToken.value.tokenPreview?.trim();
  return preview
    ? `${t('systemSettings.externalApiTokenSaved')} · ${preview}`
    : t('systemSettings.externalApiTokenSaved');
});

const updateExternalApi = (patch: Partial<ExternalApiConfig>): void => {
  emit('update:settings', {
    ...props.settings,
    externalApi: {
      ...externalApi.value,
      ...patch,
    },
  });
};

const updatePrimaryToken = (patch: Partial<ExternalApiToken>): void => {
  if (typeof patch.token === 'string') {
    lastEditedExternalToken.value = patch.token.trim();
  }
  const nextTokens = [...externalApi.value.tokens];
  nextTokens[0] = {
    ...primaryToken.value,
    ...patch,
  };
  updateExternalApi({ tokens: nextTokens });
};

const buildExternalApiToken = (): string => {
  if (globalThis.crypto?.getRandomValues) {
    const bytes = new Uint8Array(18);
    globalThis.crypto.getRandomValues(bytes);
    return Array.from(bytes, (value) => value.toString(16).padStart(2, '0')).join('');
  }
  return `${Math.random().toString(36).slice(2)}${Math.random().toString(36).slice(2)}`;
};

const handleGenerateExternalApiToken = (): void => {
  updatePrimaryToken({ token: buildExternalApiToken() });
  showToast(t('systemSettings.externalApiTokenGenerated'), 'success');
};

const handleCopyExternalApiToken = async (): Promise<void> => {
  const token = (primaryToken.value.token || '').trim() || savedSessionExternalToken.value;
  if (!token) {
    showToast(
      primaryToken.value.hasToken
        ? t('systemSettings.externalApiTokenRedactedCopyHint')
        : t('systemSettings.externalApiTokenEmpty'),
      primaryToken.value.hasToken ? 'info' : 'error',
    );
    return;
  }

  const copied = await copyTextToClipboard(token);
  showToast(
    copied ? t('systemSettings.externalApiTokenCopied') : t('systemSettings.copyFailedManual'),
    copied ? 'success' : 'error',
  );
};

// Agent Hub state export / import
const exportingAgentState = ref(false);
const importingAgentState = ref(false);
const importConfirmModalOpen = ref(false);
const agentStateFileInputRef = ref<HTMLInputElement | null>(null);
const pendingImportPayload = ref<Record<string, unknown> | null>(null);
const pendingImportSummary = ref<PendingImportSummary | null>(null);

async function exportMasterState(): Promise<void> {
  if (exportingAgentState.value) return;
  exportingAgentState.value = true;
  try {
    const res = await request<Record<string, unknown>>(API_ENDPOINTS.AGENT_STATE_EXPORT);
    const now = new Date();
    const pad = (n: number) => String(n).padStart(2, '0');
    const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`;
    downloadJsonFile(res, `master-state-${stamp}.json`);
    showToast(t('systemSettings.agentStateExportSuccess'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), 'error');
  } finally {
    exportingAgentState.value = false;
  }
}

function triggerAgentImport(): void {
  agentStateFileInputRef.value?.click();
}

async function handleImportAgentStateFile(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (!file) return;
  try {
    const parsed = JSON.parse(await file.text()) as Record<string, unknown>;
    const candidate =
      parsed &&
      typeof parsed === 'object' &&
      parsed.state &&
      typeof parsed.state === 'object' &&
      !Array.isArray(parsed.state)
        ? (parsed.state as Record<string, unknown>)
        : null;
    const workersMap = candidate?.workers;
    const inboundsMap = candidate?.inbounds;
    if (
      !candidate ||
      ((!workersMap || typeof workersMap !== 'object' || Array.isArray(workersMap)) &&
        (!inboundsMap || typeof inboundsMap !== 'object' || Array.isArray(inboundsMap)))
    ) {
      showToast(t('systemSettings.agentStateInvalidFile'), 'error');
      if (input) input.value = '';
      return;
    }
    pendingImportPayload.value = parsed;
    pendingImportSummary.value = {
      filename: file.name,
      workersCount: workersMap && typeof workersMap === 'object' ? Object.keys(workersMap).length : 0,
      inboundsCount: inboundsMap && typeof inboundsMap === 'object' ? Object.keys(inboundsMap).length : 0,
      exportedAt: typeof parsed.exportedAt === 'string' ? parsed.exportedAt : undefined,
    };
    importConfirmModalOpen.value = true;
  } catch (err) {
    showToast(
      t('systemSettings.agentStateParseFailed', { message: err instanceof Error ? err.message : String(err) }),
      'error',
    );
    if (input) input.value = '';
  }
}

async function confirmImportAgentState(): Promise<void> {
  if (!pendingImportPayload.value || importingAgentState.value) return;
  importingAgentState.value = true;
  try {
    const res = await request<{ success: boolean; workersCount?: number; inboundsCount?: number; error?: string }>(
      API_ENDPOINTS.AGENT_STATE_IMPORT,
      { method: 'POST', body: JSON.stringify(pendingImportPayload.value) },
    );
    if (res.success) {
      importConfirmModalOpen.value = false;
      pendingImportPayload.value = null;
      pendingImportSummary.value = null;
      if (agentStateFileInputRef.value) agentStateFileInputRef.value.value = '';
      showToast(
        t('systemSettings.agentStateImportSuccess', {
          workers: res.workersCount ?? 0,
          inbounds: res.inboundsCount ?? 0,
        }),
        'success',
      );
    } else {
      showToast(res.error || t('systemSettings.agentStateImportFailed'), 'error');
    }
  } catch (err) {
    showToast(err instanceof Error ? err.message : String(err), 'error');
  } finally {
    importingAgentState.value = false;
  }
}
</script>

<template>
  <div class="space-y-4">
    <!-- 修改管理员密码 -->
    <AdminPasswordCard />

    <!-- 两步验证 (2FA TOTP) -->
    <TwoFactorSettingsCard />

    <!-- 面板 HTTPS 与自定义证书 -->
    <PanelTlsSettingsCard />

    <!-- 系统日志中心入口 -->
    <SettingCard :description="t('systemSettings.logsCenterDesc')" :title="t('systemSettings.logsCenterTitle')">
      <template #icon>
        <ScrollText class="h-4 w-4" />
      </template>
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <p class="text-xs text-fg-muted leading-relaxed">
          {{ t('systemSettings.logsCenterHint') }}
        </p>
        <Button
          class="shrink-0"
          data-testid="open-logs-center-btn"
          size="sm"
          type="button"
          variant="secondary"
          @click="openLogsCenter"
        >
          {{ t('systemSettings.logsCenterOpenBtn') }}
        </Button>
      </div>
    </SettingCard>

    <!-- 外部管理 API -->
    <SettingCard :description="t('systemSettings.externalApiDesc')" :title="t('systemSettings.externalApiTitle')">
      <template #icon>
        <Lock class="h-4 w-4" />
      </template>
      <template #actions>
        <Switch
          :model-value="Boolean(externalApi.enabled)"
          @update:model-value="updateExternalApi({ enabled: Boolean($event) })"
        />
      </template>

      <div class="space-y-4">
        <div class="flex items-center gap-1.5">
          <code class="rounded border border-line bg-inset px-2 py-0.5 text-xs font-mono text-fg-muted"
            >/api/ext/v1</code
          >
          <SettingHelpTip :content="t('systemSettings.externalApiHint')" />
        </div>

        <div class="grid gap-4 md:grid-cols-2">
          <div>
            <Label class="mb-1.5">{{ t('systemSettings.externalApiTokenName') }}</Label>
            <Input
              :model-value="primaryToken.name"
              :placeholder="t('systemSettings.externalApiTokenNamePlaceholder')"
              @update:model-value="updatePrimaryToken({ name: String($event ?? '') })"
            />
          </div>
          <SecretInput
            :label="t('systemSettings.externalApiTokenValue')"
            :model-value="primaryToken.token"
            :placeholder="
              primaryToken.hasToken
                ? t('systemSettings.externalApiTokenSavedPlaceholder')
                : t('systemSettings.externalApiTokenValuePlaceholder')
            "
            :status-text="externalApiTokenStatusText"
            input-id="external-api-token-input"
            status-test-id="external-api-token-status"
            @update:model-value="updatePrimaryToken({ token: String($event ?? '') })"
          />
        </div>

        <div class="flex flex-wrap gap-2.5">
          <Button size="sm" type="button" variant="primary" @click="handleGenerateExternalApiToken">
            {{ t('systemSettings.externalApiGenerateToken') }}
          </Button>
          <Button size="sm" type="button" variant="secondary" @click="handleCopyExternalApiToken">
            {{ t('systemSettings.externalApiCopyToken') }}
          </Button>
        </div>
      </div>
    </SettingCard>

    <!-- 备份与恢复 -->
    <SettingCard :title="t('systemSettings.backupRestoreTitle')">
      <template #icon>
        <Archive class="h-4 w-4" />
      </template>

      <div class="divide-y divide-line-subtle">
        <div class="space-y-2.5 pb-3.5">
          <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="text-sm font-medium text-fg">{{ t('systemSettings.panelBackupLabel') }}</span>
              <SettingHelpTip :content="t('systemSettings.backupRestoreDesc')" />
            </div>
            <div class="flex flex-wrap items-center gap-2 shrink-0">
              <Button
                data-testid="export-panel-backup-btn"
                size="sm"
                type="button"
                variant="primary"
                @click="onExportBackup"
              >
                {{ t('systemSettings.exportBackup') }}
              </Button>
              <Button
                data-testid="import-panel-backup-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="onImportBackup"
              >
                {{ t('systemSettings.importBackup') }}
              </Button>
            </div>
          </div>
          <div class="flex flex-wrap items-center gap-x-5 gap-y-2 text-xs text-fg-muted">
            <label class="inline-flex items-center gap-1.5 cursor-pointer select-none">
              <input
                v-model="exportIncludeSettings"
                class="h-3.5 w-3.5 rounded border-line accent-fg cursor-pointer"
                data-testid="local-export-include-settings"
                type="checkbox"
              />
              <span>{{ t('systemSettings.exportIncludeSettings') }}</span>
            </label>
          </div>
        </div>

        <div class="flex flex-col gap-3 py-3.5 sm:flex-row sm:items-center sm:justify-between">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="text-sm font-medium text-fg">{{ t('systemSettings.agentStateBackupLabel') }}</span>
            <SettingHelpTip :content="t('systemSettings.agentStateBackupDesc')" />
          </div>
          <div class="flex flex-wrap items-center gap-2 shrink-0">
            <Button
              :disabled="exportingAgentState"
              data-testid="export-agent-state-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="exportMasterState"
            >
              {{
                exportingAgentState
                  ? t('systemSettings.agentStateExportingBtn')
                  : t('systemSettings.agentStateExportBtn')
              }}
            </Button>
            <Button
              :disabled="importingAgentState"
              data-testid="import-agent-state-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="triggerAgentImport"
            >
              {{
                importingAgentState
                  ? t('systemSettings.agentStateImportingBtn')
                  : t('systemSettings.agentStateImportBtn')
              }}
            </Button>
          </div>
        </div>

        <div class="flex flex-col gap-3 pt-3.5 sm:flex-row sm:items-center sm:justify-between">
          <div class="min-w-0 space-y-0.5">
            <div class="flex items-center gap-1.5">
              <span class="text-sm font-medium text-fg">{{ t('systemSettings.sqliteBackupLabel') }}</span>
              <SettingHelpTip :content="t('systemSettings.sqliteBackupDesc')" tone="warning" />
            </div>
            <p class="text-xs text-fg-subtle">{{ t('systemSettings.sqliteBackupShortHint') }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-2 shrink-0">
            <Button
              :disabled="downloadingSqlite"
              data-testid="download-sqlite-backup-btn"
              size="sm"
              type="button"
              variant="secondary"
              @click="handleDownloadSqliteBackup"
            >
              <Loader2 v-if="downloadingSqlite" class="h-3.5 w-3.5 animate-spin shrink-0" />
              <span>{{
                downloadingSqlite
                  ? t('systemSettings.sqliteBackupDownloadingBtn')
                  : t('systemSettings.sqliteBackupDownloadBtn')
              }}</span>
            </Button>
          </div>
        </div>
      </div>

      <input
        ref="agentStateFileInputRef"
        accept="application/json,.json"
        class="hidden"
        type="file"
        @change="handleImportAgentStateFile"
      />
    </SettingCard>

    <Dialog v-model:open="importConfirmModalOpen">
      <DialogContent :aria-describedby="undefined" size="md">
        <DialogHeader>
          <DialogTitle>{{ t('systemSettings.agentStateImportTitle') }}</DialogTitle>
        </DialogHeader>
        <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
          <div class="space-y-3 text-xs">
            <div class="modal-section-card rounded-md p-3.5 space-y-1.5 font-mono">
              <div class="text-fg">
                {{ t('systemSettings.agentStateImportFilename', { name: pendingImportSummary?.filename || '' }) }}
              </div>
              <div class="text-fg-muted">
                {{
                  t('systemSettings.agentStateImportCounts', {
                    workers: pendingImportSummary?.workersCount ?? 0,
                    inbounds: pendingImportSummary?.inboundsCount ?? 0,
                  })
                }}
              </div>
              <div v-if="pendingImportSummary?.exportedAt" class="text-fg-muted">
                {{ t('systemSettings.agentStateImportExportedAt', { time: pendingImportSummary.exportedAt }) }}
              </div>
            </div>
            <div class="callout-danger">
              {{ t('systemSettings.agentStateImportWarning') }}
            </div>
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="secondary" @click="importConfirmModalOpen = false">
            {{ t('systemSettings.agentStateImportCancel') }}
          </Button>
          <Button :disabled="importingAgentState" type="button" variant="danger" @click="confirmImportAgentState">
            <Loader2 v-if="importingAgentState" class="h-3.5 w-3.5 animate-spin shrink-0" />
            <span>{{ t('systemSettings.agentStateImportConfirm') }}</span>
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <!-- 危险区域 -->
    <SettingCard :description="t('systemSettings.dangerZoneDesc')" :title="t('systemSettings.dangerZoneTitle')" danger>
      <template #icon>
        <AlertTriangle class="h-4 w-4 text-status-danger" />
      </template>

      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div class="space-y-1">
          <h4 class="text-sm font-medium text-fg">
            {{ t('systemSettings.factoryResetTitle') }}
          </h4>
          <p class="text-xs text-fg-muted leading-relaxed">
            <span v-html="t('systemSettings.factoryResetDesc')"></span>
          </p>
        </div>
        <div class="shrink-0">
          <Button size="sm" type="button" variant="danger" @click="onHandleReset">
            {{ t('systemSettings.factoryResetTitle') }}
          </Button>
        </div>
      </div>
    </SettingCard>
  </div>
</template>
