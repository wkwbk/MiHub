<script lang="ts" setup>
import { computed } from 'vue';
import { Plus, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { HY2_OBFS_OPTIONS, SS_METHOD_OPTIONS, TUIC_CC_OPTIONS } from '../../constants.js';
import type { CoreProtocolCapability } from '../../types.js';
import InboundFallbacksEditor from '../InboundFallbacksEditor.vue';
import InboundWireguardSection from './InboundWireguardSection.vue';
import {
  type InboundEditorFormState,
  MIXED_AUTH_OPTIONS,
  NONE_SENTINEL,
  SS_NETWORK_OPTIONS,
} from './useInboundEditorForm.js';

defineProps<{
  mode?: 'inline' | 'advanced';
  cap: CoreProtocolCapability;
  form: InboundEditorFormState;
  generatingWgKeys?: boolean;
  generatingVlessEnc?: boolean;
}>();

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
  <div class="space-y-3">
    <template v-if="mode === 'advanced' && form.protocol === 'vless'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <div class="flex items-center gap-1 sm:justify-end">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.vlessEncActionLabel') }}</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.vlessEncActionHint')" />
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            :disabled="generatingVlessEnc"
            class="inline-flex h-7 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg disabled:opacity-50"
            data-testid="generate-vless-enc-btn"
            type="button"
            @click="emit('generate-vless-enc-keys')"
          >
            {{
              generatingVlessEnc
                ? t('agents.modals.inboundEditor.generatingKeys')
                : t('agents.modals.inboundEditor.generateVlessEncKeypair')
            }}
          </button>
        </div>
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Decryption</span>
        <input
          v-model="form.decryption"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          placeholder="none"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Encryption</span>
        <input
          v-model="form.encryption"
          :placeholder="t('agents.modals.inboundEditor.encryptionPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label
        v-if="
          cap.supportsTestseed && form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')
        "
        class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
      >
        <span class="text-fg-muted sm:text-right">Vision Testseed</span>
        <input
          v-model="form.testseedText"
          :placeholder="t('agents.modals.inboundEditor.testseedPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <InboundFallbacksEditor
        v-if="
          cap.supportsFallbacks && form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')
        "
        v-model="form.fallbacks"
      />
    </template>

    <template v-else-if="mode === 'advanced' && form.protocol === 'trojan' && cap.supportsFallbacks">
      <InboundFallbacksEditor
        v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
        v-model="form.fallbacks"
      />
      <p v-else class="text-fg-muted py-2">
        {{ t('agents.modals.inboundEditor.trojanFallbacksHint') }}
      </p>
    </template>

    <template v-else-if="mode !== 'advanced' && form.protocol === 'shadowsocks'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.ssMethodLabel') }}</span>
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
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.ssPasswordLabel') }}</span>
        <input
          v-model="form.password"
          :placeholder="t('agents.modals.inboundEditor.ssPasswordPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.ssNetworkLabel') }}</span>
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
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">IV Check</span>
        <Switch v-model="form.ivCheck" :aria-label="t('agents.modals.inboundEditor.ivCheckAria')" />
      </div>
    </template>

    <template v-else-if="mode !== 'advanced' && form.protocol === 'wireguard'">
      <InboundWireguardSection
        :form="form"
        :generating-wg-keys="Boolean(generatingWgKeys)"
        @generate-keys="emit('generate-wg-keys')"
        @add-peer="emit('add-wg-peer')"
      />
    </template>

    <template v-else-if="mode !== 'advanced' && form.protocol === 'mixed'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.authModeLabel') }}</span>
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
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.udpForwardLabel') }}</span>
        <div class="flex items-center gap-3">
          <Switch v-model="form.mixedUdp" class="shrink-0" />
          <input
            v-if="form.mixedUdp"
            v-model="form.mixedIp"
            :placeholder="t('agents.modals.inboundEditor.udpIpPlaceholder')"
            class="flex-1 min-w-0 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
        </div>
      </div>
      <div v-if="form.mixedAuth === 'password'" class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-fg">{{ t('agents.modals.inboundEditor.authAccountsTitle') }}</span>
          <button
            class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover"
            type="button"
            @click="form.mixedAccounts.push({ user: '', pass: '' })"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.inboundEditor.addAccount') }}
          </button>
        </div>
        <div v-for="(acc, idx) in form.mixedAccounts" :key="idx" class="flex items-center gap-2">
          <input
            v-model="acc.user"
            :placeholder="t('agents.modals.inboundEditor.usernamePlaceholder')"
            class="flex-1 min-w-0 h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
          <input
            v-model="acc.pass"
            :placeholder="t('agents.modals.inboundEditor.passwordPlaceholder')"
            class="flex-1 min-w-0 h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
          <button
            class="p-1 shrink-0 text-status-danger hover:bg-status-danger-bg rounded-sm"
            type="button"
            @click="form.mixedAccounts.splice(idx, 1)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </template>

    <template v-else-if="mode !== 'advanced' && form.protocol === 'http'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.transparentModeLabel') }}</span>
        <Switch
          v-model="form.httpAllowTransparent"
          :aria-label="t('agents.modals.inboundEditor.allowTransparentAria')"
        />
      </div>
      <div class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-fg">{{ t('agents.modals.inboundEditor.httpAuthAccountsTitle') }}</span>
          <button
            class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover"
            type="button"
            @click="form.httpAccounts.push({ user: '', pass: '' })"
          >
            <Plus class="h-3.5 w-3.5" />
            {{ t('agents.modals.inboundEditor.addAccount') }}
          </button>
        </div>
        <div v-for="(acc, idx) in form.httpAccounts" :key="idx" class="flex items-center gap-2">
          <input
            v-model="acc.user"
            :placeholder="t('agents.modals.inboundEditor.usernamePlaceholder')"
            class="flex-1 min-w-0 h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
          <input
            v-model="acc.pass"
            :placeholder="t('agents.modals.inboundEditor.passwordPlaceholder')"
            class="flex-1 min-w-0 h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
          />
          <button
            class="p-1 shrink-0 text-status-danger hover:bg-status-danger-bg rounded-sm"
            type="button"
            @click="form.httpAccounts.splice(idx, 1)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </template>

    <template v-else-if="mode !== 'advanced' && form.protocol === 'dokodemo-door'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tunnelDestAddrLabel') }}</span>
        <input
          v-model="form.tunnelAddress"
          :placeholder="t('agents.modals.inboundEditor.tunnelDestAddrPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tunnelDestPortLabel') }}</span>
        <input
          v-model.number="form.tunnelPort"
          class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          max="65535"
          min="0"
          type="number"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tunnelNetworkLabel') }}</span>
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
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <div class="flex items-center gap-1 sm:justify-end">
          <span class="text-fg-muted">FollowRedirect</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.followRedirectHint')" />
        </div>
        <div class="flex items-center gap-2">
          <Switch v-model="form.tunnelFollowRedirect" />
        </div>
      </div>
    </template>

    <template v-else-if="mode !== 'advanced' && (form.protocol === 'hysteria2' || form.protocol === 'hysteria')">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <div class="flex items-center gap-1 sm:justify-end">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.hy2UpLabel') }}</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.hy2MbpsHint')" />
        </div>
        <input
          v-model.number="form.hy2UpMbps"
          class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          min="0"
          type="number"
        />
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <div class="flex items-center gap-1 sm:justify-end">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.hy2DownLabel') }}</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.hy2MbpsHint')" />
        </div>
        <input
          v-model.number="form.hy2DownMbps"
          class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          min="0"
          type="number"
        />
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.hy2ObfsModeLabel') }}</span>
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
      </div>
      <label
        v-if="form.hy2ObfsType === 'salamander'"
        class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
      >
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.hy2ObfsPassLabel') }}</span>
        <input
          v-model="form.hy2ObfsPassword"
          :placeholder="t('agents.modals.inboundEditor.hy2ObfsPassPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.hy2PortHoppingLabel') }}</span>
        <input
          v-model="form.hy2PortHopping"
          :placeholder="t('agents.modals.inboundEditor.hy2PortHoppingPlaceholder')"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          type="text"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <div class="flex items-center gap-1 sm:justify-end">
          <span class="text-fg-muted">{{ t('agents.modals.inboundEditor.hy2IgnoreClientLabel') }}</span>
          <SettingHelpTip :content="t('agents.modals.inboundEditor.hy2IgnoreClientHint')" />
        </div>
        <div class="flex flex-wrap items-center gap-2.5">
          <Switch
            v-model="form.hy2IgnoreClientBandwidth"
            :aria-label="t('agents.modals.inboundEditor.hy2IgnoreClientAria')"
          />
        </div>
      </div>
    </template>

    <template v-else-if="mode !== 'advanced' && form.protocol === 'tuic'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tuicCcLabel') }}</span>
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
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.tuicZeroRttLabel') }}</span>
        <Switch v-model="form.tuicZeroRttHandshake" :aria-label="t('agents.modals.inboundEditor.tuicZeroRttAria')" />
      </div>
    </template>
  </div>
</template>
