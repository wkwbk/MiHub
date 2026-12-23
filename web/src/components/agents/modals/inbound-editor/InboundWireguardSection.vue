<script lang="ts" setup>
import { Plus, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { splitCommaList } from '../../constants.js';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

defineProps<{
  form: InboundEditorFormState;
  generatingWgKeys: boolean;
}>();

const emit = defineEmits<{
  'generate-keys': [];
  'add-peer': [];
}>();

const { t } = useI18n();
</script>

<template>
  <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">SecretKey</span>
    <div class="flex gap-1.5">
      <input
        v-model="form.wgSecretKey"
        :placeholder="t('agents.modals.inboundEditor.wgSecretKeyPlaceholder')"
        class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        type="text"
      />
      <button
        :disabled="generatingWgKeys"
        class="inline-flex h-8 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg"
        type="button"
        @click="emit('generate-keys')"
      >
        {{
          generatingWgKeys
            ? t('agents.modals.inboundEditor.wgGeneratingKeys')
            : t('agents.modals.inboundEditor.wgGenerateKeys')
        }}
      </button>
    </div>
  </div>
  <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">PublicKey</span>
    <input
      v-model="form.wgPublicKey"
      :placeholder="t('agents.modals.inboundEditor.wgPublicKeyPlaceholder')"
      class="w-full h-8 px-3 rounded-md border border-line bg-inset/60 text-xs font-mono text-fg-muted"
      readonly
      type="text"
    />
  </label>
  <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.wgSubnetMtuLabel') }}</span>
    <div class="flex flex-wrap gap-2">
      <input
        v-model="form.wgSubnetIp"
        class="w-32 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        placeholder="10.0.0.0"
        type="text"
      />
      <input
        v-model.number="form.wgSubnetCidr"
        class="w-16 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        max="32"
        min="1"
        type="number"
      />
      <input
        v-model.number="form.wgMtu"
        class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        max="9000"
        min="500"
        placeholder="MTU"
        type="number"
      />
    </div>
  </div>
  <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">DNS / noKernelTun</span>
    <div class="flex flex-wrap items-center gap-3">
      <input
        v-model="form.wgDns"
        class="flex-1 min-w-45 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        placeholder="1.1.1.1, 1.0.0.1"
        type="text"
      />
      <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
        <Switch v-model="form.wgNoKernelTun" />
        <span>noKernelTun</span>
      </label>
    </div>
  </label>

  <div class="border-t border-line-subtle pt-3 space-y-2.5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span class="font-medium text-fg">{{ t('agents.modals.inboundEditor.wgPeersHeader') }}</span>
      <button
        class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover"
        type="button"
        @click="emit('add-peer')"
      >
        <Plus class="h-3.5 w-3.5" />
        {{ t('agents.modals.inboundEditor.wgAddPeer') }}
      </button>
    </div>
    <div
      v-if="form.wgPeers.length > 0"
      class="rounded-md border border-line divide-y divide-line-subtle overflow-hidden bg-inset/20"
    >
      <div
        v-for="(peer, idx) in form.wgPeers"
        :key="idx"
        class="p-2.5 space-y-1.5"
      >
        <div class="flex items-center justify-between">
          <span class="text-[11px] text-fg-muted">Peer #{{ idx + 1 }}</span>
          <button
            class="p-1 text-status-danger hover:bg-status-danger-bg rounded-sm"
            type="button"
            @click="form.wgPeers.splice(idx, 1)"
          >
            <Trash2 class="h-3 w-3" />
          </button>
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
          <input
            v-model="peer.publicKey"
            class="h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            placeholder="Peer PublicKey"
            type="text"
          />
          <input
            :placeholder="t('agents.modals.inboundEditor.wgAllowedIpsPlaceholder')"
            :value="(peer.allowedIPs || []).join(',')"
            class="h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            type="text"
            @input="peer.allowedIPs = splitCommaList(($event.target as HTMLInputElement).value)"
          />
          <input
            v-model.number="peer.keepAlive"
            class="h-7 px-2 rounded-md border border-line bg-inset text-xs font-mono text-fg"
            min="0"
            placeholder="KeepAlive (s)"
            type="number"
          />
        </div>
      </div>
    </div>
  </div>
</template>
