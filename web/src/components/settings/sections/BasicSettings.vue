<script lang="ts" setup>
import type { TokenAutoRotateConfig } from '@/core/types.js';
import { Globe, Info, RefreshCw, RotateCw, Settings, SlidersHorizontal } from '@lucide/vue';
import SettingCard from '@/components/settings/SettingCard.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group/index.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';
import { computed, inject, reactive, ref, watch } from 'vue';
import { getActivePinia } from 'pinia';
import { useToastStore } from '@/stores/useToastStore.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { resolveComponentQueryClient } from '@/lib/query-client.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { syncSettingsSnapshotToCache } from '@/queries/useAppDataQueries.js';
import { rotateMyToken } from '@/lib/api.js';
import { useI18n } from '@/i18n/index.js';
import {
  getPathRootSegment,
  isReservedPanelPath,
  isReservedSubPath,
  normalizeSubPath,
} from '@/core/domain/reserved-paths.js';
import { getPanelDashboardPath, normalizePanelBasePath } from '@/utils/panel-path.js';
import { SETTINGS_SERVER_SYNC_KEY } from '@/constants/settings-sync.js';
import type { DisguiseConfig } from '@/composables/useSettingsLogic.js';
import { extractErrorMessage } from '@/utils/error-handler.js';

const props = defineProps<{
  settings: AppSettingsConfig;
  disguiseConfig: DisguiseConfig;
  highlightedFocusId?: string;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
  'update:disguiseConfig': [value: DisguiseConfig];
}>();

const { showToast } = useToastStore();
const { t } = useI18n();
const capturedQueryClient = getActivePinia() ? resolveComponentQueryClient() : null;
const syncPersistedSettings = inject(SETTINGS_SERVER_SYNC_KEY, null);

const hasInvalidTokenChars = (value: string) => /[\s/?#]/.test(value);

const patchSettings = (patch: Partial<AppSettingsConfig>): void => {
  emit('update:settings', {
    ...props.settings,
    ...patch,
  });
};

const patchDisguiseConfig = (patch: Partial<DisguiseConfig>): void => {
  emit('update:disguiseConfig', {
    ...props.disguiseConfig,
    ...patch,
  });
};

const tokenAutoRotate = computed<TokenAutoRotateConfig>(() => {
  const current = props.settings?.tokenAutoRotate;
  return {
    enabled: current?.enabled ?? false,
    intervalDays: current?.intervalDays ?? 2,
    lastRotatedAt: current?.lastRotatedAt ?? null,
  };
});

const patchTokenAutoRotate = (patch: Partial<TokenAutoRotateConfig>): void => {
  patchSettings({
    tokenAutoRotate: {
      ...tokenAutoRotate.value,
      ...patch,
    },
  });
};

const generateUuidToken = () => {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  globalThis.crypto?.getRandomValues?.(bytes);
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
};

const handleGenerateToken = (field: 'myToken' | 'profileToken') => {
  patchSettings({ [field]: generateUuidToken() });
  showToast(t('settings.tokenGenerated'), 'success');
};

const isRotatingNow = ref(false);
const formattedLastRotated = computed(() => {
  const raw = tokenAutoRotate.value.lastRotatedAt;
  if (!raw) return '';
  const ts = Date.parse(raw);
  return Number.isFinite(ts) ? new Date(ts).toLocaleString() : raw;
});

const handleRotateTokenNow = async () => {
  if (isRotatingNow.value) return;
  isRotatingNow.value = true;
  try {
    const res = await rotateMyToken();
    if (res?.success && res.data?.myToken) {
      const nextLastRotatedAt = res.data.rotatedAt || new Date().toISOString();
      if (syncPersistedSettings) {
        syncPersistedSettings({
          myToken: res.data.myToken,
          tokenAutoRotate: {
            lastRotatedAt: nextLastRotatedAt,
          },
          ...(typeof res.data.configVersion === 'number' ? { configVersion: res.data.configVersion } : {}),
        });
      } else {
        const nextTokenAutoRotate: TokenAutoRotateConfig = {
          ...tokenAutoRotate.value,
          lastRotatedAt: nextLastRotatedAt,
        };
        const rotatedPatch: Partial<AppSettingsConfig> = {
          myToken: res.data.myToken,
          tokenAutoRotate: nextTokenAutoRotate,
          ...(typeof res.data.configVersion === 'number' ? { configVersion: res.data.configVersion } : {}),
        };
        patchSettings(rotatedPatch);
        if (getActivePinia()) {
          useSettingsStore().updateConfig(rotatedPatch);
          syncSettingsSnapshotToCache(capturedQueryClient || resolveComponentQueryClient(), rotatedPatch);
        }
      }
      showToast(
        res.data.notified ? t('settings.rotateTokenNowSuccessNotified') : t('settings.rotateTokenNowSuccess'),
        'success',
      );
    } else {
      showToast(t('settings.rotateTokenNowFailed'), 'error');
    }
  } catch (err) {
    showToast(extractErrorMessage(err, t('settings.rotateTokenNowFailed')), 'error');
  } finally {
    isRotatingNow.value = false;
  }
};

const effectivePanelBaseForCheck = computed(() => normalizePanelBasePath(props.settings.panelBasePath));
const effectiveSubPathForCheck = computed(() => normalizeSubPath(props.settings.profileToken, 'sub'));

const hasPanelSubPathCollision = computed(() => {
  const panelRoot = getPathRootSegment(effectivePanelBaseForCheck.value);
  const subRoot = getPathRootSegment(effectiveSubPathForCheck.value);
  return Boolean(panelRoot && subRoot && panelRoot === subRoot);
});

const panelBasePathError = computed(() => {
  const value = props.settings.panelBasePath;
  if (!value) return '';

  if (/[^a-zA-Z0-9-_/]/.test(value) || value.includes('//')) {
    return t('settings.reservedPathChars');
  }

  if (isReservedPanelPath(value)) {
    return t('settings.reservedPathCustomLogin', { path: getPathRootSegment(value) });
  }

  if (hasPanelSubPathCollision.value) {
    return t('settings.panelPathConflictsWithSubPath');
  }

  return '';
});

const panelPreviewBase = computed(() => effectivePanelBaseForCheck.value);
const panelPreviewDashboard = computed(() => getPanelDashboardPath(panelPreviewBase.value));

const myTokenError = computed(() => {
  const value = props.settings.myToken;
  if (!value) return '';

  return hasInvalidTokenChars(value) ? t('settings.reservedTokenChars') : '';
});

const profileTokenError = computed(() => {
  const value = props.settings.profileToken;
  if (!value) return '';

  if (hasInvalidTokenChars(value)) {
    return t('settings.reservedTokenChars');
  }

  if (isReservedSubPath(value)) {
    return t('settings.reservedPathProfileToken');
  }

  if (hasPanelSubPathCollision.value) {
    return t('settings.panelPathConflictsWithSubPath');
  }

  return '';
});

// 监听自定义管理后台基路径，保留输入并通过提示引导修正
watch(
  () => props.settings.panelBasePath,
  (val) => {
    if (!val) return;

    // 仅允许字母、数字、下划线、中划线和斜杠
    const sanitized = val.replace(/[^a-zA-Z0-9-_/]/g, '');

    if (sanitized !== val) {
      patchSettings({ panelBasePath: sanitized });
      showToast(t('settings.reservedPathCharsToast'), 'warning');
    }
  },
);

watch(
  () => props.settings.myToken,
  (val) => {
    if (!val) return;
    if (hasInvalidTokenChars(val)) {
      showToast(t('settings.reservedTokenChars'), 'error');
    }
  },
);

watch(
  () => props.settings.profileToken,
  (val) => {
    if (!val) return;
    if (hasInvalidTokenChars(val)) {
      showToast(t('settings.reservedTokenChars'), 'error');
      return;
    }
    if (isReservedSubPath(val)) {
      showToast(t('settings.reservedPathProfileToken'), 'error');
    }
  },
);

const createIntervalControl = ({
  get,
  set,
  defaultValue,
  quickValues,
  min,
  max = Number.POSITIVE_INFINITY,
}: {
  get: () => number | undefined;
  set: (val: number) => void;
  defaultValue?: number;
  quickValues: number[];
  min: number;
  max?: number;
}) => {
  const readValue = () => (defaultValue !== undefined ? (get() ?? defaultValue) : get());
  const isCustom = computed(() => !quickValues.includes(Number(readValue())));
  const customInput = ref(isCustom.value ? String(readValue() ?? '') : '');

  watch(get, (val) => {
    if (quickValues.includes(Number(val))) {
      customInput.value = '';
    } else if (val !== undefined && val !== null) {
      customInput.value = String(val);
    }
  });

  const onInput = (event: Event) => {
    const raw = (event.target as HTMLInputElement).value;
    customInput.value = raw;
    const parsed = Number.parseInt(raw, 10);
    if (!Number.isNaN(parsed) && parsed >= min) {
      set(Math.min(max, parsed));
    }
  };

  const onBlur = () => {
    const parsed = Number.parseInt(customInput.value, 10);
    if (customInput.value === '' || Number.isNaN(parsed)) {
      customInput.value = isCustom.value ? String(readValue()) : '';
      return;
    }
    const clamped = Math.min(max, Math.max(min, parsed));
    set(clamped);
    customInput.value = String(clamped);
  };

  return reactive({
    isCustom,
    customInput,
    min,
    max: Number.isFinite(max) ? max : undefined,
    readValue,
    setValue: set,
    onInput,
    onBlur,
  });
};

const intervalControls = [
  {
    key: 'autoUpdate',
    titleKey: 'settings.autoUpdateInterval',
    descKey: 'settings.autoUpdateDesc',
    unitKey: 'settings.minutes',
    quickOptions: [
      { value: 0, labelKey: 'settings.disabledOption' },
      { value: 30, labelKey: 'settings.option30Minutes' },
      { value: 60, labelKey: 'settings.option1Hour' },
      { value: 360, labelKey: 'settings.option6Hours' },
      { value: 720, labelKey: 'settings.option12Hours' },
      { value: 1440, labelKey: 'settings.option24Hours' },
    ],
    control: createIntervalControl({
      get: () => props.settings.autoUpdateInterval,
      set: (val) => patchSettings({ autoUpdateInterval: val }),
      quickValues: [0, 30, 60, 360, 720, 1440],
      min: 5,
    }),
  },
  {
    key: 'profileUpdate',
    titleKey: 'settings.profileUpdateInterval',
    descKey: 'settings.profileUpdateIntervalDesc',
    unitKey: 'settings.hours',
    quickOptions: [
      { value: 0, labelKey: 'settings.disabledOption' },
      { value: 6, labelKey: 'settings.option6Hours' },
      { value: 12, labelKey: 'settings.option12Hours' },
      { value: 24, labelKey: 'settings.option24Hours' },
      { value: 48, labelKey: 'settings.option48Hours' },
    ],
    control: createIntervalControl({
      get: () => props.settings.profileUpdateInterval,
      set: (val) => patchSettings({ profileUpdateInterval: val }),
      defaultValue: 24,
      quickValues: [0, 6, 12, 24, 48],
      min: 1,
    }),
  },
  {
    key: 'subFetch',
    titleKey: 'settings.subFetchMinInterval',
    descKey: 'settings.subFetchMinIntervalDesc',
    unitKey: 'settings.minutes',
    quickOptions: [
      { value: 0, labelKey: 'settings.disabledOption' },
      { value: 15, labelKey: 'settings.option15Minutes' },
      { value: 30, labelKey: 'settings.option30Minutes' },
      { value: 60, labelKey: 'settings.option1Hour' },
      { value: 360, labelKey: 'settings.option6Hours' },
      { value: 1440, labelKey: 'settings.option24Hours' },
    ],
    control: createIntervalControl({
      get: () => props.settings.subFetchMinInterval,
      set: (val) => patchSettings({ subFetchMinInterval: val }),
      defaultValue: 15,
      quickValues: [0, 15, 30, 60, 360, 1440],
      min: 1,
      max: 1440,
    }),
  },
];

const webAccessSwitchRows: Array<{
  key:
    | 'enablePublicPage'
    | 'allowBrowserSubAccess'
    | 'blockCrawlerSubAccess'
    | 'subClientWhitelistOnly'
    | 'blockCnCloudSubAccess';
  titleKey: string;
  descKey: string;
}> = [
  { key: 'enablePublicPage', titleKey: 'settings.publicPageAccessTitle', descKey: 'settings.publicPageAccessDesc' },
  { key: 'allowBrowserSubAccess', titleKey: 'settings.disguisePageTitle', descKey: 'settings.disguisePageDesc' },
  {
    key: 'blockCrawlerSubAccess',
    titleKey: 'settings.blockCrawlerSubTitle',
    descKey: 'settings.blockCrawlerSubDesc',
  },
  {
    key: 'subClientWhitelistOnly',
    titleKey: 'settings.subClientWhitelistOnlyTitle',
    descKey: 'settings.subClientWhitelistOnlyDesc',
  },
  {
    key: 'blockCnCloudSubAccess',
    titleKey: 'settings.blockCnCloudSubTitle',
    descKey: 'settings.blockCnCloudSubDesc',
  },
];

const disguisePageTypeOptions: Array<{
  value: DisguiseConfig['pageType'];
  titleKey: string;
  descKey: string;
}> = [
  { value: 'default', titleKey: 'settings.disguiseDefault404', descKey: 'settings.disguiseDefault404Desc' },
  { value: 'redirect', titleKey: 'settings.disguiseRedirect', descKey: 'settings.disguiseRedirectDesc' },
];

const subPortalRedirectUrlError = computed(() => {
  const val = String(props.settings.subPortalRedirectUrl || '').trim();
  if (!val) return '';
  return isValidHttpUrlString(val) ? '' : t('settings.invalidPortalRedirectUrlError');
});

const ACCESS_LOG_MIN_ENTRIES = 50;
const ACCESS_LOG_MAX_ENTRIES = 10000;
const ACCESS_LOG_DEFAULT_ENTRIES = 200;
const ACCESS_LOG_MIN_DAYS = 1;
const ACCESS_LOG_MAX_DAYS = 365;
const ACCESS_LOG_DEFAULT_DAYS = 30;

const accessLogMaxEntriesInput = ref(String(props.settings.accessLogMaxEntries ?? ACCESS_LOG_DEFAULT_ENTRIES));
const accessLogRetentionDaysInput = ref(String(props.settings.accessLogRetentionDays ?? ACCESS_LOG_DEFAULT_DAYS));

watch(
  () => props.settings.accessLogMaxEntries,
  (val) => {
    const resolved = val ?? ACCESS_LOG_DEFAULT_ENTRIES;
    if (String(resolved) !== accessLogMaxEntriesInput.value) {
      accessLogMaxEntriesInput.value = String(resolved);
    }
  },
);

watch(
  () => props.settings.accessLogRetentionDays,
  (val) => {
    const resolved = val ?? ACCESS_LOG_DEFAULT_DAYS;
    if (String(resolved) !== accessLogRetentionDaysInput.value) {
      accessLogRetentionDaysInput.value = String(resolved);
    }
  },
);

function handleAccessLogMaxEntriesInput(event: Event): void {
  const raw = (event.target as HTMLInputElement).value;
  accessLogMaxEntriesInput.value = raw;
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isNaN(parsed) && parsed >= ACCESS_LOG_MIN_ENTRIES && parsed <= ACCESS_LOG_MAX_ENTRIES) {
    patchSettings({ accessLogMaxEntries: parsed });
  }
}

function handleAccessLogMaxEntriesBlur(): void {
  const parsed = Number.parseInt(accessLogMaxEntriesInput.value, 10);
  const clamped = Number.isNaN(parsed)
    ? ACCESS_LOG_DEFAULT_ENTRIES
    : Math.min(ACCESS_LOG_MAX_ENTRIES, Math.max(ACCESS_LOG_MIN_ENTRIES, parsed));
  accessLogMaxEntriesInput.value = String(clamped);
  patchSettings({ accessLogMaxEntries: clamped });
}

function handleAccessLogRetentionDaysInput(event: Event): void {
  const raw = (event.target as HTMLInputElement).value;
  accessLogRetentionDaysInput.value = raw;
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isNaN(parsed) && parsed >= ACCESS_LOG_MIN_DAYS && parsed <= ACCESS_LOG_MAX_DAYS) {
    patchSettings({ accessLogRetentionDays: parsed });
  }
}

function handleAccessLogRetentionDaysBlur(): void {
  const parsed = Number.parseInt(accessLogRetentionDaysInput.value, 10);
  const clamped = Number.isNaN(parsed)
    ? ACCESS_LOG_DEFAULT_DAYS
    : Math.min(ACCESS_LOG_MAX_DAYS, Math.max(ACCESS_LOG_MIN_DAYS, parsed));
  accessLogRetentionDaysInput.value = String(clamped);
  patchSettings({ accessLogRetentionDays: clamped });
}
</script>

<template>
  <div class="space-y-4">
    <!-- 通用设置 -->
    <SettingCard
      :description="t('settings.generalSettingsDesc')"
      :title="t('settings.generalSettingsTitle')"
      tone="amber"
    >
      <template #icon>
        <Settings class="h-4 w-4" />
      </template>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <div class="flex items-center gap-1 mb-1.5">
            <label class="block text-xs font-medium text-fg-muted" for="setting-defaultLocale">
              {{ t('settings.defaultLanguageTitle') }}
            </label>
            <SettingHelpTip :content="t('settings.defaultLanguageDesc')" />
          </div>
          <Select
            :model-value="settings.defaultLocale"
            @update:model-value="patchSettings({ defaultLocale: String($event) })"
          >
            <SelectTrigger id="setting-defaultLocale">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="zh-CN">{{ t('settings.defaultLanguageZh') }}</SelectItem>
              <SelectItem value="en-US">{{ t('settings.defaultLanguageEn') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div>
          <div class="flex items-center gap-1 mb-1.5">
            <Label for="setting-publicUrl">{{ t('settings.publicUrlLabel') }}</Label>
            <SettingHelpTip :content="t('settings.publicUrlHint')" />
          </div>
          <Input
            id="setting-publicUrl"
            :model-value="settings.publicUrl"
            class="rounded-md font-mono"
            placeholder="https://sub.example.com"
            type="url"
            @update:model-value="patchSettings({ publicUrl: String($event ?? '') })"
          />
        </div>
      </div>
    </SettingCard>

    <!-- 订阅基本信息配置 -->
    <SettingCard
      :description="t('settings.subscriptionConfigDesc')"
      :title="t('settings.subscriptionConfigTitle')"
      tone="indigo"
    >
      <template #icon>
        <Info class="h-4 w-4" />
      </template>
      <div class="grid grid-cols-1 md:grid-cols-2 2xl:grid-cols-3 gap-4">
        <div>
          <div class="flex min-h-5 items-center mb-1.5">
            <Label for="setting-profileToken">{{ t('settings.profileToken') }}</Label>
          </div>
          <Input
            id="setting-profileToken"
            :aria-invalid="Boolean(profileTokenError) || undefined"
            :class="[
              'rounded-md font-mono transition-shadow duration-300',
              highlightedFocusId === 'setting-profileToken' && 'ring-1 ring-line-strong rounded-md',
              profileTokenError && 'border-red-500 focus:border-red-500',
            ]"
            :model-value="settings.profileToken"
            :placeholder="t('settings.profileTokenPlaceholder')"
            @update:model-value="patchSettings({ profileToken: String($event ?? '') })"
          />
          <p v-if="profileTokenError" class="mt-1 text-xs text-status-danger">
            {{ profileTokenError }}
          </p>
        </div>
        <div>
          <div class="flex min-h-5 items-center mb-1.5">
            <Label>{{ t('settings.customFileName') }}</Label>
          </div>
          <Input
            :model-value="settings.fileName"
            class="rounded-md font-mono"
            @update:model-value="patchSettings({ fileName: String($event ?? '') })"
          />
        </div>
        <div class="md:col-span-2 2xl:col-span-1">
          <div class="flex min-h-5 items-center justify-between gap-2 mb-1.5">
            <div class="flex items-center gap-1 min-w-0">
              <Label class="whitespace-nowrap" for="setting-mytoken">
                {{ t('settings.customToken') }}
              </Label>
              <SettingHelpTip
                :content="t('settings.subscriptionTokenRotationHint')"
                test-id="subscription-token-hint-trigger"
              />
            </div>
            <button
              class="inline-flex items-center gap-1 shrink-0 text-xs font-medium text-fg-muted hover:text-fg transition-colors"
              data-testid="generate-mytoken-btn"
              type="button"
              @click="handleGenerateToken('myToken')"
            >
              <RefreshCw class="h-3 w-3" />
              <span>{{ t('settings.generateRandomToken') }}</span>
            </button>
          </div>
          <Input
            id="setting-mytoken"
            :aria-invalid="Boolean(myTokenError) || undefined"
            :class="[
              'rounded-md font-mono transition-shadow duration-300',
              highlightedFocusId === 'setting-mytoken' && 'ring-1 ring-line-strong rounded-md',
              myTokenError && 'border-red-500 focus:border-red-500',
            ]"
            :model-value="settings.myToken"
            :placeholder="t('settings.customTokenPlaceholder')"
            @update:model-value="patchSettings({ myToken: String($event ?? '') })"
          />
          <p v-if="myTokenError" class="mt-1 text-xs text-status-danger">
            {{ myTokenError }}
          </p>
        </div>
      </div>

      <!-- 默认订阅 Token 自动轮换 -->
      <div class="mt-4 pt-4 border-t border-line-subtle space-y-3">
        <div class="flex items-center justify-between gap-4">
          <div class="flex flex-wrap items-center gap-1.5 flex-1 min-w-0">
            <span class="text-sm font-medium text-fg">{{ t('settings.tokenAutoRotateTitle') }}</span>
            <SettingHelpTip :content="t('settings.tokenAutoRotateDesc')" />
            <span
              v-if="formattedLastRotated"
              class="inline-flex items-center rounded border border-line px-1.5 py-0.5 text-xs font-mono text-fg-subtle"
            >
              {{ t('settings.tokenLastRotated', { time: formattedLastRotated }) }}
            </span>
          </div>

          <Switch
            :model-value="Boolean(tokenAutoRotate.enabled)"
            class="shrink-0"
            data-testid="token-auto-rotate-switch"
            @update:model-value="patchTokenAutoRotate({ enabled: Boolean($event) })"
          />
        </div>

        <div
          class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-md border border-line-subtle bg-inset/40 px-3.5 py-2.5"
        >
          <div :class="{ 'opacity-60': !tokenAutoRotate.enabled }" class="flex items-center gap-2.5 transition-opacity">
            <label class="text-xs font-medium text-fg-muted whitespace-nowrap" for="setting-token-rotate-interval">
              {{ t('settings.tokenAutoRotateIntervalShort') }}
            </label>
            <div
              class="flex items-center h-8 rounded-md border border-line bg-inset px-2.5 hover:border-line-strong focus-within:border-line-strong transition-colors"
            >
              <input
                id="setting-token-rotate-interval"
                :aria-label="t('settings.tokenAutoRotateIntervalLabel')"
                :value="tokenAutoRotate.intervalDays"
                class="w-12 bg-transparent text-center text-xs font-mono tabular-nums text-fg outline-none [appearance:textfield] [&::-webkit-outer-spin-button]:appearance-none [&::-webkit-inner-spin-button]:appearance-none"
                inputmode="numeric"
                min="1"
                type="number"
                @input="
                  patchTokenAutoRotate({
                    intervalDays: Number.parseInt(($event.target as HTMLInputElement).value, 10) || 1,
                  })
                "
              />
              <span class="text-xs text-fg-subtle select-none pl-2 ml-1 border-l border-line whitespace-nowrap">
                {{ t('settings.daysUnit') }}
              </span>
            </div>
          </div>

          <Button
            :disabled="isRotatingNow"
            class="h-8 shrink-0"
            data-testid="rotate-mytoken-now-btn"
            size="sm"
            type="button"
            variant="secondary"
            @click="handleRotateTokenNow"
          >
            <RotateCw :class="{ 'animate-spin': isRotatingNow }" class="h-3.5 w-3.5" />
            <span>{{ isRotatingNow ? t('settings.rotatingTokenNow') : t('settings.rotateTokenNowBtn') }}</span>
          </Button>
        </div>
      </div>
    </SettingCard>

    <!-- 功能开关区域 -->
    <SettingCard
      :description="t('settings.featureControlDesc')"
      :title="t('settings.featureControlTitle')"
      tone="green"
    >
      <template #icon>
        <SlidersHorizontal class="h-4 w-4" />
      </template>
      <div class="divide-y divide-line-subtle">
        <div
          v-for="row in intervalControls"
          :key="row.key"
          :class="{ 'space-y-3': row.key === 'subFetch' }"
          class="py-3.5 first:pt-0 last:pb-0"
        >
          <div class="flex flex-col xl:flex-row xl:items-center justify-between gap-3 sm:gap-4">
            <div class="flex items-center gap-1.5 flex-1 min-w-0 pr-0 xl:pr-4">
              <p class="text-sm font-medium text-fg">
                {{ t(row.titleKey) }}
              </p>
              <SettingHelpTip :content="t(row.descKey)" />
            </div>
            <div class="flex min-w-0 flex-wrap items-center gap-2.5 sm:gap-3 shrink-0">
              <div
                :class="[
                  'flex items-center h-8 rounded-md border bg-inset px-2.5 transition-colors',
                  row.control.isCustom
                    ? 'border-line-strong'
                    : 'border-line hover:border-line-strong focus-within:border-line-strong',
                ]"
              >
                <input
                  :aria-label="t(row.titleKey)"
                  :max="row.control.max"
                  :min="row.control.min"
                  :placeholder="t('settings.customInterval')"
                  :value="row.control.customInput"
                  class="w-14 bg-transparent text-xs font-mono tabular-nums text-fg placeholder:text-fg-subtle outline-none [appearance:textfield] [&::-webkit-outer-spin-button]:appearance-none [&::-webkit-inner-spin-button]:appearance-none"
                  inputmode="numeric"
                  type="number"
                  @blur="row.control.onBlur"
                  @input="row.control.onInput"
                />
                <span class="text-xs text-fg-subtle select-none pl-2 ml-1 border-l border-line whitespace-nowrap">
                  {{ t(row.unitKey) }}
                </span>
              </div>
              <div class="w-32 shrink-0">
                <Select
                  :model-value="row.control.isCustom ? '__custom__' : String(row.control.readValue())"
                  @update:model-value="
                    (val) => {
                      if (String(val) !== '__custom__') {
                        row.control.setValue(Number(val));
                      }
                    }
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-if="row.control.isCustom" value="__custom__">
                      {{ t('settings.customInterval') }}
                    </SelectItem>
                    <SelectItem v-for="option in row.quickOptions" :key="option.value" :value="String(option.value)">
                      {{ t(option.labelKey) }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>

          <p v-if="row.key === 'autoUpdate' && settings.autoUpdateInterval === 0" class="callout-warning mt-2.5">
            {{ t('settings.autoUpdateDisabledHint') }}
          </p>

          <div
            v-if="row.key === 'subFetch' && (settings.subFetchMinInterval ?? 15) > 0"
            class="pl-4 border-l-2 border-line flex flex-col xl:flex-row xl:items-center justify-between gap-4"
          >
            <div class="flex items-center gap-1.5 flex-1 min-w-0 pr-0 xl:pr-4">
              <p class="text-xs font-medium text-fg">
                {{ t('settings.subFetchLimitMode') }}
              </p>
              <SettingHelpTip :content="t('settings.subFetchLimitModeDesc')" />
            </div>
            <div class="w-full xl:w-56 shrink-0">
              <Select
                :model-value="settings.subFetchLimitMode"
                @update:model-value="patchSettings({ subFetchLimitMode: String($event) as 'cache' | 'strict' })"
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="cache">{{ t('settings.subFetchLimitCache') }}</SelectItem>
                  <SelectItem value="strict">{{ t('settings.subFetchLimitStrict') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>

        <!-- 访问日志 -->
        <div class="py-3.5 first:pt-0 last:pb-0 space-y-3">
          <div class="flex items-center justify-between gap-4">
            <div class="flex items-center gap-1.5 min-w-0">
              <p class="text-sm font-medium text-fg">
                {{ t('settings.accessLogTitle') }}
              </p>
              <SettingHelpTip :content="t('settings.accessLogDesc')" />
              <SettingHelpTip :content="t('settings.accessLogQuotaHint')" tone="warning" />
            </div>
            <Switch
              :model-value="Boolean(settings.enableAccessLog)"
              class="shrink-0"
              @update:model-value="patchSettings({ enableAccessLog: Boolean($event) })"
            />
          </div>

          <div v-if="settings.enableAccessLog" class="pl-4 border-l-2 border-line space-y-3">
            <div class="flex flex-col xl:flex-row xl:items-center justify-between gap-4">
              <div class="flex items-center gap-1.5 flex-1 min-w-0 pr-0 xl:pr-4">
                <p class="text-xs font-medium text-fg">
                  {{ t('settings.accessLogMode') }}
                </p>
                <SettingHelpTip :content="t('settings.accessLogModeDesc')" />
              </div>
              <div class="w-full xl:w-56 shrink-0">
                <Select
                  :model-value="settings.accessLogPersistenceMode"
                  @update:model-value="patchSettings({ accessLogPersistenceMode: String($event) })"
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="light">{{ t('settings.accessLogLight') }}</SelectItem>
                    <SelectItem value="full">{{ t('settings.accessLogFull') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div class="flex items-center justify-between gap-4">
              <div class="flex items-center gap-1.5 flex-1 min-w-0">
                <p class="text-xs font-medium text-fg">
                  {{ t('settings.recordBlockedSubAccess') }}
                </p>
                <SettingHelpTip :content="t('settings.recordBlockedSubAccessDesc')" />
              </div>
              <Switch
                :model-value="Boolean(settings.recordBlockedSubAccess ?? true)"
                class="shrink-0"
                data-testid="record-blocked-sub-access-switch"
                @update:model-value="patchSettings({ recordBlockedSubAccess: Boolean($event) })"
              />
            </div>

            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div class="flex items-center gap-1.5 flex-1 min-w-0">
                <label class="text-xs font-medium text-fg" for="setting-access-log-max-entries">
                  {{ t('settings.accessLogMaxEntries') }}
                </label>
                <SettingHelpTip :content="t('settings.accessLogMaxEntriesDesc')" />
              </div>
              <div
                class="flex items-center h-8 w-full sm:w-40 rounded-md border border-line bg-inset px-2.5 hover:border-line-strong focus-within:border-line-strong transition-colors shrink-0"
              >
                <input
                  id="setting-access-log-max-entries"
                  :max="ACCESS_LOG_MAX_ENTRIES"
                  :min="ACCESS_LOG_MIN_ENTRIES"
                  :value="accessLogMaxEntriesInput"
                  class="w-full bg-transparent text-right text-xs font-mono tabular-nums text-fg outline-none [appearance:textfield] [&::-webkit-outer-spin-button]:appearance-none [&::-webkit-inner-spin-button]:appearance-none"
                  data-testid="access-log-max-entries-input"
                  inputmode="numeric"
                  placeholder="200"
                  type="number"
                  @blur="handleAccessLogMaxEntriesBlur"
                  @input="handleAccessLogMaxEntriesInput"
                />
                <span class="text-xs text-fg-subtle select-none pl-2 ml-2 border-l border-line whitespace-nowrap">
                  {{ t('settings.accessLogEntriesUnit') }}
                </span>
              </div>
            </div>

            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div class="flex items-center gap-1.5 flex-1 min-w-0">
                <label class="text-xs font-medium text-fg" for="setting-access-log-retention-days">
                  {{ t('settings.accessLogRetentionDays') }}
                </label>
                <SettingHelpTip :content="t('settings.accessLogRetentionDaysDesc')" />
              </div>
              <div
                class="flex items-center h-8 w-full sm:w-40 rounded-md border border-line bg-inset px-2.5 hover:border-line-strong focus-within:border-line-strong transition-colors shrink-0"
              >
                <input
                  id="setting-access-log-retention-days"
                  :max="ACCESS_LOG_MAX_DAYS"
                  :min="ACCESS_LOG_MIN_DAYS"
                  :value="accessLogRetentionDaysInput"
                  class="w-full bg-transparent text-right text-xs font-mono tabular-nums text-fg outline-none [appearance:textfield] [&::-webkit-outer-spin-button]:appearance-none [&::-webkit-inner-spin-button]:appearance-none"
                  data-testid="access-log-retention-days-input"
                  inputmode="numeric"
                  placeholder="30"
                  type="number"
                  @blur="handleAccessLogRetentionDaysBlur"
                  @input="handleAccessLogRetentionDaysInput"
                />
                <span class="text-xs text-fg-subtle select-none pl-2 ml-2 border-l border-line whitespace-nowrap">
                  {{ t('settings.accessLogDaysUnit') }}
                </span>
              </div>
            </div>
          </div>
        </div>

        <!-- 流量与到期时间节点 -->
        <div class="py-3.5 first:pt-0 last:pb-0 flex items-center justify-between gap-6">
          <div class="flex items-center gap-1.5 min-w-0">
            <p class="text-sm font-medium text-fg">
              {{ t('settings.trafficNodeTitle') }}
            </p>
            <SettingHelpTip :content="t('settings.trafficNodeDesc')" />
          </div>
          <Switch
            :model-value="Boolean(settings.enableTrafficNode)"
            class="shrink-0"
            @update:model-value="patchSettings({ enableTrafficNode: Boolean($event) })"
          />
        </div>

        <!-- 合并到期时间策略 -->
        <div class="py-3.5 first:pt-0 last:pb-0 flex flex-col xl:flex-row xl:items-center justify-between gap-4">
          <div class="flex items-center gap-1.5 flex-1 min-w-0 pr-0 xl:pr-4">
            <p class="text-sm font-medium text-fg">
              {{ t('settings.mergeExpireStrategyTitle') }}
            </p>
            <SettingHelpTip :content="t('settings.mergeExpireStrategyDesc')" />
          </div>
          <div class="w-full xl:w-56 shrink-0">
            <Select
              :model-value="settings.mergeExpireStrategy"
              @update:model-value="patchSettings({ mergeExpireStrategy: String($event) as 'max' | 'min' })"
            >
              <SelectTrigger>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="max">{{ t('settings.mergeExpireMax') }}</SelectItem>
                <SelectItem value="min">{{ t('settings.mergeExpireMin') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </div>
    </SettingCard>

    <!-- Web 访问控制 -->
    <SettingCard :description="t('settings.webAccessDesc')" :title="t('settings.webAccessTitle')" tone="blue">
      <template #icon>
        <Globe class="h-4 w-4" />
      </template>

      <div class="divide-y divide-line-subtle">
        <div
          v-for="row in webAccessSwitchRows"
          :key="row.key"
          :class="{ 'space-y-4': row.key === 'allowBrowserSubAccess' }"
          class="py-3.5 first:pt-0 last:pb-0"
        >
          <div class="flex items-center justify-between gap-6">
            <div class="flex items-center gap-1.5 min-w-0">
              <p class="text-sm font-medium text-fg">
                {{ t(row.titleKey) }}
              </p>
              <SettingHelpTip :content="t(row.descKey)" />
            </div>
            <Switch
              :model-value="Boolean(settings[row.key])"
              class="shrink-0"
              @update:model-value="patchSettings({ [row.key]: Boolean($event) })"
            />
          </div>

          <!-- 允许浏览器打开订阅链接时的默认门户行为（关闭时由下方拦截策略统一接管） -->
          <div
            v-if="row.key === 'allowBrowserSubAccess' && Boolean(settings.allowBrowserSubAccess)"
            class="pl-4 border-l-2 border-line space-y-4 animate-fade-in-down"
          >
            <div class="flex items-center gap-1.5">
              <p class="text-xs font-medium text-fg">{{ t('settings.browserPortalDefaultTitle') }}</p>
              <SettingHelpTip :content="t('settings.browserPortalDefaultDesc')" />
            </div>

            <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
              <div>
                <label class="block text-xs font-medium text-fg-muted mb-1.5">{{
                  t('settings.subPortalModeTitle')
                }}</label>
                <Select
                  :model-value="settings.subPortalMode || 'portal'"
                  @update:model-value="
                    patchSettings({ subPortalMode: String($event || 'portal') as 'portal' | 'redirect' | 'raw' })
                  "
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="portal">{{ t('settings.subPortalModePortal') }}</SelectItem>
                    <SelectItem value="redirect">{{ t('settings.subPortalModeRedirect') }}</SelectItem>
                    <SelectItem value="raw">{{ t('settings.subPortalModeRaw') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div>
                <Label class="mb-1.5" for="setting-subPortalTitle">{{ t('settings.subPortalTitleLabel') }}</Label>
                <Input
                  id="setting-subPortalTitle"
                  :model-value="settings.subPortalTitle || ''"
                  :placeholder="t('settings.subPortalTitlePlaceholder')"
                  @update:model-value="patchSettings({ subPortalTitle: String($event ?? '') })"
                />
              </div>
            </div>

            <div v-if="settings.subPortalMode === 'redirect'" class="animate-fade-in-down">
              <Label class="mb-1.5" for="setting-subPortalRedirectUrl">{{
                t('settings.subPortalRedirectUrlLabel')
              }}</Label>
              <Input
                id="setting-subPortalRedirectUrl"
                :aria-invalid="Boolean(subPortalRedirectUrlError) || undefined"
                :class="subPortalRedirectUrlError && 'border-red-500 focus:border-red-500'"
                :model-value="settings.subPortalRedirectUrl || ''"
                :placeholder="t('settings.subPortalRedirectUrlPlaceholder')"
                type="url"
                @update:model-value="patchSettings({ subPortalRedirectUrl: String($event ?? '') })"
              />
              <p v-if="subPortalRedirectUrlError" class="mt-1 text-xs text-status-danger">
                {{ subPortalRedirectUrlError }}
              </p>
            </div>

            <div>
              <label class="block text-xs font-medium text-fg-muted mb-1.5" for="setting-subPortalNotice">
                {{ t('settings.subPortalNoticeLabel') }}
              </label>
              <Textarea
                id="setting-subPortalNotice"
                :model-value="settings.subPortalNotice || ''"
                :placeholder="t('settings.subPortalNoticePlaceholder')"
                class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
                rows="2"
                @update:model-value="patchSettings({ subPortalNotice: String($event ?? '') })"
              />
            </div>
          </div>
        </div>

        <!-- 统一拦截响应方式 -->
        <div class="py-3.5 first:pt-0 last:pb-0 space-y-3">
          <div class="flex items-center gap-1.5">
            <p class="text-sm font-medium text-fg">
              {{ t('settings.disguiseStrategy') }}
            </p>
            <SettingHelpTip :content="t('settings.disguiseBrowserOnlyHint')" />
          </div>

          <RadioGroup
            :model-value="disguiseConfig.pageType"
            class="flex flex-col sm:flex-row gap-4 sm:gap-6"
            @update:model-value="(val) => patchDisguiseConfig({ pageType: String(val) as DisguiseConfig['pageType'] })"
          >
            <div v-for="opt in disguisePageTypeOptions" :key="opt.value" class="flex items-center gap-1.5">
              <label :for="`disguise-${opt.value}`" class="flex items-center cursor-pointer group">
                <RadioGroupItem :id="`disguise-${opt.value}`" :value="opt.value" />
                <span class="ml-2.5 text-sm font-medium text-fg group-hover:text-fg">{{ t(opt.titleKey) }}</span>
              </label>
              <SettingHelpTip :content="t(opt.descKey)" />
            </div>
          </RadioGroup>

          <div v-if="disguiseConfig.pageType === 'redirect'" class="animate-fade-in-down">
            <Label class="mb-1.5">{{ t('settings.disguiseTargetUrl') }}</Label>
            <Input
              :model-value="disguiseConfig.redirectUrl"
              placeholder="www.example.com"
              type="url"
              @update:model-value="patchDisguiseConfig({ redirectUrl: String($event ?? '') })"
            />
          </div>
        </div>

        <!-- 自定义管理后台基路径设置 -->
        <div class="py-3.5 first:pt-0 last:pb-0">
          <div>
            <!-- 隐藏的诱饵输入框，吸收浏览器自动填充 -->
            <input
              aria-hidden="true"
              autocomplete="username"
              name="fake_user_for_autofill"
              style="display: none"
              tabindex="-1"
              type="text"
            />
            <input
              aria-hidden="true"
              autocomplete="current-password"
              name="fake_pass_for_autofill"
              style="display: none"
              tabindex="-1"
              type="password"
            />
            <div class="flex items-center gap-1 mb-1.5">
              <Label for="setting-panelBasePath">{{ t('settings.customAdminPath') }}</Label>
              <SettingHelpTip :content="t('settings.customAdminPathHint')" />
            </div>
            <Input
              id="setting-panelBasePath"
              :aria-invalid="Boolean(panelBasePathError) || undefined"
              :class="panelBasePathError && 'border-red-500 focus:border-red-500'"
              :model-value="settings.panelBasePath"
              :placeholder="t('settings.customAdminPathPlaceholder')"
              autocomplete="off"
              class="font-mono"
              name="panel_base_path_setting_no_autofill"
              type="search"
              @update:model-value="patchSettings({ panelBasePath: String($event ?? '') })"
            />
            <p v-if="panelBasePathError" class="mt-1 text-xs text-status-danger">
              {{ panelBasePathError }}
            </p>
            <p v-else class="mt-1.5 text-xs text-fg-muted font-mono">
              {{ t('settings.panelPathPreview', { base: panelPreviewBase, dashboard: panelPreviewDashboard }) }}
            </p>
          </div>
        </div>
      </div>
    </SettingCard>
  </div>
</template>

<style scoped>
.animate-fade-in-down {
  animation: fadeInDown 0.3s ease-out;
}

@keyframes fadeInDown {
  from {
    opacity: 0;
    transform: translateY(-5px);
  }

  to {
    opacity: 1;
    transform: translateY(0);
  }
}
</style>
