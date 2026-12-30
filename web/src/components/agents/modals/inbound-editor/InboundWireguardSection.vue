<script lang="ts" setup>
import { Plus, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { splitCommaList } from '../../constants.js';
import InboundFormField from './InboundFormField.vue';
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
  <InboundFormField class="sm:col-span-6" label="SecretKey">
    <template #label-extra>
      <button
        :disabled="generatingWgKeys"
        class="font-medium text-fg-muted hover:text-fg underline-offset-2 hover:underline disabled:opacity-50 transition-colors"
        type="button"
        @click="emit('generate-keys')"
      >
        {{
          generatingWgKeys
            ? t('agents.modals.inboundEditor.wgGeneratingKeys')
            : t('agents.modals.inboundEditor.wgGenerateKeys')
        }}
      </button>
    </template>
    <Input
      v-model="form.wgSecretKey"
      :placeholder="t('agents.modals.inboundEditor.wgSecretKeyPlaceholder')"
      class="font-mono"
      size="sm"
      type="text"
    />
  </InboundFormField>

  <InboundFormField class="sm:col-span-6" label="PublicKey">
    <Input
      v-model="form.wgPublicKey"
      :placeholder="t('agents.modals.inboundEditor.wgPublicKeyPlaceholder')"
      class="bg-inset/60 font-mono text-fg-muted"
      readonly
      size="sm"
      type="text"
    />
  </InboundFormField>

  <InboundFormField :label="t('agents.modals.inboundEditor.wgSubnetMtuLabel')" class="sm:col-span-5">
    <Input v-model="form.wgSubnetIp" class="font-mono" placeholder="10.0.0.0" size="sm" type="text" />
  </InboundFormField>

  <InboundFormField class="sm:col-span-3" label="CIDR">
    <Input v-model.number="form.wgSubnetCidr" class="font-mono" max="32" min="1" size="sm" type="number" />
  </InboundFormField>

  <InboundFormField class="sm:col-span-4" label="MTU">
    <Input
      v-model.number="form.wgMtu"
      class="font-mono"
      max="9000"
      min="500"
      placeholder="1420"
      size="sm"
      type="number"
    />
  </InboundFormField>

  <InboundFormField class="sm:col-span-12" label="DNS">
    <Input v-model="form.wgDns" class="font-mono" placeholder="1.1.1.1, 1.0.0.1" size="sm" type="text" />
  </InboundFormField>

  <div class="sm:col-span-12">
    <label class="setting-switch-card cursor-pointer select-none">
      <span class="text-xs font-medium text-fg">noKernelTun</span>
      <Switch v-model="form.wgNoKernelTun" />
    </label>
  </div>

  <div class="sm:col-span-12 rounded-md border border-line bg-inset/40 p-3 space-y-2.5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <span class="font-medium text-xs text-fg">{{ t('agents.modals.inboundEditor.wgPeersHeader') }}</span>
      <Button size="xs" type="button" variant="secondary" @click="emit('add-peer')">
        <Plus class="h-3.5 w-3.5" />
        {{ t('agents.modals.inboundEditor.wgAddPeer') }}
      </Button>
    </div>
    <div
      v-if="form.wgPeers.length > 0"
      class="rounded-md border border-line divide-y divide-line-subtle overflow-hidden bg-card/40"
    >
      <div v-for="(peer, idx) in form.wgPeers" :key="idx" class="p-2.5 space-y-2">
        <div class="flex items-center justify-between">
          <span class="text-[11px] font-medium text-fg-muted">Peer #{{ idx + 1 }}</span>
          <button
            class="p-1 text-status-danger hover:bg-status-danger-bg rounded-sm transition-colors"
            type="button"
            @click="form.wgPeers.splice(idx, 1)"
          >
            <Trash2 class="h-3 w-3" />
          </button>
        </div>
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
          <Input v-model="peer.publicKey" class="font-mono" placeholder="Peer PublicKey" size="sm" type="text" />
          <Input
            :model-value="(peer.allowedIPs || []).join(',')"
            :placeholder="t('agents.modals.inboundEditor.wgAllowedIpsPlaceholder')"
            class="font-mono"
            size="sm"
            type="text"
            @update:model-value="(val) => (peer.allowedIPs = splitCommaList(String(val ?? '')))"
          />
          <Input
            v-model.number="peer.keepAlive"
            class="font-mono"
            min="0"
            placeholder="KeepAlive (s)"
            size="sm"
            type="number"
          />
        </div>
      </div>
    </div>
  </div>
</template>
