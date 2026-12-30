<script lang="ts" setup>
import { computed, ref } from 'vue';
import type { EditableProfile } from '@/composables/useProfiles.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';
import { Network } from '@lucide/vue';
import TransformSchemeEditor from '@/components/forms/TransformSchemeEditor.vue';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { DialogSection } from '@/components/ui/dialog/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import { Textarea } from '@/components/ui/textarea/index.js';
import OperatorChain from '@/components/operators/OperatorChain.vue';
import OperatorDiffModal from '@/components/modals/OperatorDiffModal.vue';
import { useI18n } from '@/i18n/index.js';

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

const showOperatorDiff = ref(false);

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
</script>

<template>
  <div v-show="activeSection === 'basic'" class="bezel-sections" data-testid="profile-section-basic">
    <div class="space-y-4">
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

      <div>
        <Label class="mb-1.5 block text-xs font-medium text-fg-muted" for="profile-description">
          {{ t('profiles.descriptionLabel') }}
        </Label>
        <Textarea
          id="profile-description"
          :model-value="localProfile.description"
          :placeholder="t('profiles.descriptionPlaceholder')"
          class="px-3 py-2 text-xs text-fg placeholder:text-fg-subtle"
          rows="2"
          @update:model-value="updateLocalProfile({ description: String($event ?? '') })"
        />
      </div>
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

    <!-- === 节点名称与可见性 (合并) === -->
    <div class="space-y-3">
      <h3 class="text-xs font-semibold uppercase tracking-wider text-fg">
        {{ t('profileModal.nodeNameVisibility') }}
      </h3>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <!-- 手动节点文本前缀 -->
        <div>
          <Label class="mb-1.5">{{ t('profileModal.manualPrefixText') }}</Label>
          <Input
            size="sm"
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
    <!-- === Mihomo 多端口 SOCKS5 出站配置 === -->
    <DialogSection body-class="space-y-4">
      <template #title>
        <Network class="h-3.5 w-3.5 shrink-0 text-fg-muted" />
        <span class="text-xs font-semibold text-fg shrink-0">{{ t('profileModal.multiSocksSectionTitle') }}</span>
        <SettingHelpTip :content="t('profileModal.multiSocksSectionDesc')" />
      </template>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <!-- 多端口 SOCKS5 开关 -->
        <div>
          <Label class="mb-1.5">{{ t('profileModal.multiSocksEnabledLabel') }}</Label>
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
          <Input
            size="sm"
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
          <Input
            size="sm"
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
          <Input
            size="sm"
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
          <Input
            size="sm"
            id="profile-multisocks-password"
            :model-value="localProfile.multiSocksPassword ?? ''"
            :placeholder="t('profileModal.multiSocksPasswordPlaceholder')"
            type="text"
            @update:model-value="updateLocalProfile({ multiSocksPassword: String($event ?? '') })"
          />
        </div>
      </div>
    </DialogSection>
  </div>
</template>
