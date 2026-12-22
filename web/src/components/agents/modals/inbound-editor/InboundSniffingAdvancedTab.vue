<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import DatePicker from '@/components/ui/DatePicker.vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { SNIFFING_DEST_OPTIONS, TRAFFIC_RESET_OPTIONS } from '../../constants.js';
import type { CoreProtocolCapability } from '../../types.js';
import InboundSockoptSection from '../InboundSockoptSection.vue';
import InboundProtocolTab from './InboundProtocolTab.vue';
import { DEFAULT_RELAY_SENTINEL, type InboundEditorFormState } from './useInboundEditorForm.js';

const props = defineProps<{
  cap: CoreProtocolCapability;
  form: InboundEditorFormState;
  relayTargetOptions: Array<{ value: string; label: string }>;
  showJsonPreview: boolean;
  previewPayloadJson: string;
  generatingVlessEnc?: boolean;
}>();

const emit = defineEmits<{
  'toggle-sniff-dest': [dest: string];
  'update:show-json-preview': [value: boolean];
  'generate-vless-enc-keys': [];
}>();

const { t } = useI18n();

const hasProtocolAdvanced = computed(
  () => props.form.protocol === 'vless' || (props.form.protocol === 'trojan' && props.cap.supportsFallbacks),
);

const expiryPresets = computed(() => [
  { label: t('profileModal.expiresPreset7d'), days: 7 },
  { label: t('profileModal.expiresPreset30d'), days: 30 },
  { label: t('profileModal.expiresPreset90d'), days: 90 },
  { label: t('profileModal.expiresPreset1y'), years: 1 },
]);
</script>

<template>
  <div class="space-y-4">
    <!-- Quota, Expiry & Share Override -->
    <div class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ t('agents.modals.inboundEditor.quotaShareSectionTitle') }}
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.totalTrafficResetLabel') }}</span>
        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model.number="form.totalGBInput"
            class="w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
            min="0"
            step="1"
            type="number"
          />
          <span class="text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.totalGbUnit') }}</span>
          <div class="w-full sm:w-40">
            <Select v-model="form.trafficReset">
              <SelectTrigger size="sm">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="opt in TRAFFIC_RESET_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.expiryLabel') }}</span>
        <DatePicker
          v-model="form.expiryLocal"
          :aria-label="t('agents.modals.inboundEditor.expiryLabel')"
          :presets="expiryPresets"
          show-time
          size="sm"
        />
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.shareOverrideLabel') }}</span>
        <div class="flex flex-col sm:flex-row gap-2">
          <input
            v-model="form.shareHost"
            :placeholder="t('agents.modals.inboundEditor.shareHostPlaceholder')"
            class="w-full sm:flex-1 sm:min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
            type="text"
          />
          <input
            v-model.number="form.sharePort"
            :placeholder="t('agents.modals.inboundEditor.sharePortPlaceholder')"
            class="w-full sm:w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
            max="65535"
            min="0"
            type="number"
          />
        </div>
      </div>
    </div>

    <!-- Protocol Advanced Options (e.g. VLESS decryption/encryption/testseed/fallbacks, Trojan fallbacks) -->
    <div v-if="hasProtocolAdvanced" class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ cap.label }} · {{ t('agents.modals.inboundEditor.protocolAdvancedSectionTitle') }}
      </div>
      <InboundProtocolTab
        :cap="cap"
        :form="form"
        :generating-vless-enc="generatingVlessEnc"
        mode="advanced"
        @generate-vless-enc-keys="emit('generate-vless-enc-keys')"
      />
    </div>

    <!-- Sniffing (only rendered if core + protocol supports sniffing) -->
    <div v-if="cap.canSniffing" class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
        {{ t('agents.modals.inboundEditor.sniffingSectionTitle') }}
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.enableSniffingLabel') }}</span>
        <Switch v-model="form.sniffingEnabled" :aria-label="t('agents.modals.inboundEditor.enableSniffingAria')" />
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">destOverride</span>
        <div class="flex flex-wrap gap-2">
          <button
            v-for="dest in SNIFFING_DEST_OPTIONS"
            :key="dest"
            :class="
              form.sniffDestOverride.includes(dest)
                ? 'border-accent bg-accent/15 text-fg font-medium'
                : 'border-line bg-inset text-fg-muted'
            "
            class="h-7 inline-flex items-center justify-center px-2.5 rounded-md border text-[11px] font-mono transition-colors"
            type="button"
            @click="emit('toggle-sniff-dest', dest)"
          >
            {{ dest }}
          </button>
        </div>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.sniffingModeLabel') }}</span>
        <div class="flex flex-wrap items-center gap-4">
          <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
            <Switch v-model="form.sniffMetadataOnly" />
            <span>metadataOnly</span>
          </label>
          <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
            <Switch v-model="form.sniffRouteOnly" />
            <span>routeOnly</span>
          </label>
        </div>
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.excludedDomainsLabel') }}</span>
        <input
          v-model="form.sniffDomainsExcluded"
          :placeholder="t('agents.modals.inboundEditor.excludedDomainsPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
    </div>

    <!-- Sockopt (only rendered if core + protocol supports sockopt) -->
    <InboundSockoptSection v-if="cap.canSockopt" v-model="form.sockopt" />

    <!-- Multi-machine Relay -->
    <div class="rounded-md border border-line bg-inset/40 p-3 space-y-3">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <div class="flex items-center gap-1 sm:justify-end">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.relayTargetLabel') }}</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.relayDefaultDesc')" />
        </div>
        <Select
          :model-value="form.relayTargetWorkerId || DEFAULT_RELAY_SENTINEL"
          @update:model-value="
            (val) => {
              form.relayTargetWorkerId = val === DEFAULT_RELAY_SENTINEL ? '' : String(val ?? '');
            }
          "
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem
              v-for="opt in relayTargetOptions"
              :key="opt.value || DEFAULT_RELAY_SENTINEL"
              :value="opt.value || DEFAULT_RELAY_SENTINEL"
            >
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div v-if="form.relayTargetWorkerId" class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-0.5">{{ t('agents.modals.inboundEditor.relayDescLabel') }}</span>
        <p class="text-[11px] text-sky-600 dark:text-sky-400 leading-relaxed">
          {{ t('agents.modals.inboundEditor.relayActiveDesc') }}
        </p>
      </div>
    </div>

    <!-- Tier 0 Raw Stream JSON Override Escape Hatch (e.g. finalmask or newly released core fields) -->
    <div class="rounded-md border border-line bg-inset/40 p-3 space-y-2">
      <div class="flex items-center gap-1.5">
        <span class="text-[11px] font-semibold text-fg-muted uppercase tracking-wide">
          {{ t('agents.modals.inboundEditor.rawStreamPatchTitle') }}
        </span>
        <SettingHelpTip :content="t('agents.modals.inboundEditor.rawStreamPatchHint')" />
      </div>
      <Textarea
        v-model="form.rawStreamPatchText"
        :placeholder="t('agents.modals.inboundEditor.rawStreamPatchPlaceholder')"
        class="py-1.5 text-xs font-mono"
        rows="3"
      />
    </div>

    <!-- JSON Payload Preview -->
    <div class="border-t border-line pt-3 space-y-2">
      <div class="flex items-center justify-between">
        <span class="font-medium text-fg">{{ t('agents.modals.inboundEditor.payloadJsonPreviewTitle') }}</span>
        <button
          class="text-[11px] text-sky-600 dark:text-sky-400 hover:underline"
          type="button"
          @click="emit('update:show-json-preview', !showJsonPreview)"
        >
          {{
            showJsonPreview
              ? t('agents.modals.inboundEditor.collapseJson')
              : t('agents.modals.inboundEditor.expandJson')
          }}
        </button>
      </div>
      <pre
        v-if="showJsonPreview"
        class="max-h-60 overflow-auto rounded-md border border-line bg-inset p-3 text-[11px] font-mono text-fg-muted leading-relaxed"
        >{{ previewPayloadJson }}</pre>
    </div>
  </div>
</template>
