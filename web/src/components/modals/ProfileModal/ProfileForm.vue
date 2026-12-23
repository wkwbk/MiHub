<script lang="ts" setup>
import { computed, ref } from 'vue';
import type { EditableProfile } from '@/composables/useProfiles.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { Globe, Network, RotateCcw } from '@lucide/vue';
import { getActivePinia } from 'pinia';
import TransformSchemeEditor from '@/components/forms/TransformSchemeEditor.vue';
import DatePicker from '@/components/ui/DatePicker.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import { Textarea } from '@/components/ui/textarea/index.js';
import OperatorChain from '@/components/operators/OperatorChain.vue';
import OperatorDiffModal from '@/components/modals/OperatorDiffModal.vue';
import { useDataStore } from '@/stores/useDataStore.js';
import { type ToastType, useToastStore } from '@/stores/useToastStore.js';
import { useI18n } from '@/i18n/index.js';
import {
  getProfileLinkId,
  normalizeProfileIdentifier,
  PROFILE_LINK_ID_MAX_LENGTH,
  rotateProfileLinkId,
  validateProfileLinkId,
} from '@/core/domain/profile-link.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { isValidHttpUrlString } from '@/core/utils/url-validators.js';

interface ToggleOption {
  label: string;
  value: boolean | null;
}

interface ProfileFormUiText {
  prefixTitle?: string;
  manualPrefixLabel?: string;
  manualPrefixToggle?: string;
  subscriptionPrefixToggle?: string;
  enable?: string;
  disable?: string;

  [key: string]: string | undefined;
}

type ProfileGlobalSettings = Partial<AppSettingsConfig>;

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    localProfile: EditableProfile;
    activeSection?: 'basic' | 'resources' | 'transform' | 'extensions';
    uiText: ProfileFormUiText;
    prefixToggleOptions?: ToggleOption[];
    tagPrefixToggleOptions?: ToggleOption[];
    globalSettings?: ProfileGlobalSettings;
    profileTags?: string[];
  }>(),
  {
    activeSection: 'basic',
    prefixToggleOptions: () => [],
    tagPrefixToggleOptions: () => [],
    globalSettings: () => ({}),
    profileTags: () => [],
  },
);

const emit = defineEmits<{
  'update:localProfile': [value: EditableProfile];
}>();

const FOLLOW_GLOBAL_SENTINEL = '__inherit__';

function encodeTriState(val: boolean | null | undefined): string {
  if (val === true) return 'true';
  if (val === false) return 'false';
  return FOLLOW_GLOBAL_SENTINEL;
}

function decodeTriState(val: unknown): boolean | null {
  if (val === 'true') return true;
  if (val === 'false') return false;
  return null;
}

const updateLocalProfile = (patch: Partial<EditableProfile>) => {
  emit('update:localProfile', {
    ...props.localProfile,
    ...patch,
  });
};

const updatePrefixSettings = (patch: NonNullable<EditableProfile['prefixSettings']>) => {
  updateLocalProfile({
    prefixSettings: {
      ...props.localProfile.prefixSettings,
      ...patch,
    },
  });
};

const activePinia = getActivePinia();
const dataStore = activePinia ? useDataStore() : null;
const toastStore = activePinia ? useToastStore() : null;
const showToast = (msg: string, type: ToastType = 'info') => toastStore?.showToast?.(msg, type);
const showOperatorDiff = ref(false);

const linkIdError = computed(() => {
  const currentLinkId = normalizeProfileIdentifier(props.localProfile?.linkId);
  if (!currentLinkId) return '';
  const check = validateProfileLinkId(currentLinkId, {
    currentProfileId: props.localProfile?.id || '',
    profiles: dataStore?.profiles || [],
  });
  if (check.valid) return '';
  if (check.code === 'duplicate') return t('profiles.linkIdExists', { id: check.linkId });
  if (check.code === 'too_long') return t('profiles.linkIdTooLong', { max: PROFILE_LINK_ID_MAX_LENGTH });
  if (check.code === 'invalid_chars') return t('profiles.linkIdInvalidChars');
  if (check.code === 'reserved') return t('profiles.linkIdReserved', { id: check.linkId });
  return check.message || '';
});

const activeSharePrefix = computed(() => {
  const subPath = normalizeSubPath(props.globalSettings?.profileToken || '', 'sub');
  return `/${subPath}/`;
});

const activeShareSuffix = computed(() => {
  const identifier = getProfileLinkId(props.localProfile) || 'p_...';
  return `${activeSharePrefix.value}${identifier}`;
});

const handleResetProfileLink = () => {
  const rotated = rotateProfileLinkId({
    id: props.localProfile?.id,
    linkId: props.localProfile?.linkId,
  });
  updateLocalProfile({
    linkId: rotated.linkId,
  });
  showToast(t('profiles.linkResetPendingSave'), 'info');
};

const expiryPresets = computed(() => [
  { label: t('profileModal.expiresPreset7d'), days: 7 },
  { label: t('profileModal.expiresPreset30d'), days: 30 },
  { label: t('profileModal.expiresPreset90d'), days: 90 },
  { label: t('profileModal.expiresPreset1y'), years: 1 },
]);

const globalPortalModeLabel = computed(() => {
  const mode = props.globalSettings?.subPortalMode || 'portal';
  if (mode === 'redirect') return t('profileModal.portalModeRedirect');
  if (mode === 'raw') return t('profileModal.portalModeRaw');
  return t('profileModal.portalModePortal');
});

const globalMultiSocksStartPort = computed(() => {
  const raw = Number(props.globalSettings?.defaultMultiSocksStartPort);
  return Number.isInteger(raw) && raw >= 1024 && raw <= 60000 ? raw : 42001;
});

const globalMultiSocksListen = computed(() =>
  props.globalSettings?.defaultMultiSocksListen === '0.0.0.0' ? '0.0.0.0' : '127.0.0.1',
);

const globalMultiSocksLabel = computed(() =>
  props.globalSettings?.defaultMultiSocksEnabled ? t('profileModal.on') : t('profileModal.off'),
);

const globalMultiSocksLiteLabel = computed(() =>
  props.globalSettings?.defaultMultiSocksLite ? t('profileModal.on') : t('profileModal.off'),
);

const portalRedirectUrlError = computed(() => {
  const val = String(props.localProfile?.portalRedirectUrl || '').trim();
  if (!val) return '';
  return isValidHttpUrlString(val) ? '' : t('profileModal.invalidHttpUrl');
});

const multiSocksStartPortError = computed(() => {
  const raw = props.localProfile?.multiSocksStartPort;
  if (raw === '' || raw === null || raw === undefined) return '';
  const num = Number(raw);
  return Number.isInteger(num) && num >= 1024 && num <= 60000 ? '' : t('profileModal.invalidPortRange');
});

const multiSocksMaxPortsError = computed(() => {
  const raw = props.localProfile?.multiSocksMaxPorts;
  if (raw === '' || raw === null || raw === undefined) return '';
  const num = Number(raw);
  return Number.isInteger(num) && num >= 1 && num <= 65535 ? '' : t('profileModal.invalidMaxPortsRange');
});

const effectiveStartPortPreview = computed(() => {
  const raw = props.localProfile?.multiSocksStartPort;
  if (raw !== '' && raw !== null && raw !== undefined) {
    const num = Number(raw);
    if (Number.isInteger(num) && num >= 1024 && num <= 60000) return num;
  }
  return globalMultiSocksStartPort.value;
});

const effectiveListenPreview = computed(() =>
  props.localProfile?.multiSocksListen === '127.0.0.1' || props.localProfile?.multiSocksListen === '0.0.0.0'
    ? props.localProfile.multiSocksListen
    : globalMultiSocksListen.value,
);

const effectiveMaxPortsPreview = computed(() => {
  const raw = props.localProfile?.multiSocksMaxPorts;
  if (raw !== '' && raw !== null && raw !== undefined) {
    const num = Number(raw);
    if (Number.isInteger(num) && num >= 1 && num <= 65535) return num;
  }
  return 300;
});

const effectiveMultiSocksEnabledPreview = computed(() => {
  if (typeof props.localProfile?.multiSocksEnabled === 'boolean') {
    return props.localProfile.multiSocksEnabled;
  }
  return Boolean(props.globalSettings?.defaultMultiSocksEnabled);
});

const effectiveMultiSocksLitePreview = computed(() => {
  if (typeof props.localProfile?.multiSocksLite === 'boolean') {
    return props.localProfile.multiSocksLite;
  }
  return Boolean(props.globalSettings?.defaultMultiSocksLite);
});

const subscriptionBasePreviewUrl = computed(() => {
  const origin =
    typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'https://your-domain';
  return `${origin}${activeShareSuffix.value}`;
});

const subscriptionOverridePreviewUrl = computed(() => {
  const mode = effectiveMultiSocksLitePreview.value ? 'multi-socks-lite' : 'multi-socks';
  return `${subscriptionBasePreviewUrl.value}?mode=${mode}&startPort=${effectiveStartPortPreview.value}&listen=${effectiveListenPreview.value}`;
});
</script>

<template>
  <div v-show="activeSection === 'basic'" class="bezel-sections" data-testid="profile-section-basic">
    <div class="space-y-4">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
      <div>
        <div class="flex h-5 items-center mb-1.5">
          <Label for="profile-name">{{ t('profiles.nameLabel') }}</Label>
        </div>
        <Input
          id="profile-name"
          :model-value="localProfile.name"
          :placeholder="t('profiles.namePlaceholder')"
          @update:model-value="updateLocalProfile({ name: String($event ?? '') })"
        />
      </div>
      <div>
        <div class="flex h-5 items-center gap-1.5 mb-1.5">
          <Label for="profile-link-id">{{ t('profiles.linkIdLabel') }}</Label>
          <SettingHelpTip :content="t('profiles.linkIdHint')" />
        </div>
        <div
          :class="
            linkIdError
              ? 'border-red-500 focus-within:border-red-500'
              : 'border-line hover:border-line-strong focus-within:border-line-strong'
          "
          class="flex h-9 items-center rounded-md border bg-inset transition-colors duration-200 overflow-hidden"
          data-corner="control"
        >
          <span
            class="flex h-full shrink-0 items-center border-r border-line-subtle bg-surface/50 px-2.5 font-mono text-xs text-fg-muted select-none"
          >
            {{ activeSharePrefix }}
          </span>
          <input
            id="profile-link-id"
            :aria-invalid="Boolean(linkIdError) || undefined"
            :placeholder="t('profiles.linkIdPlaceholder')"
            :value="localProfile.linkId"
            class="h-full min-w-0 flex-1 rounded-none bg-transparent px-2.5 font-mono text-sm text-fg placeholder:text-fg-subtle focus:outline-none"
            spellcheck="false"
            type="text"
            @input="updateLocalProfile({ linkId: ($event.target as HTMLInputElement).value })"
          />
          <div class="flex shrink-0 items-center pr-1.5">
            <ConfirmPopover
              :confirm-text="t('profiles.resetLinkConfirmAction')"
              :description="t('profiles.resetLinkConfirmDesc')"
              :title="t('profiles.resetLinkConfirmTitle')"
              @confirm="handleResetProfileLink"
            >
              <template #trigger="{ toggle }">
                <button
                  :aria-label="t('profiles.resetLinkTitle')"
                  :title="t('profiles.resetLinkTitle')"
                  class="flex h-6 w-6 items-center justify-center rounded-sm text-fg-subtle hover:bg-hover hover:text-fg transition-colors"
                  data-testid="reset-profile-link-btn"
                  type="button"
                  @click.stop="toggle"
                >
                  <RotateCcw class="h-3.5 w-3.5" />
                </button>
              </template>
            </ConfirmPopover>
          </div>
        </div>
        <p v-if="linkIdError" class="mt-1 text-xs text-status-danger">
          {{ linkIdError }}
        </p>
      </div>
    </div>

    <div>
      <label class="block text-xs font-medium text-fg-muted mb-1.5">
        {{ t('profiles.tagsLabel') }}
      </label>
      <TagInput
        :model-value="localProfile.tags"
        :placeholder="t('profiles.tagsPlaceholder')"
        :suggestions="profileTags"
        @update:model-value="updateLocalProfile({ tags: $event })"
      />
    </div>
    </div>

    <div class="space-y-3">
      <div class="flex items-center justify-between">
        <div class="flex items-center">
          <Checkbox
            id="profile-is-public"
            :model-value="Boolean(localProfile.isPublic)"
            @update:model-value="updateLocalProfile({ isPublic: Boolean($event) })"
          />
          <label class="ml-2 block text-xs font-medium text-fg cursor-pointer" for="profile-is-public">
            {{ t('profiles.publicDisplay') }}
          </label>
          <SettingHelpTip :content="t('profiles.publicDisplayHint')" class="ml-1" />
        </div>
        <span
          v-if="localProfile.isPublic"
          class="inline-flex items-center gap-1.5 text-xs text-fg-muted border border-line bg-transparent px-2 py-0.5 rounded-sm"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
          <span>{{ t('profiles.publicVisible') }}</span>
        </span>
      </div>

      <div v-if="localProfile.isPublic" class="animate-fade-in-down space-y-3">
        <Textarea
          id="profile-description"
          :model-value="localProfile.description"
          :placeholder="t('profiles.descriptionPlaceholder')"
          class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
          rows="2"
          @update:model-value="updateLocalProfile({ description: String($event ?? '') })"
        />
        <div v-if="globalSettings?.shortLink?.enabled || localProfile.shortLink">
          <div class="flex items-center gap-1.5 mb-1.5">
            <Label for="profile-short-link">{{ t('profiles.shortLinkLabel') }}</Label>
            <SettingHelpTip :content="t('profiles.shortLinkHint')" />
          </div>
          <Input
            id="profile-short-link"
            :model-value="localProfile.shortLink"
            :placeholder="t('profiles.shortLinkPlaceholder')"
            @update:model-value="updateLocalProfile({ shortLink: String($event ?? '') })"
          />
        </div>
      </div>
    </div>

    <div class="flex items-center justify-between gap-3">
      <div class="flex items-center gap-1.5 min-w-0">
        <label class="block text-xs font-medium text-fg cursor-pointer" for="profile-notify-on-access">
          {{ t('profileModal.notifyOnAccessLabel') }}
        </label>
        <SettingHelpTip :content="t('profileModal.notifyOnAccessHint')" />
      </div>
      <Switch
        id="profile-notify-on-access"
        :aria-label="t('profileModal.notifyOnAccessLabel')"
        :model-value="localProfile.notifyOnAccess !== false"
        class="shrink-0"
        data-testid="profile-notify-on-access-switch"
        @update:model-value="updateLocalProfile({ notifyOnAccess: Boolean($event) })"
      />
    </div>
  </div>

  <div v-show="activeSection === 'transform'" class="bezel-sections" data-testid="profile-section-transform">
    <!-- === 区块 A：渲染核心配置 (Core Logic) === -->
    <div class="space-y-3">
      <div class="flex items-center gap-1.5">
        <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
          {{ t('profileModal.coreConfig') }}
        </h3>
        <SettingHelpTip :content="t('profileModal.coreConfigDesc')" />
      </div>

      <TransformSchemeEditor
        :global-settings="globalSettings"
        :model="localProfile"
        scope="profile"
        @update:model="emit('update:localProfile', $event as EditableProfile)"
      />
    </div>

    <!-- === 区块 B：参数微调与后处理 (Parameter Tuning) === -->
    <div class="space-y-3">
      <div class="flex items-center gap-1.5">
        <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
          {{ t('profileModal.tuningTitle') }}
        </h3>
        <SettingHelpTip :content="t('profileModal.tuningDesc')" />
      </div>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <!-- 到期时间 -->
        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">{{ t('profileModal.expiresLabel') }}</label>
          <DatePicker
            :aria-label="t('profileModal.expiresLabel')"
            :model-value="localProfile.expiresAt"
            :placeholder="t('profileModal.expiresPlaceholder')"
            :presets="expiryPresets"
            size="sm"
            @update:model-value="updateLocalProfile({ expiresAt: $event })"
          />
        </div>

        <!-- 最小拉取间隔（分钟） -->
        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">{{
            t('profileModal.fetchMinIntervalLabel')
          }}</label>
          <input
            :placeholder="t('profileModal.fetchMinIntervalPlaceholder')"
            :value="localProfile.fetchMinInterval ?? ''"
            class="block h-8 w-full px-2.5 bg-inset border border-line rounded-md font-mono text-xs text-fg placeholder:text-fg-subtle hover:border-line-strong focus:border-line-strong focus-visible:outline-hidden transition-colors duration-200"
            max="1440"
            min="0"
            type="number"
            @input="updateLocalProfile({ fetchMinInterval: ($event.target as HTMLInputElement).value })"
          />
        </div>

        <!-- 超频处理方式 -->
        <div>
          <label class="block text-xs font-medium text-fg-muted mb-1.5">{{
            t('profileModal.fetchLimitModeLabel')
          }}</label>
          <Select
            :model-value="localProfile.fetchLimitMode || FOLLOW_GLOBAL_SENTINEL"
            @update:model-value="
              updateLocalProfile({
                fetchLimitMode: ($event === FOLLOW_GLOBAL_SENTINEL ? '' : String($event ?? '')) as
                  '' | 'cache' | 'strict',
              })
            "
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem :value="FOLLOW_GLOBAL_SENTINEL">{{ t('profileModal.followGlobal') }}</SelectItem>
              <SelectItem value="cache">{{ t('profileModal.fetchLimitCache') }}</SelectItem>
              <SelectItem value="strict">{{ t('profileModal.fetchLimitStrict') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
    </div>

    <!-- === 节点名称与可见性 (合并) === -->
    <div class="space-y-3">
      <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
        {{ t('profileModal.nodeNameVisibility') }}
      </h3>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <!-- 手动节点文本前缀 -->
        <div>
          <Label class="mb-1.5">{{ t('profileModal.manualPrefixText') }}</Label>
          <Input size="sm"
            :model-value="localProfile.prefixSettings?.manualNodePrefix ?? ''"
            :placeholder="t('profileModal.followGlobalEmpty')"
            @update:model-value="updatePrefixSettings({ manualNodePrefix: String($event ?? '') })"
          />
        </div>

        <!-- {{ t('profileModal.manualNodeDisplay') }}开关 -->
        <div>
          <Label class="mb-1.5">{{ t('profileModal.manualNodeDisplay') }}</Label>
          <Select
            :model-value="encodeTriState(localProfile.prefixSettings?.enableManualNodes)"
            @update:model-value="updatePrefixSettings({ enableManualNodes: decodeTriState($event) })"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="opt in prefixToggleOptions"
                :key="encodeTriState(opt.value)"
                :value="encodeTriState(opt.value)"
              >
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <!-- 机场订阅展示开关 (自动机场名) -->
        <div>
          <Label class="mb-1.5">{{ t('profileModal.subscriptionPrefix') }}</Label>
          <Select
            :model-value="encodeTriState(localProfile.prefixSettings?.enableSubscriptions)"
            @update:model-value="updatePrefixSettings({ enableSubscriptions: decodeTriState($event) })"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="opt in prefixToggleOptions"
                :key="encodeTriState(opt.value)"
                :value="encodeTriState(opt.value)"
              >
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <!-- 首个标签前缀开关 -->
        <div>
          <Label class="mb-1.5">{{ t('profileModal.tagPrefix') }}</Label>
          <Select
            :model-value="encodeTriState(localProfile.prefixSettings?.prependTagName)"
            @update:model-value="updatePrefixSettings({ prependTagName: decodeTriState($event) })"
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="opt in tagPrefixToggleOptions"
                :key="encodeTriState(opt.value)"
                :value="encodeTriState(opt.value)"
              >
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
    </div>

    <!-- === 区块 C：处理管道 (Process Workflow) === -->
    <div class="bezel-section-raw">
      <OperatorChain
        :description="t('profileModal.pipelineDesc')"
        :model-value="localProfile.operators || []"
        :title="t('profileModal.pipelineTitle')"
        flush
        show-preview
        @preview="showOperatorDiff = true"
        @update:model-value="updateLocalProfile({ operators: $event })"
      />
    </div>
  </div>

  <OperatorDiffModal
    v-if="showOperatorDiff"
    v-model:show="showOperatorDiff"
    :operators="localProfile.operators || []"
    :profile="localProfile as unknown as Record<string, unknown>"
    :profile-id="localProfile.id || ''"
  />

  <div v-show="activeSection === 'extensions'" class="bezel-sections" data-testid="profile-section-extensions">
    <!-- === 浏览器访问与门户配置 === -->
    <div class="bezel-section-raw">
      <div class="flex items-center gap-2 bg-inset/20 border-b border-line-subtle px-3.5 sm:px-4 py-2.5">
        <Globe class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
        <span class="text-xs font-medium text-fg shrink-0">{{ t('profileModal.portalSectionTitle') }}</span>
        <SettingHelpTip :content="t('profileModal.portalSectionDesc')" />
      </div>

      <div class="p-3.5 sm:p-4 space-y-4">
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <!-- 浏览器打开行为 -->
          <div>
            <Label class="mb-1.5">{{ t('profileModal.portalModeLabel') }}</Label>
            <Select
              :model-value="localProfile.portalMode ?? 'inherit'"
              @update:model-value="
                updateLocalProfile({
                  portalMode: String($event || 'inherit') as 'inherit' | 'portal' | 'redirect' | 'raw',
                })
              "
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="inherit">{{ t('profileModal.portalModeInherit') }}</SelectItem>
                <SelectItem value="portal">{{ t('profileModal.portalModePortal') }}</SelectItem>
                <SelectItem value="redirect">{{ t('profileModal.portalModeRedirect') }}</SelectItem>
                <SelectItem value="raw">{{ t('profileModal.portalModeRaw') }}</SelectItem>
              </SelectContent>
            </Select>
            <div v-if="(localProfile.portalMode ?? 'inherit') === 'inherit'" class="flex items-center gap-1.5 mt-1.5">
              <span class="w-1.5 h-1.5 rounded-full bg-fg-subtle"></span>
              <span class="text-xs text-fg-muted">
                {{ t('profileModal.currentGlobal', { value: globalPortalModeLabel }) }}
              </span>
            </div>
          </div>

          <!-- 自定义跳转网址 -->
          <div>
            <Label class="mb-1.5" for="profile-portal-redirect-url">{{ t('profileModal.portalRedirectUrlLabel') }}</Label>
            <Input size="sm"
              id="profile-portal-redirect-url"
              :aria-invalid="Boolean(portalRedirectUrlError) || undefined"
              :class="portalRedirectUrlError && 'border-red-500 focus:border-red-500'"
              :model-value="localProfile.portalRedirectUrl ?? ''"
              :placeholder="t('profileModal.portalRedirectUrlPlaceholder')"
              type="url"
              @update:model-value="updateLocalProfile({ portalRedirectUrl: String($event ?? '') })"
            />
            <p v-if="portalRedirectUrlError" class="mt-1 text-xs text-status-danger">
              {{ portalRedirectUrlError }}
            </p>
          </div>

          <!-- 单订阅组专属公告 -->
          <div class="sm:col-span-2">
            <Label class="mb-1.5" for="profile-portal-notice">
              {{ t('profileModal.portalNoticeLabel') }}
            </Label>
            <Textarea
              id="profile-portal-notice"
              :model-value="localProfile.portalNotice ?? ''"
              :placeholder="t('profileModal.portalNoticePlaceholder')"
              class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
              rows="2"
              @update:model-value="updateLocalProfile({ portalNotice: String($event ?? '') })"
            />
          </div>
        </div>
      </div>
    </div>

    <!-- === Mihomo 多端口 SOCKS5 出站配置 === -->
    <div class="bezel-section-raw">
      <div class="flex items-center gap-2 bg-inset/20 border-b border-line-subtle px-3.5 sm:px-4 py-2.5">
        <Network class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
        <span class="text-xs font-medium text-fg shrink-0">{{ t('profileModal.multiSocksSectionTitle') }}</span>
        <SettingHelpTip :content="t('profileModal.multiSocksSectionDesc')" />
      </div>

      <div class="p-3.5 sm:p-4 space-y-4">
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <!-- 多端口 SOCKS5 开关 -->
          <div>
            <Label class="mb-1.5">{{
              t('profileModal.multiSocksEnabledLabel')
            }}</Label>
            <Select
              :model-value="encodeTriState(localProfile.multiSocksEnabled)"
              @update:model-value="updateLocalProfile({ multiSocksEnabled: decodeTriState($event) })"
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="FOLLOW_GLOBAL_SENTINEL">{{ t('profileModal.followGlobal') }}</SelectItem>
                <SelectItem value="true">{{ t('profileModal.on') }}</SelectItem>
                <SelectItem value="false">{{ t('profileModal.off') }}</SelectItem>
              </SelectContent>
            </Select>
            <div
              v-if="localProfile.multiSocksEnabled === null || localProfile.multiSocksEnabled === undefined"
              class="flex items-center gap-1.5 mt-1.5"
            >
              <span class="w-1.5 h-1.5 rounded-full bg-fg-subtle"></span>
              <span class="text-xs text-fg-muted">
                {{ t('profileModal.currentGlobal', { value: globalMultiSocksLabel }) }}
              </span>
            </div>
          </div>

          <!-- 轻量模式 (Lite) -->
          <div>
            <div class="flex items-center gap-1.5 mb-1.5">
              <Label>{{ t('profileModal.multiSocksLiteLabel') }}</Label>
              <SettingHelpTip :content="t('profileModal.multiSocksLiteHint')" />
            </div>
            <Select
              :model-value="encodeTriState(localProfile.multiSocksLite)"
              @update:model-value="updateLocalProfile({ multiSocksLite: decodeTriState($event) })"
            >
              <SelectTrigger data-testid="profile-multisocks-lite-select" size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="FOLLOW_GLOBAL_SENTINEL">{{ t('profileModal.followGlobal') }}</SelectItem>
                <SelectItem value="true">{{ t('profileModal.on') }}</SelectItem>
                <SelectItem value="false">{{ t('profileModal.off') }}</SelectItem>
              </SelectContent>
            </Select>
            <div
              v-if="localProfile.multiSocksLite === null || localProfile.multiSocksLite === undefined"
              class="flex items-center gap-1.5 mt-1.5"
            >
              <span class="w-1.5 h-1.5 rounded-full bg-fg-subtle"></span>
              <span class="text-xs text-fg-muted">
                {{ t('profileModal.currentGlobal', { value: globalMultiSocksLiteLabel }) }}
              </span>
            </div>
          </div>

          <!-- 监听地址 -->
          <div>
            <Label class="mb-1.5">{{ t('profileModal.multiSocksListenLabel') }}</Label>
            <Select
              :model-value="localProfile.multiSocksListen || FOLLOW_GLOBAL_SENTINEL"
              @update:model-value="
                updateLocalProfile({
                  multiSocksListen: ($event === FOLLOW_GLOBAL_SENTINEL ? '' : String($event ?? '')) as
                    '' | '127.0.0.1' | '0.0.0.0',
                })
              "
            >
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="FOLLOW_GLOBAL_SENTINEL">
                  {{ t('profileModal.multiSocksListenInherit', { listen: globalMultiSocksListen }) }}
                </SelectItem>
                <SelectItem value="127.0.0.1">127.0.0.1</SelectItem>
                <SelectItem value="0.0.0.0">0.0.0.0</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <!-- 起始端口 -->
          <div>
            <Label class="mb-1.5" for="profile-multisocks-start-port">{{
              t('profileModal.multiSocksStartPortLabel')
            }}</Label>
            <Input size="sm"
              id="profile-multisocks-start-port"
              :aria-invalid="Boolean(multiSocksStartPortError) || undefined"
              :class="multiSocksStartPortError && 'border-red-500 focus:border-red-500'"
              :model-value="localProfile.multiSocksStartPort ?? ''"
              :placeholder="t('profileModal.multiSocksStartPortPlaceholder', { port: globalMultiSocksStartPort })"
              type="number"
              @update:model-value="updateLocalProfile({ multiSocksStartPort: String($event ?? '') })"
            />
            <p v-if="multiSocksStartPortError" class="mt-1 text-xs text-status-danger">
              {{ multiSocksStartPortError }}
            </p>
          </div>

          <!-- 最大端口数 -->
          <div>
            <Label class="mb-1.5" for="profile-multisocks-max-ports">{{
              t('profileModal.multiSocksMaxPortsLabel')
            }}</Label>
            <Input size="sm"
              id="profile-multisocks-max-ports"
              :aria-invalid="Boolean(multiSocksMaxPortsError) || undefined"
              :class="multiSocksMaxPortsError && 'border-red-500 focus:border-red-500'"
              :model-value="localProfile.multiSocksMaxPorts ?? ''"
              :placeholder="t('profileModal.multiSocksMaxPortsPlaceholder')"
              type="number"
              @update:model-value="updateLocalProfile({ multiSocksMaxPorts: String($event ?? '') })"
            />
            <p v-if="multiSocksMaxPortsError" class="mt-1 text-xs text-status-danger">
              {{ multiSocksMaxPortsError }}
            </p>
          </div>

          <!-- 可选鉴权账号密码 -->
          <div>
            <Label class="mb-1.5" for="profile-multisocks-username">{{
              t('profileModal.multiSocksUsernameLabel')
            }}</Label>
            <Input size="sm"
              id="profile-multisocks-username"
              :model-value="localProfile.multiSocksUsername ?? ''"
              :placeholder="t('profileModal.multiSocksUsernamePlaceholder')"
              @update:model-value="updateLocalProfile({ multiSocksUsername: String($event ?? '') })"
            />
          </div>
          <div>
            <Label class="mb-1.5" for="profile-multisocks-password">{{
              t('profileModal.multiSocksPasswordLabel')
            }}</Label>
            <Input size="sm"
              id="profile-multisocks-password"
              :model-value="localProfile.multiSocksPassword ?? ''"
              :placeholder="t('profileModal.multiSocksPasswordPlaceholder')"
              type="text"
              @update:model-value="updateLocalProfile({ multiSocksPassword: String($event ?? '') })"
            />
          </div>
        </div>
      </div>
    </div>

    <!-- 实时订阅地址与多端口参数预览 -->
    <div class="bg-inset/30 space-y-1.5">
      <p class="text-xs font-medium text-fg">{{ t('profileModal.subscriptionPreviewLabel') }}</p>
      <p class="font-mono text-xs text-fg-muted break-all">{{ subscriptionBasePreviewUrl }}</p>
      <p v-if="effectiveMultiSocksEnabledPreview" class="text-xs text-emerald-500 dark:text-emerald-400">
        {{
          t('profileModal.subscriptionPreviewMultiSocksHint', {
            listen: effectiveListenPreview,
            start: effectiveStartPortPreview,
            max: effectiveMaxPortsPreview,
          })
        }}
      </p>
      <p class="font-mono text-xs text-fg-subtle break-all">
        {{ t('profileModal.subscriptionPreviewTempOverrideHint', { url: subscriptionOverridePreviewUrl }) }}
      </p>
    </div>
  </div>
</template>
