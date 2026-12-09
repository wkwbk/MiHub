<script lang="ts" setup>
import { computed } from 'vue';
import type { EditableProfile } from '@/composables/useProfiles.js';
import type { UserSpec } from '@/components/agents/types.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { Globe, Network, RotateCcw } from '@lucide/vue';
import { getActivePinia } from 'pinia';
import TransformSchemeEditor from '@/components/forms/TransformSchemeEditor.vue';
import DatePicker from '@/components/ui/DatePicker.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import { Textarea } from '@/components/ui/textarea/index.js';
import OperatorChain from '@/components/operators/OperatorChain.vue';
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
    agentUsers?: UserSpec[];
  }>(),
  {
    activeSection: 'basic',
    prefixToggleOptions: () => [],
    tagPrefixToggleOptions: () => [],
    globalSettings: () => ({}),
    profileTags: () => [],
    agentUsers: () => [],
  },
);

const emit = defineEmits<{
  'update:localProfile': [value: EditableProfile];
}>();

const FOLLOW_GLOBAL_SENTINEL = '__inherit__';
const UNBOUND_AGENT_USER_SENTINEL = '__none__';

const agentUserOptions = computed(() => {
  const list = [...(props.agentUsers || [])];
  const currentId = String(props.localProfile?.agentUserId || '').trim();
  if (currentId && !list.some((u) => u.id === currentId)) {
    const fallbackEmail =
      typeof props.localProfile?.agentUserEmail === 'string' && props.localProfile.agentUserEmail.trim()
        ? props.localProfile.agentUserEmail.trim()
        : currentId;
    list.unshift({
      id: currentId,
      email: fallbackEmail,
      enable: props.localProfile?.agentUserEnabled !== false,
      expiryTime: 0,
      totalGB: 0,
      up: 0,
      down: 0,
      subSync: true,
      inboundIds: [],
      createdAt: '',
    });
  }
  return list;
});

const selectedAgentUserValue = computed(() => String(props.localProfile?.agentUserId || '').trim() || UNBOUND_AGENT_USER_SENTINEL);

function handleAgentUserChange(val: unknown) {
  const s = String(val || '').trim();
  if (!s || s === UNBOUND_AGENT_USER_SENTINEL) {
    updateLocalProfile({ agentUserId: '', agentAutoSync: true });
    return;
  }
  updateLocalProfile({
    agentUserId: s,
    agentAutoSync: props.localProfile?.agentAutoSync !== false,
  });
}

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

const activeShareSuffix = computed(() => {
  const subPath = normalizeSubPath(props.globalSettings?.profileToken || '', 'sub');
  const identifier = getProfileLinkId(props.localProfile) || 'p_...';
  return `/${subPath}/${identifier}`;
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
  <div v-show="activeSection === 'basic'" class="space-y-4" data-testid="profile-section-basic">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
      <div>
        <Label class="mb-1.5" for="profile-name">{{ t('profiles.nameLabel') }}</Label>
        <Input
          id="profile-name"
          :model-value="localProfile.name"
          :placeholder="t('profiles.namePlaceholder')"
          @update:model-value="updateLocalProfile({ name: String($event ?? '') })"
        />
      </div>
      <div>
        <Label class="mb-1.5" for="profile-link-id">{{ t('profiles.linkIdLabel') }}</Label>
        <div class="relative group">
          <Input
            id="profile-link-id"
            :aria-invalid="Boolean(linkIdError) || undefined"
            :class="linkIdError && 'border-red-500 focus:border-red-500'"
            :model-value="localProfile.linkId"
            :placeholder="t('profiles.linkIdPlaceholder')"
            class="pr-9"
            @update:model-value="updateLocalProfile({ linkId: String($event ?? '') })"
          />
          <div class="absolute inset-y-0 right-0 flex items-center pr-2">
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
                  class="flex h-6 w-6 items-center justify-center rounded text-fg-subtle hover:bg-hover hover:text-fg transition-colors"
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
        <p class="text-xs text-fg-subtle mt-1">
          {{ t('profiles.linkIdHint') }}
          <span class="font-mono text-fg-muted ml-1">({{ activeShareSuffix }})</span>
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

    <div
      v-if="agentUserOptions.length > 0 || Boolean(localProfile.agentUserId)"
      class="rounded-md border border-line bg-inset/40 p-4 space-y-3"
      data-testid="profile-agent-user-binding"
    >
      <div>
        <Label class="mb-1.5" for="profile-agent-user-select">{{ t('profiles.agentUserLabel') }}</Label>
        <Select :model-value="selectedAgentUserValue" @update:model-value="handleAgentUserChange">
          <SelectTrigger id="profile-agent-user-select" data-testid="profile-agent-user-select" size="sm">
            <SelectValue :placeholder="t('profiles.agentUserPlaceholder')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem :value="UNBOUND_AGENT_USER_SENTINEL">
              {{ t('profiles.agentUserNone') }}
            </SelectItem>
            <SelectItem v-for="u in agentUserOptions" :key="u.id" :value="u.id">
              {{ u.email }}{{ !u.enable ? t('profiles.agentUserDisabledSuffix') : '' }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div v-if="Boolean(localProfile.agentUserId)" class="flex items-center justify-between gap-3 pt-1">
        <div class="min-w-0">
          <label class="block text-xs font-medium text-fg cursor-pointer" for="profile-agent-autosync">
            {{ t('profiles.agentAutoSyncLabel') }}
          </label>
          <p class="mt-0.5 text-xs text-fg-subtle">
            {{ t('profiles.agentAutoSyncHint') }}
          </p>
        </div>
        <Switch
          id="profile-agent-autosync"
          :aria-label="t('profiles.agentAutoSyncLabel')"
          :model-value="localProfile.agentAutoSync !== false"
          class="shrink-0"
          data-testid="profile-agent-autosync-switch"
          @update:model-value="updateLocalProfile({ agentAutoSync: Boolean($event) })"
        />
      </div>
    </div>

    <div class="bg-transparent rounded-md p-4 border border-line">
      <div class="flex items-center justify-between mb-3">
        <div class="flex items-center">
          <Checkbox
            id="profile-is-public"
            :model-value="Boolean(localProfile.isPublic)"
            @update:model-value="updateLocalProfile({ isPublic: Boolean($event) })"
          />
          <label class="ml-2 block text-xs font-medium text-fg cursor-pointer" for="profile-is-public">
            {{ t('profiles.publicDisplay') }}
          </label>
        </div>
        <span
          v-if="localProfile.isPublic"
          class="inline-flex items-center gap-1.5 text-xs text-fg-muted border border-line bg-transparent px-2 py-0.5 rounded-md"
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
          <Label class="mb-1.5" for="profile-short-link">{{ t('profiles.shortLinkLabel') }}</Label>
          <Input
            id="profile-short-link"
            :model-value="localProfile.shortLink"
            :placeholder="t('profiles.shortLinkPlaceholder')"
            @update:model-value="updateLocalProfile({ shortLink: String($event ?? '') })"
          />
          <p class="text-xs text-fg-subtle mt-1">
            {{ t('profiles.shortLinkHint') }}
          </p>
        </div>
      </div>
      <div v-else class="text-xs text-fg-subtle">
        {{ t('profiles.publicDisplayHint') }}
      </div>
    </div>

    <div class="flex items-center justify-between gap-3 rounded-md border border-line bg-transparent px-4 py-3">
      <div class="min-w-0">
        <label class="block text-xs font-medium text-fg cursor-pointer" for="profile-notify-on-access">
          {{ t('profileModal.notifyOnAccessLabel') }}
        </label>
        <p class="mt-0.5 text-xs text-fg-subtle">
          {{ t('profileModal.notifyOnAccessHint') }}
        </p>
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

  <div v-show="activeSection === 'transform'" class="space-y-6" data-testid="profile-section-transform">
    <!-- === 区块 A：渲染核心配置 (Core Logic) === -->
    <div class="space-y-3">
      <div class="flex items-center gap-2">
        <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
          {{ t('profileModal.coreConfig') }}
        </h3>
        <span class="text-xs text-fg-subtle">{{ t('profileModal.coreConfigDesc') }}</span>
      </div>

      <TransformSchemeEditor
        :global-settings="globalSettings"
        :model="localProfile"
        scope="profile"
        @update:model="emit('update:localProfile', $event as EditableProfile)"
      />
    </div>

    <!-- === 区块 B：参数微调与后处理 (Parameter Tuning) === -->
    <div class="space-y-3 border-t border-line pt-5">
      <div class="flex items-center gap-2">
        <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
          {{ t('profileModal.tuningTitle') }}
        </h3>
        <span class="text-xs text-fg-subtle">{{ t('profileModal.tuningDesc') }}</span>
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

        <!-- 节点前缀设置 (合并) -->
        <div class="sm:col-span-2 space-y-3 pt-3 border-t border-line">
          <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
            {{ t('profileModal.nodeNameVisibility') }}
          </h3>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <!-- 手动节点文本前缀 -->
            <div>
              <Label class="mb-1">{{ t('profileModal.manualPrefixText') }}</Label>
              <Input
                :model-value="localProfile.prefixSettings?.manualNodePrefix ?? ''"
                :placeholder="t('profileModal.followGlobalEmpty')"
                class="h-8 py-1 text-xs px-2.5"
                @update:model-value="updatePrefixSettings({ manualNodePrefix: String($event ?? '') })"
              />
            </div>

            <!-- {{ t('profileModal.manualNodeDisplay') }}开关 -->
            <div class="space-y-1">
              <label class="block text-xs font-medium text-fg-muted">{{ t('profileModal.manualNodeDisplay') }}</label>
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
            <div class="space-y-1">
              <label class="block text-xs font-medium text-fg-muted">{{ t('profileModal.subscriptionPrefix') }}</label>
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
            <div class="space-y-1">
              <label class="block text-xs font-medium text-fg-muted">{{ t('profileModal.tagPrefix') }}</label>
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
      </div>
    </div>

    <!-- === 区块 C：处理管道 (Process Workflow) === -->
    <div class="space-y-3 border-t border-line pt-5">
      <div class="flex items-center gap-2">
        <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
          {{ t('profileModal.pipelineTitle') }}
        </h3>
        <span class="text-xs text-fg-subtle">{{ t('profileModal.pipelineDesc') }}</span>
      </div>

      <OperatorChain
        :model-value="localProfile.operators || []"
        @update:model-value="updateLocalProfile({ operators: $event })"
      />
    </div>
  </div>

  <div v-show="activeSection === 'extensions'" class="space-y-4" data-testid="profile-section-extensions">
    <!-- === 浏览器访问与门户配置 === -->
    <div class="rounded-md border border-line bg-transparent overflow-hidden">
      <div class="flex items-center gap-2.5 px-4 py-3">
        <Globe class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
        <span class="text-xs font-medium text-fg shrink-0">{{ t('profileModal.portalSectionTitle') }}</span>
        <span class="hidden sm:inline truncate text-xs text-fg-subtle">{{ t('profileModal.portalSectionDesc') }}</span>
      </div>

      <div class="border-t border-line p-4 space-y-4">
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <!-- 浏览器打开行为 -->
          <div class="space-y-1.5">
            <label class="block text-xs font-medium text-fg-muted">{{ t('profileModal.portalModeLabel') }}</label>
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
            <div v-if="(localProfile.portalMode ?? 'inherit') === 'inherit'" class="flex items-center gap-1.5 mt-1">
              <span class="w-1.5 h-1.5 rounded-full bg-zinc-400"></span>
              <span class="text-xs text-fg-muted">
                {{ t('profileModal.currentGlobal', { value: globalPortalModeLabel }) }}
              </span>
            </div>
          </div>

          <!-- 自定义跳转网址 -->
          <div>
            <Label class="mb-1" for="profile-portal-redirect-url">{{ t('profileModal.portalRedirectUrlLabel') }}</Label>
            <Input
              id="profile-portal-redirect-url"
              :aria-invalid="Boolean(portalRedirectUrlError) || undefined"
              :class="portalRedirectUrlError && 'border-red-500 focus:border-red-500'"
              :model-value="localProfile.portalRedirectUrl ?? ''"
              :placeholder="t('profileModal.portalRedirectUrlPlaceholder')"
              class="h-8 py-1 text-xs px-2.5"
              type="url"
              @update:model-value="updateLocalProfile({ portalRedirectUrl: String($event ?? '') })"
            />
            <p v-if="portalRedirectUrlError" class="mt-1 text-xs text-status-danger">
              {{ portalRedirectUrlError }}
            </p>
          </div>

          <!-- 单订阅组专属公告 -->
          <div class="sm:col-span-2">
            <label class="block text-xs font-medium text-fg-muted mb-1.5" for="profile-portal-notice">
              {{ t('profileModal.portalNoticeLabel') }}
            </label>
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
    <div class="rounded-md border border-line bg-transparent overflow-hidden">
      <div class="flex items-center gap-2.5 px-4 py-3">
        <Network class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
        <span class="text-xs font-medium text-fg shrink-0">{{ t('profileModal.multiSocksSectionTitle') }}</span>
        <span class="hidden sm:inline truncate text-xs text-fg-subtle">{{
          t('profileModal.multiSocksSectionDesc')
        }}</span>
      </div>

      <div class="border-t border-line p-4 space-y-4">
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <!-- 多端口 SOCKS5 开关 -->
          <div class="space-y-1.5">
            <label class="block text-xs font-medium text-fg-muted">{{
              t('profileModal.multiSocksEnabledLabel')
            }}</label>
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
              class="flex items-center gap-1.5 mt-1"
            >
              <span class="w-1.5 h-1.5 rounded-full bg-zinc-400"></span>
              <span class="text-xs text-fg-muted">
                {{ t('profileModal.currentGlobal', { value: globalMultiSocksLabel }) }}
              </span>
            </div>
          </div>

          <!-- 轻量模式 (Lite) -->
          <div class="space-y-1.5 sm:col-span-2">
            <label class="block text-xs font-medium text-fg-muted">{{ t('profileModal.multiSocksLiteLabel') }}</label>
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
            <p class="text-xs text-fg-subtle">
              {{
                localProfile.multiSocksLite === null || localProfile.multiSocksLite === undefined
                  ? `${t('profileModal.currentGlobal', { value: globalMultiSocksLiteLabel })} · ${t('profileModal.multiSocksLiteHint')}`
                  : t('profileModal.multiSocksLiteHint')
              }}
            </p>
          </div>

          <!-- 监听地址 -->
          <div class="space-y-1.5">
            <label class="block text-xs font-medium text-fg-muted">{{ t('profileModal.multiSocksListenLabel') }}</label>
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
            <Label class="mb-1" for="profile-multisocks-start-port">{{
              t('profileModal.multiSocksStartPortLabel')
            }}</Label>
            <Input
              id="profile-multisocks-start-port"
              :aria-invalid="Boolean(multiSocksStartPortError) || undefined"
              :class="multiSocksStartPortError && 'border-red-500 focus:border-red-500'"
              :model-value="localProfile.multiSocksStartPort ?? ''"
              :placeholder="t('profileModal.multiSocksStartPortPlaceholder', { port: globalMultiSocksStartPort })"
              class="h-8 py-1 text-xs px-2.5"
              type="number"
              @update:model-value="updateLocalProfile({ multiSocksStartPort: String($event ?? '') })"
            />
            <p v-if="multiSocksStartPortError" class="mt-1 text-xs text-status-danger">
              {{ multiSocksStartPortError }}
            </p>
          </div>

          <!-- 最大端口数 -->
          <div>
            <Label class="mb-1" for="profile-multisocks-max-ports">{{
              t('profileModal.multiSocksMaxPortsLabel')
            }}</Label>
            <Input
              id="profile-multisocks-max-ports"
              :aria-invalid="Boolean(multiSocksMaxPortsError) || undefined"
              :class="multiSocksMaxPortsError && 'border-red-500 focus:border-red-500'"
              :model-value="localProfile.multiSocksMaxPorts ?? ''"
              :placeholder="t('profileModal.multiSocksMaxPortsPlaceholder')"
              class="h-8 py-1 text-xs px-2.5"
              type="number"
              @update:model-value="updateLocalProfile({ multiSocksMaxPorts: String($event ?? '') })"
            />
            <p v-if="multiSocksMaxPortsError" class="mt-1 text-xs text-status-danger">
              {{ multiSocksMaxPortsError }}
            </p>
          </div>

          <!-- 可选鉴权账号密码 -->
          <div>
            <Label class="mb-1" for="profile-multisocks-username">{{
              t('profileModal.multiSocksUsernameLabel')
            }}</Label>
            <Input
              id="profile-multisocks-username"
              :model-value="localProfile.multiSocksUsername ?? ''"
              :placeholder="t('profileModal.multiSocksUsernamePlaceholder')"
              class="h-8 py-1 text-xs px-2.5"
              @update:model-value="updateLocalProfile({ multiSocksUsername: String($event ?? '') })"
            />
          </div>
          <div>
            <Label class="mb-1" for="profile-multisocks-password">{{
              t('profileModal.multiSocksPasswordLabel')
            }}</Label>
            <Input
              id="profile-multisocks-password"
              :model-value="localProfile.multiSocksPassword ?? ''"
              :placeholder="t('profileModal.multiSocksPasswordPlaceholder')"
              class="h-8 py-1 text-xs px-2.5"
              type="text"
              @update:model-value="updateLocalProfile({ multiSocksPassword: String($event ?? '') })"
            />
          </div>
        </div>

        <!-- 实时订阅地址与多端口参数预览 -->
        <div class="rounded-md bg-inset/60 p-3 space-y-1.5">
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
    </div>
  </div>
</template>
