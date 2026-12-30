<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import DatePicker from '@/components/ui/DatePicker.vue';
import { DialogSection } from '@/components/ui/dialog/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { SNIFFING_DEST_OPTIONS, TRAFFIC_RESET_OPTIONS } from '../../constants.js';
import type { CoreProtocolCapability } from '../../types.js';
import InboundSockoptSection from '../InboundSockoptSection.vue';
import InboundFormField from './InboundFormField.vue';
import InboundProtocolTab from './InboundProtocolTab.vue';
import { DEFAULT_RELAY_SENTINEL, type InboundEditorFormState } from './useInboundEditorForm.js';

const props = defineProps<{
  cap: CoreProtocolCapability;
  form: InboundEditorFormState;
  relayTargetOptions: Array<{ value: string; label: string }>;
  generatingVlessEnc?: boolean;
}>();

const emit = defineEmits<{
  'toggle-sniff-dest': [dest: string];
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
  <div class="bezel-section-raw bezel-sections">
    <!-- Section 1: Quota, Expiry & Share Override -->
    <DialogSection :title="t('agents.modals.inboundEditor.quotaShareSectionTitle')">
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField
          :help="t('agents.modals.inboundEditor.totalGbUnit')"
          :label="t('agents.modals.inboundEditor.totalTrafficLimitLabel')"
          class="sm:col-span-4"
        >
          <div class="relative flex items-center">
            <Input
              v-model.number="form.totalGBInput"
              class="pr-10 font-mono"
              min="0"
              size="sm"
              step="1"
              type="number"
            />
            <span class="pointer-events-none absolute right-2.5 font-mono text-[11px] text-fg-muted">
              {{ t('agents.modals.inboundEditor.unitGb') }}
            </span>
          </div>
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.trafficResetCycleLabel')" class="sm:col-span-4">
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
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.expiryLabel')" class="sm:col-span-4">
          <DatePicker
            v-model="form.expiryLocal"
            :aria-label="t('agents.modals.inboundEditor.expiryLabel')"
            :presets="expiryPresets"
            show-time
            size="sm"
          />
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.shareHostLabel')" class="sm:col-span-8">
          <Input
            v-model="form.shareHost"
            :placeholder="t('agents.modals.inboundEditor.shareHostPlaceholder')"
            size="sm"
            type="text"
          />
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.sharePortLabel')" class="sm:col-span-4">
          <Input
            v-model.number="form.sharePort"
            :placeholder="t('agents.modals.inboundEditor.sharePortPlaceholder')"
            class="font-mono"
            max="65535"
            min="0"
            size="sm"
            type="number"
          />
        </InboundFormField>
      </div>
    </DialogSection>

    <!-- Section 2: Protocol Advanced Options (VLESS Encryption / Testseed / Fallbacks, Trojan Fallbacks) -->
    <DialogSection
      v-if="hasProtocolAdvanced"
      :title="`${cap.label} · ${t('agents.modals.inboundEditor.protocolAdvancedSectionTitle')}`"
    >
      <InboundProtocolTab
        :cap="cap"
        :form="form"
        :generating-vless-enc="generatingVlessEnc"
        mode="advanced"
        @generate-vless-enc-keys="emit('generate-vless-enc-keys')"
      />
    </DialogSection>

    <!-- Section 3: Sniffing (with Master Switch in Section Header; auto-collapses when off) -->
    <DialogSection
      v-if="cap.canSniffing"
      :flush="!form.sniffingEnabled"
      :header-class="!form.sniffingEnabled ? 'border-b-0' : ''"
      :title="t('agents.modals.inboundEditor.sniffingSectionTitle')"
    >
      <template #actions>
        <label class="inline-flex items-center gap-2 cursor-pointer select-none text-xs">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.enabledLabel') }}</span>
          <Switch v-model="form.sniffingEnabled" :aria-label="t('agents.modals.inboundEditor.enableSniffingAria')" />
        </label>
      </template>

      <div v-if="form.sniffingEnabled" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField :label="t('agents.modals.inboundEditor.sniffTargetsLabel')" class="sm:col-span-6">
          <div class="grid grid-cols-4 gap-1.5">
            <button
              v-for="dest in SNIFFING_DEST_OPTIONS"
              :key="dest"
              :class="
                form.sniffDestOverride.includes(dest)
                  ? 'border-accent bg-accent/15 text-fg font-medium'
                  : 'border-line bg-inset text-fg-muted hover:border-line-strong hover:text-fg'
              "
              class="h-8 w-full inline-flex items-center justify-center px-2 rounded-md border text-[11px] font-mono transition-colors"
              type="button"
              @click="emit('toggle-sniff-dest', dest)"
            >
              {{ dest }}
            </button>
          </div>
        </InboundFormField>

        <InboundFormField :label="t('agents.modals.inboundEditor.excludedDomainsLabel')" class="sm:col-span-6">
          <Input
            v-model="form.sniffDomainsExcluded"
            :placeholder="t('agents.modals.inboundEditor.excludedDomainsPlaceholder')"
            class="font-mono"
            size="sm"
            type="text"
          />
        </InboundFormField>

        <div class="sm:col-span-6">
          <label class="setting-switch-card h-full cursor-pointer select-none">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="font-mono text-xs font-medium text-fg">metadataOnly</span>
              <SettingHelpTip :content="t('agents.modals.inboundEditor.sniffMetadataOnlyDesc')" />
            </div>
            <Switch v-model="form.sniffMetadataOnly" class="shrink-0" />
          </label>
        </div>

        <div class="sm:col-span-6">
          <label class="setting-switch-card h-full cursor-pointer select-none">
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="font-mono text-xs font-medium text-fg">routeOnly</span>
              <SettingHelpTip :content="t('agents.modals.inboundEditor.sniffRouteOnlyDesc')" />
            </div>
            <Switch v-model="form.sniffRouteOnly" class="shrink-0" />
          </label>
        </div>
      </div>
    </DialogSection>

    <!-- Section 4: Sockopt (wrapped cleanly in its own DialogSection) -->
    <InboundSockoptSection v-if="cap.canSockopt" v-model="form.sockopt" />

    <!-- Section 5: Cross-Host Relay & Raw Stream JSON Override -->
    <DialogSection :title="t('agents.modals.inboundEditor.relayAndOverrideSectionTitle')">
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField
          :help="t('agents.modals.inboundEditor.relayDefaultDesc')"
          :label="t('agents.modals.inboundEditor.relayTargetLabel')"
          class="sm:col-span-12"
        >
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
        </InboundFormField>

        <div
          v-if="form.relayTargetWorkerId"
          class="sm:col-span-12 rounded-md border border-line-subtle bg-inset/35 px-3 py-2 text-[11px] text-fg-muted leading-relaxed"
        >
          {{ t('agents.modals.inboundEditor.relayActiveDesc') }}
        </div>

        <InboundFormField
          :help="t('agents.modals.inboundEditor.rawStreamPatchHint')"
          :label="t('agents.modals.inboundEditor.rawStreamPatchTitle')"
          class="sm:col-span-12"
        >
          <Textarea
            v-model="form.rawStreamPatchText"
            :placeholder="t('agents.modals.inboundEditor.rawStreamPatchPlaceholder')"
            class="py-1.5 text-xs font-mono"
            rows="2"
          />
        </InboundFormField>
      </div>
    </DialogSection>
  </div>
</template>
