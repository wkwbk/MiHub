<script setup lang="ts">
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
        type="text"
        :placeholder="t('agents.modals.inboundEditor.wgSecretKeyPlaceholder')"
        class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
      />
      <button
        type="button"
        class="inline-flex h-8 px-2.5 items-center rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg"
        :disabled="generatingWgKeys"
        @click="emit('generate-keys')"
      >
        {{ generatingWgKeys ? t('agents.modals.inboundEditor.wgGeneratingKeys') : t('agents.modals.inboundEditor.wgGenerateKeys') }}
      </button>
    </div>
  </div>
  <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">PublicKey</span>
    <input
      v-model="form.wgPublicKey"
      type="text"
      readonly
      :placeholder="t('agents.modals.inboundEditor.wgPublicKeyPlaceholder')"
      class="w-full h-8 px-3 rounded-md border border-line bg-inset/60 text-xs font-mono text-fg-muted"
    />
  </label>
  <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">{{ t('agents.modals.inboundEditor.wgSubnetMtuLabel') }}</span>
    <div class="flex flex-wrap gap-2">
      <input
        v-model="form.wgSubnetIp"
        type="text"
        placeholder="10.0.0.0"
        class="w-32 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
      />
      <input
        v-model.number="form.wgSubnetCidr"
        type="number"
        min="1"
        max="32"
        class="w-16 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
      />
      <input
        v-model.number="form.wgMtu"
        type="number"
        min="500"
        max="9000"
        placeholder="MTU"
        class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
      />
    </div>
  </div>
  <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
    <span class="text-fg-muted sm:text-right">DNS / noKernelTun</span>
    <div class="flex flex-wrap items-center gap-3">
      <input
        v-model="form.wgDns"
        type="text"
        placeholder="1.1.1.1, 1.0.0.1"
        class="flex-1 min-w-[180px] h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
      />
      <label class="inline-flex items-center gap-2 text-fg-muted cursor-pointer">
        <Switch v-model="form.wgNoKernelTun" />
        <span>noKernelTun</span>
      </label>
    </div>
  </label>

  <div class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span class="font-medium text-fg">{{ t('agents.modals.inboundEditor.wgPeersHeader') }}</span>
      <button
        type="button"
        class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover"
        @click="emit('add-peer')"
      >
        <Plus class="h-3.5 w-3.5" /> {{ t('agents.modals.inboundEditor.wgAddPeer') }}
      </button>
    </div>
    <div v-for="(peer, idx) in form.wgPeers" :key="idx" class="rounded border border-line bg-elevated-card p-2 space-y-1.5">
      <div class="flex items-center justify-between">
        <span class="text-[11px] text-fg-muted">Peer #{{ idx + 1 }}</span>
        <button
          type="button"
          class="p-1 text-status-danger hover:bg-status-danger-bg rounded"
          @click="form.wgPeers.splice(idx, 1)"
        >
          <Trash2 class="h-3 w-3" />
        </button>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
        <input
          v-model="peer.publicKey"
          type="text"
          placeholder="Peer PublicKey"
          class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
        />
        <input
          :value="(peer.allowedIPs || []).join(',')"
          type="text"
          :placeholder="t('agents.modals.inboundEditor.wgAllowedIpsPlaceholder')"
          class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          @input="peer.allowedIPs = splitCommaList(($event.target as HTMLInputElement).value)"
        />
        <input
          v-model.number="peer.keepAlive"
          type="number"
          min="0"
          placeholder="KeepAlive (s)"
          class="h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
        />
      </div>
    </div>
  </div>
</template>
