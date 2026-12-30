<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ChevronDown } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { KCP_HEADER_OPTIONS, XHTTP_MODE_OPTIONS } from '../../constants.js';
import type { TransportDescriptor } from '../../types.js';
import DynamicSchemaFields from './DynamicSchemaFields.vue';
import InboundFormField from './InboundFormField.vue';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

const props = defineProps<{
  form: InboundEditorFormState;
  allowedNetworkOptions: Array<{ value: string; label: string }>;
  transportDesc?: TransportDescriptor | null;
  transportSchemaValues?: Record<string, unknown>;
  generatingVlessEnc?: boolean;
}>();

const emit = defineEmits<{
  'update-schema-field': [key: string, value: unknown];
  'generate-vless-enc-keys': [];
}>();

const { t } = useI18n();
const showXhttpAdvanced = ref(false);

const xdriveNeedsVlessEnc = computed(() => {
  if (props.form.protocol !== 'vless' || props.form.network !== 'xdrive') return false;
  const dec = (props.form.decryption || '').trim().toLowerCase();
  const enc = (props.form.encryption || '').trim().toLowerCase();
  return !dec || dec === 'none' || !enc || enc === 'none';
});

const xhttpAdvancedCustomCount = computed(() => {
  let count = 0;
  if (props.form.xhttpScMaxEachPostBytes.trim()) count += 1;
  if (props.form.xhttpScMinPostsIntervalMs.trim()) count += 1;
  if (props.form.xhttpPaddingBytes.trim()) count += 1;
  if (props.form.xhttpNoGrpcHeader) count += 1;
  if (props.form.xhttpHeadersText.trim()) count += 1;
  return count;
});
</script>

<template>
  <div class="space-y-3.5">
    <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField :label="t('agents.modals.inboundEditor.transportProtocolLabel')" class="sm:col-span-12">
        <div data-testid="transport-network-select">
          <Select
            :model-value="form.network"
            @update:model-value="
              (val) => {
                form.network = String(val) as typeof form.network;
              }
            "
          >
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in allowedNetworkOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>
      </InboundFormField>
    </div>

    <!-- XDrive requires VLESS Encryption (decryption/encryption != none) -->
    <div
      v-if="form.protocol === 'vless' && form.network === 'xdrive'"
      :class="
        xdriveNeedsVlessEnc
          ? 'border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-200'
          : 'border-emerald-500/30 bg-emerald-500/5 text-emerald-800 dark:text-emerald-200'
      "
      class="rounded-md border p-2.5 flex flex-wrap items-center justify-between gap-2"
      data-testid="xdrive-vless-enc-banner"
    >
      <span class="text-[11px] leading-relaxed">
        {{
          xdriveNeedsVlessEnc
            ? t('agents.modals.inboundEditor.xdriveVlessEncMissing')
            : t('agents.modals.inboundEditor.xdriveVlessEncReady')
        }}
      </span>
      <Button
        :disabled="generatingVlessEnc"
        data-testid="xdrive-generate-vless-enc-btn"
        size="xs"
        type="button"
        variant="secondary"
        @click="emit('generate-vless-enc-keys')"
      >
        {{
          generatingVlessEnc
            ? t('agents.modals.inboundEditor.generatingKeys')
            : xdriveNeedsVlessEnc
              ? t('agents.modals.inboundEditor.generateVlessEncKeypair')
              : t('agents.modals.inboundEditor.regenerateVlessEncKeypair')
        }}
      </Button>
    </div>

    <!-- Declarative Schema-Driven Transport Fields -->
    <DynamicSchemaFields
      v-if="transportDesc?.fields?.length"
      :key="form.network"
      :fields="transportDesc.fields"
      :values="transportSchemaValues || {}"
      @update-value="(key, val) => emit('update-schema-field', key, val)"
    />

    <!-- TCP -->
    <div v-else-if="form.network === 'tcp'" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <div class="sm:col-span-6">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{
            t('agents.modals.inboundEditor.acceptProxyProtocolLabel')
          }}</span>
          <Switch v-model="form.tcpAcceptProxyProtocol" aria-label="acceptProxyProtocol" />
        </label>
      </div>
      <div class="sm:col-span-6">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.tcpHttpHeaderLabel') }}</span>
          <Switch v-model="form.tcpHttpHeader" :aria-label="t('agents.modals.inboundEditor.tcpHttpHeaderAria')" />
        </label>
      </div>
      <template v-if="form.tcpHttpHeader">
        <InboundFormField :label="t('agents.modals.inboundEditor.reqPathLabel')" class="sm:col-span-6">
          <Input v-model="form.tcpHttpPath" class="font-mono" placeholder="/,/api" size="sm" type="text" />
        </InboundFormField>
        <InboundFormField :label="t('agents.modals.inboundEditor.reqHostLabel')" class="sm:col-span-6">
          <Input
            v-model="form.tcpHttpHost"
            :placeholder="t('agents.modals.inboundEditor.reqHostPlaceholder')"
            class="font-mono"
            size="sm"
            type="text"
          />
        </InboundFormField>
      </template>
    </div>

    <!-- mKCP -->
    <div v-else-if="form.network === 'kcp'" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField :label="t('agents.modals.inboundEditor.kcpHeaderLabel')" class="sm:col-span-6">
        <Select v-model="form.kcpHeaderType">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in KCP_HEADER_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.kcpSeedLabel')" class="sm:col-span-6">
        <Input
          v-model="form.kcpSeed"
          :placeholder="t('agents.modals.inboundEditor.kcpSeedPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <InboundFormField class="sm:col-span-3" label="MTU">
        <Input v-model.number="form.kcpMtu" class="font-mono" size="sm" type="number" />
      </InboundFormField>

      <InboundFormField class="sm:col-span-3" label="TTI (ms)">
        <Input v-model.number="form.kcpTti" class="font-mono" size="sm" type="number" />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.kcpUplinkMbps')" class="sm:col-span-3">
        <Input v-model.number="form.kcpUplinkCapacity" class="font-mono" size="sm" type="number" />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.kcpDownlinkMbps')" class="sm:col-span-3">
        <Input v-model.number="form.kcpDownlinkCapacity" class="font-mono" size="sm" type="number" />
      </InboundFormField>

      <div class="sm:col-span-12">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.kcpBbrLabel') }}</span>
          <Switch v-model="form.kcpCongestion" />
        </label>
      </div>
    </div>

    <!-- WebSocket -->
    <div v-else-if="form.network === 'ws'" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField class="sm:col-span-6" label="WS Path">
        <Input v-model="form.wsPath" class="font-mono" size="sm" type="text" />
      </InboundFormField>

      <InboundFormField class="sm:col-span-6" label="WS Host">
        <Input
          v-model="form.wsHost"
          :placeholder="t('agents.modals.inboundEditor.optionalPlaceholder')"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.wsHeartbeatLabel')" class="sm:col-span-6">
        <div class="relative flex items-center">
          <Input v-model.number="form.wsHeartbeatPeriod" class="pr-9 font-mono" min="0" size="sm" type="number" />
          <span class="pointer-events-none absolute right-2.5 text-[11px] text-fg-muted">
            {{ t('agents.modals.inboundEditor.unitSeconds') }}
          </span>
        </div>
      </InboundFormField>

      <div class="sm:col-span-6 flex flex-col justify-end">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{
            t('agents.modals.inboundEditor.acceptProxyProtocolLabel')
          }}</span>
          <Switch v-model="form.wsAcceptProxyProtocol" />
        </label>
      </div>

      <InboundFormField :label="t('agents.modals.inboundEditor.customHeadersLabel')" class="sm:col-span-12">
        <Textarea
          v-model="form.wsHeadersText"
          :placeholder="t('agents.modals.inboundEditor.customHeadersPlaceholder')"
          class="py-1.5 text-xs font-mono"
          rows="2"
        />
      </InboundFormField>
    </div>

    <!-- gRPC -->
    <div v-else-if="form.network === 'grpc'" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField class="sm:col-span-6" label="ServiceName">
        <Input v-model="form.grpcServiceName" class="font-mono" size="sm" type="text" />
      </InboundFormField>

      <InboundFormField class="sm:col-span-6" label="Authority">
        <Input
          v-model="form.grpcAuthority"
          :placeholder="t('agents.modals.inboundEditor.grpcAuthorityPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.grpcIdleTimeoutLabel')" class="sm:col-span-6">
        <div class="relative flex items-center">
          <Input v-model.number="form.grpcIdleTimeout" class="pr-9 font-mono" min="0" size="sm" type="number" />
          <span class="pointer-events-none absolute right-2.5 text-[11px] text-fg-muted">
            {{ t('agents.modals.inboundEditor.unitSeconds') }}
          </span>
        </div>
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.grpcHealthTimeoutLabel')" class="sm:col-span-6">
        <div class="relative flex items-center">
          <Input v-model.number="form.grpcHealthCheckTimeout" class="pr-9 font-mono" min="0" size="sm" type="number" />
          <span class="pointer-events-none absolute right-2.5 text-[11px] text-fg-muted">
            {{ t('agents.modals.inboundEditor.unitSeconds') }}
          </span>
        </div>
      </InboundFormField>

      <div class="sm:col-span-12">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.grpcMultiModeLabel') }}</span>
          <Switch v-model="form.grpcMultiMode" />
        </label>
      </div>
    </div>

    <!-- XHTTP (SplitHTTP) -->
    <div v-else-if="form.network === 'xhttp'" class="space-y-3">
      <div class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
        <InboundFormField class="sm:col-span-4" label="XHTTP Path">
          <Input v-model="form.xhttpPath" class="font-mono" size="sm" type="text" />
        </InboundFormField>

        <InboundFormField class="sm:col-span-4" label="XHTTP Host">
          <Input
            v-model="form.xhttpHost"
            :placeholder="t('agents.modals.inboundEditor.optionalPlaceholder')"
            size="sm"
            type="text"
          />
        </InboundFormField>

        <InboundFormField class="sm:col-span-4" label="XHTTP Mode">
          <Select v-model="form.xhttpMode">
            <SelectTrigger size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="opt in XHTTP_MODE_OPTIONS" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </InboundFormField>
      </div>

      <!-- Progressive Disclosure for XHTTP Flow Control & Padding -->
      <div class="rounded-md border border-line bg-inset/25 overflow-hidden">
        <button
          class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left hover:bg-hover/40 transition-colors"
          type="button"
          @click="showXhttpAdvanced = !showXhttpAdvanced"
        >
          <div class="flex items-center gap-2 min-w-0">
            <span class="text-xs font-medium text-fg-muted truncate">{{
              t('agents.modals.inboundEditor.xhttpAdvancedTitle')
            }}</span>
            <Badge v-if="xhttpAdvancedCustomCount > 0" size="2xs" variant="muted">
              {{ t('agents.modals.inboundEditor.customizedCountBadge', { count: xhttpAdvancedCustomCount }) }}
            </Badge>
          </div>
          <ChevronDown
            :class="showXhttpAdvanced ? 'rotate-180' : ''"
            class="h-3.5 w-3.5 shrink-0 text-fg-muted transition-transform"
          />
        </button>

        <div
          v-if="showXhttpAdvanced"
          class="border-t border-line-subtle p-3 grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3"
        >
          <InboundFormField class="sm:col-span-4" label="scMaxEachPostBytes">
            <Input
              v-model="form.xhttpScMaxEachPostBytes"
              :placeholder="t('agents.modals.inboundEditor.xhttpScMaxPlaceholder')"
              class="font-mono"
              size="sm"
              type="text"
            />
          </InboundFormField>

          <InboundFormField class="sm:col-span-4" label="scMinPostsIntervalMs">
            <Input
              v-model="form.xhttpScMinPostsIntervalMs"
              :placeholder="t('agents.modals.inboundEditor.xhttpScMinPlaceholder')"
              class="font-mono"
              size="sm"
              type="text"
            />
          </InboundFormField>

          <InboundFormField class="sm:col-span-4" label="xPaddingBytes">
            <Input
              v-model="form.xhttpPaddingBytes"
              :placeholder="t('agents.modals.inboundEditor.xhttpPaddingPlaceholder')"
              class="font-mono"
              size="sm"
              type="text"
            />
          </InboundFormField>

          <div class="sm:col-span-12">
            <label class="setting-switch-card cursor-pointer select-none">
              <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.noGrpcHeaderLabel') }}</span>
              <Switch v-model="form.xhttpNoGrpcHeader" />
            </label>
          </div>

          <InboundFormField :label="t('agents.modals.inboundEditor.customHeadersLabel')" class="sm:col-span-12">
            <Textarea
              v-model="form.xhttpHeadersText"
              :placeholder="t('agents.modals.inboundEditor.customHeadersPlaceholder')"
              class="py-1.5 text-xs font-mono"
              rows="2"
            />
          </InboundFormField>
        </div>
      </div>
    </div>

    <!-- HTTPUpgrade -->
    <div v-else-if="form.network === 'httpupgrade'" class="grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3">
      <InboundFormField class="sm:col-span-6" label="Path">
        <Input v-model="form.httpupgradePath" class="font-mono" size="sm" type="text" />
      </InboundFormField>

      <InboundFormField class="sm:col-span-6" label="Host">
        <Input
          v-model="form.httpupgradeHost"
          :placeholder="t('agents.modals.inboundEditor.httpupgradeHostPlaceholder')"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <div class="sm:col-span-12">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{
            t('agents.modals.inboundEditor.acceptProxyProtocolLabel')
          }}</span>
          <Switch v-model="form.httpupgradeAcceptProxyProtocol" />
        </label>
      </div>

      <InboundFormField :label="t('agents.modals.inboundEditor.customHeadersLabel')" class="sm:col-span-12">
        <Textarea
          v-model="form.httpupgradeHeadersText"
          :placeholder="t('agents.modals.inboundEditor.customHeadersPlaceholder')"
          class="py-1.5 text-xs font-mono"
          rows="2"
        />
      </InboundFormField>
    </div>
  </div>
</template>
