<script lang="ts" setup>
import { computed } from 'vue';
import { Plus, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { HY2_OBFS_OPTIONS, SS_METHOD_OPTIONS, TUIC_CC_OPTIONS } from '../../constants.js';
import type { CoreProtocolCapability } from '../../types.js';
import InboundFallbacksEditor from '../InboundFallbacksEditor.vue';
import InboundFormField from './InboundFormField.vue';
import InboundWireguardSection from './InboundWireguardSection.vue';
import {
  type InboundEditorFormState,
  MIXED_AUTH_OPTIONS,
  NONE_SENTINEL,
  SS_NETWORK_OPTIONS,
} from './useInboundEditorForm.js';

withDefaults(
  defineProps<{
    mode?: 'inline' | 'advanced';
    bare?: boolean;
    hasTrailingSchema?: boolean;
    cap: CoreProtocolCapability;
    form: InboundEditorFormState;
    generatingWgKeys?: boolean;
    generatingVlessEnc?: boolean;
  }>(),
  {
    mode: 'inline',
    bare: false,
    hasTrailingSchema: false,
    generatingWgKeys: false,
    generatingVlessEnc: false,
  },
);

const emit = defineEmits<{
  'generate-wg-keys': [];
  'add-wg-peer': [];
  'generate-vless-enc-keys': [];
}>();

const { t } = useI18n();

const ssNetworkOptions = computed(() =>
  SS_NETWORK_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'tcp'
        ? t('agents.modals.inboundEditor.ssNetTcpOnly')
        : opt.value === 'udp'
          ? t('agents.modals.inboundEditor.ssNetUdpOnly')
          : opt.label,
  })),
);

const mixedAuthOptions = computed(() =>
  MIXED_AUTH_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'noauth'
        ? t('agents.modals.inboundEditor.mixedNoAuth')
        : t('agents.modals.inboundEditor.mixedPassword'),
  })),
);
</script>

<template>
  <div :class="bare ? 'contents' : 'grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3'">
    <!-- VLESS Advanced (Tab 3) -->
    <template v-if="mode === 'advanced' && form.protocol === 'vless'">
      <div
        class="sm:col-span-12 rounded-md border border-line bg-inset/40 px-3 py-2.5 flex flex-wrap items-center justify-between gap-2"
      >
        <div class="flex items-center gap-1.5 min-w-0">
          <span class="font-medium text-xs text-fg">{{ t('agents.modals.inboundEditor.vlessEncActionLabel') }}</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.vlessEncActionHint')" />
        </div>
        <Button
          :disabled="generatingVlessEnc"
          data-testid="generate-vless-enc-btn"
          size="xs"
          type="button"
          variant="secondary"
          @click="emit('generate-vless-enc-keys')"
        >
          {{
            generatingVlessEnc
              ? t('agents.modals.inboundEditor.generatingKeys')
              : t('agents.modals.inboundEditor.generateVlessEncKeypair')
          }}
        </Button>
      </div>

      <InboundFormField class="sm:col-span-6" label="Decryption">
        <Input v-model="form.decryption" class="font-mono" placeholder="none" size="sm" type="text" />
      </InboundFormField>

      <InboundFormField class="sm:col-span-6" label="Encryption">
        <Input
          v-model="form.encryption"
          :placeholder="t('agents.modals.inboundEditor.encryptionPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <InboundFormField
        v-if="
          cap.supportsTestseed && form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')
        "
        class="sm:col-span-12"
        label="Vision Testseed"
      >
        <Input
          v-model="form.testseedText"
          :placeholder="t('agents.modals.inboundEditor.testseedPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <div
        v-if="
          cap.supportsFallbacks && form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')
        "
        class="sm:col-span-12"
      >
        <InboundFallbacksEditor v-model="form.fallbacks" />
      </div>
    </template>

    <!-- Trojan Advanced (Tab 3) -->
    <template v-else-if="mode === 'advanced' && form.protocol === 'trojan' && cap.supportsFallbacks">
      <div class="sm:col-span-12">
        <InboundFallbacksEditor
          v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
          v-model="form.fallbacks"
        />
        <p v-else class="text-fg-muted py-1">
          {{ t('agents.modals.inboundEditor.trojanFallbacksHint') }}
        </p>
      </div>
    </template>

    <!-- Shadowsocks / SS2022 -->
    <template v-else-if="mode !== 'advanced' && form.protocol === 'shadowsocks'">
      <InboundFormField :label="t('agents.modals.inboundEditor.ssMethodLabel')" class="sm:col-span-6">
        <Select v-model="form.method">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in SS_METHOD_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.ssNetworkLabel')" class="sm:col-span-6">
        <Select v-model="form.ssNetwork">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in ssNetworkOptions" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.ssPasswordLabel')" class="sm:col-span-12">
        <Input
          v-model="form.password"
          :placeholder="t('agents.modals.inboundEditor.ssPasswordPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <div class="sm:col-span-12 order-last">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">IV Check</span>
          <Switch v-model="form.ivCheck" :aria-label="t('agents.modals.inboundEditor.ivCheckAria')" />
        </label>
      </div>
    </template>

    <!-- WireGuard -->
    <template v-else-if="mode !== 'advanced' && form.protocol === 'wireguard'">
      <InboundWireguardSection
        :form="form"
        :generating-wg-keys="Boolean(generatingWgKeys)"
        @generate-keys="emit('generate-wg-keys')"
        @add-peer="emit('add-wg-peer')"
      />
    </template>

    <!-- Mixed (SOCKS + HTTP) -->
    <template v-else-if="mode !== 'advanced' && form.protocol === 'mixed'">
      <InboundFormField
        :class="form.mixedUdp ? 'sm:col-span-6' : 'sm:col-span-12'"
        :label="t('agents.modals.inboundEditor.authModeLabel')"
      >
        <Select v-model="form.mixedAuth">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in mixedAuthOptions" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <InboundFormField
        v-if="form.mixedUdp"
        :label="t('agents.modals.inboundEditor.udpForwardLabel')"
        class="sm:col-span-6"
      >
        <Input
          v-model="form.mixedIp"
          :placeholder="t('agents.modals.inboundEditor.udpIpPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <div class="sm:col-span-12">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.udpForwardLabel') }}</span>
          <Switch v-model="form.mixedUdp" class="shrink-0" />
        </label>
      </div>

      <div
        v-if="form.mixedAuth === 'password'"
        class="sm:col-span-12 rounded-md border border-line bg-inset/40 p-3 space-y-2.5"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-xs text-fg">{{ t('agents.modals.inboundEditor.authAccountsTitle') }}</span>
          <Button size="xs" type="button" variant="secondary" @click="form.mixedAccounts.push({ user: '', pass: '' })">
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.inboundEditor.addAccount') }}
          </Button>
        </div>
        <div v-for="(acc, idx) in form.mixedAccounts" :key="idx" class="flex items-center gap-2">
          <Input
            v-model="acc.user"
            :placeholder="t('agents.modals.inboundEditor.usernamePlaceholder')"
            class="flex-1 min-w-0 font-mono"
            size="sm"
            type="text"
          />
          <Input
            v-model="acc.pass"
            :placeholder="t('agents.modals.inboundEditor.passwordPlaceholder')"
            class="flex-1 min-w-0 font-mono"
            size="sm"
            type="text"
          />
          <button
            class="p-1.5 shrink-0 text-status-danger hover:bg-status-danger-bg rounded-md transition-colors"
            type="button"
            @click="form.mixedAccounts.splice(idx, 1)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </template>

    <!-- HTTP Proxy -->
    <template v-else-if="mode !== 'advanced' && form.protocol === 'http'">
      <div class="sm:col-span-12">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.transparentModeLabel') }}</span>
          <Switch
            v-model="form.httpAllowTransparent"
            :aria-label="t('agents.modals.inboundEditor.allowTransparentAria')"
          />
        </label>
      </div>

      <div class="sm:col-span-12 rounded-md border border-line bg-inset/40 p-3 space-y-2.5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-xs text-fg">{{ t('agents.modals.inboundEditor.httpAuthAccountsTitle') }}</span>
          <Button size="xs" type="button" variant="secondary" @click="form.httpAccounts.push({ user: '', pass: '' })">
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.inboundEditor.addAccount') }}
          </Button>
        </div>
        <div v-for="(acc, idx) in form.httpAccounts" :key="idx" class="flex items-center gap-2">
          <Input
            v-model="acc.user"
            :placeholder="t('agents.modals.inboundEditor.usernamePlaceholder')"
            class="flex-1 min-w-0 font-mono"
            size="sm"
            type="text"
          />
          <Input
            v-model="acc.pass"
            :placeholder="t('agents.modals.inboundEditor.passwordPlaceholder')"
            class="flex-1 min-w-0 font-mono"
            size="sm"
            type="text"
          />
          <button
            class="p-1.5 shrink-0 text-status-danger hover:bg-status-danger-bg rounded-md transition-colors"
            type="button"
            @click="form.httpAccounts.splice(idx, 1)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </template>

    <!-- Dokodemo-door -->
    <template v-else-if="mode !== 'advanced' && form.protocol === 'dokodemo-door'">
      <InboundFormField :label="t('agents.modals.inboundEditor.tunnelDestAddrLabel')" class="sm:col-span-7">
        <Input
          v-model="form.tunnelAddress"
          :placeholder="t('agents.modals.inboundEditor.tunnelDestAddrPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.tunnelDestPortLabel')" class="sm:col-span-5">
        <Input v-model.number="form.tunnelPort" class="font-mono" max="65535" min="0" size="sm" type="number" />
      </InboundFormField>

      <InboundFormField :label="t('agents.modals.inboundEditor.tunnelNetworkLabel')" class="sm:col-span-12">
        <Select v-model="form.tunnelNetwork">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in ssNetworkOptions" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <div class="sm:col-span-12 order-last">
        <label class="setting-switch-card cursor-pointer select-none">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="text-xs font-medium text-fg">FollowRedirect</span>
            <SettingHelpTip :content="t('agents.modals.inboundEditor.followRedirectHint')" />
          </div>
          <Switch v-model="form.tunnelFollowRedirect" />
        </label>
      </div>
    </template>

    <!-- Hysteria2 (sing-box & Xray native hysteria) -->
    <template v-else-if="mode !== 'advanced' && (form.protocol === 'hysteria2' || form.protocol === 'hysteria')">
      <InboundFormField
        :help="t('agents.modals.inboundEditor.hy2MbpsHint')"
        :label="t('agents.modals.inboundEditor.hy2UpLabel')"
        class="sm:col-span-6"
      >
        <div class="relative flex items-center">
          <Input v-model.number="form.hy2UpMbps" class="pr-14 font-mono" min="0" size="sm" type="number" />
          <span class="pointer-events-none absolute right-2.5 font-mono text-[11px] text-fg-muted">
            {{ t('agents.modals.inboundEditor.unitMbps') }}
          </span>
        </div>
      </InboundFormField>

      <InboundFormField
        :help="t('agents.modals.inboundEditor.hy2MbpsHint')"
        :label="t('agents.modals.inboundEditor.hy2DownLabel')"
        class="sm:col-span-6"
      >
        <div class="relative flex items-center">
          <Input v-model.number="form.hy2DownMbps" class="pr-14 font-mono" min="0" size="sm" type="number" />
          <span class="pointer-events-none absolute right-2.5 font-mono text-[11px] text-fg-muted">
            {{ t('agents.modals.inboundEditor.unitMbps') }}
          </span>
        </div>
      </InboundFormField>

      <InboundFormField
        :class="form.hy2ObfsType === 'salamander' ? 'sm:col-span-6' : 'sm:col-span-12'"
        :label="t('agents.modals.inboundEditor.hy2ObfsModeLabel')"
      >
        <Select
          :model-value="form.hy2ObfsType || NONE_SENTINEL"
          @update:model-value="
            (val) => {
              form.hy2ObfsType = (val === NONE_SENTINEL ? '' : String(val ?? '')) as typeof form.hy2ObfsType;
            }
          "
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem
              v-for="opt in HY2_OBFS_OPTIONS"
              :key="opt.value || NONE_SENTINEL"
              :value="opt.value || NONE_SENTINEL"
            >
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <InboundFormField
        v-if="form.hy2ObfsType === 'salamander'"
        :label="t('agents.modals.inboundEditor.hy2ObfsPassLabel')"
        class="sm:col-span-6"
        required
      >
        <Input
          v-model="form.hy2ObfsPassword"
          :placeholder="t('agents.modals.inboundEditor.hy2ObfsPassPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <InboundFormField
        :class="hasTrailingSchema ? 'sm:col-span-6' : 'sm:col-span-12'"
        :label="t('agents.modals.inboundEditor.hy2PortHoppingLabel')"
      >
        <Input
          v-model="form.hy2PortHopping"
          :placeholder="t('agents.modals.inboundEditor.hy2PortHoppingPlaceholder')"
          class="font-mono"
          size="sm"
          type="text"
        />
      </InboundFormField>

      <div class="sm:col-span-12 order-last">
        <label class="setting-switch-card cursor-pointer select-none">
          <div class="min-w-0">
            <div class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.hy2IgnoreClientLabel') }}</div>
            <p class="mt-0.5 text-[11px] text-fg-muted">{{ t('agents.modals.inboundEditor.hy2IgnoreClientHint') }}</p>
          </div>
          <Switch
            v-model="form.hy2IgnoreClientBandwidth"
            :aria-label="t('agents.modals.inboundEditor.hy2IgnoreClientAria')"
            class="shrink-0"
          />
        </label>
      </div>
    </template>

    <!-- TUIC v5 -->
    <template v-else-if="mode !== 'advanced' && form.protocol === 'tuic'">
      <InboundFormField :label="t('agents.modals.inboundEditor.tuicCcLabel')" class="sm:col-span-12">
        <Select
          :model-value="form.tuicCongestionControl"
          @update:model-value="
            (val) => {
              form.tuicCongestionControl = String(val) as typeof form.tuicCongestionControl;
            }
          "
        >
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in TUIC_CC_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </InboundFormField>

      <div class="sm:col-span-12 order-last">
        <label class="setting-switch-card cursor-pointer select-none">
          <span class="text-xs font-medium text-fg">{{ t('agents.modals.inboundEditor.tuicZeroRttLabel') }}</span>
          <Switch v-model="form.tuicZeroRttHandshake" :aria-label="t('agents.modals.inboundEditor.tuicZeroRttAria')" />
        </label>
      </div>
    </template>
  </div>
</template>
