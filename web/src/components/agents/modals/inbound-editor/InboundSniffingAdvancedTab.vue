<script setup lang="ts">
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { SNIFFING_DEST_OPTIONS } from '../../constants.js';
import InboundSockoptSection from '../InboundSockoptSection.vue';
import { DEFAULT_RELAY_SENTINEL, type InboundEditorFormState } from './useInboundEditorForm.js';

defineProps<{
  tab: 'sniffing' | 'advanced';
  form: InboundEditorFormState;
  canTransport: boolean;
  relayTargetOptions: Array<{ value: string; label: string }>;
  showJsonPreview: boolean;
  previewPayloadJson: string;
}>();

const emit = defineEmits<{
  'toggle-sniff-dest': [dest: string];
  'update:show-json-preview': [value: boolean];
}>();
</script>

<template>
  <div v-if="tab === 'sniffing'" class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">开启流量嗅探</span>
      <Switch v-model="form.sniffingEnabled" aria-label="开启流量嗅探 (Sniffing)" />
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">destOverride</span>
      <div class="flex flex-wrap gap-2">
        <button
          v-for="dest in SNIFFING_DEST_OPTIONS"
          :key="dest"
          type="button"
          class="px-2.5 py-1 rounded border text-[11px] font-mono transition-colors"
          :class="
            form.sniffDestOverride.includes(dest)
              ? 'border-accent bg-accent/15 text-fg font-medium'
              : 'border-line bg-inset text-fg-muted'
          "
          @click="emit('toggle-sniff-dest', dest)"
        >
          {{ dest }}
        </button>
      </div>
    </div>
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">嗅探模式</span>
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
      <span class="text-fg-muted sm:text-right">排除域名</span>
      <input
        v-model="form.sniffDomainsExcluded"
        type="text"
        placeholder="逗号分隔，如 courier.push.apple.com"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
      />
    </label>
  </div>

  <div v-else class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">跨机中转出口</span>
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
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right pt-0.5">编排说明</span>
      <p v-if="form.relayTargetWorkerId" class="text-[11px] text-sky-600 dark:text-sky-400 leading-relaxed">
        保存后将为目标主机自动检查/创建内部 VLESS+REALITY 落地入站，并把当前入站所有流量定向中转至该主机。
      </p>
      <p v-else class="text-[11px] text-fg-muted leading-relaxed">
        选择其他在线主机即可一键组建双机链式落地中转；保留默认则按该主机的出站及路由规则处理流量。
      </p>
    </div>

    <InboundSockoptSection
      v-if="!canTransport && (form.protocol === 'dokodemo-door' || form.protocol === 'wireguard')"
      v-model="form.sockopt"
      :network="form.network"
    />

    <div class="border-t border-line pt-3 space-y-2">
      <div class="flex items-center justify-between">
        <span class="font-medium text-fg">下发负载 JSON 预览</span>
        <button
          type="button"
          class="text-[11px] text-sky-600 dark:text-sky-400 hover:underline"
          @click="emit('update:show-json-preview', !showJsonPreview)"
        >
          {{ showJsonPreview ? '收起 JSON' : '展开实时 JSON' }}
        </button>
      </div>
      <pre
        v-if="showJsonPreview"
        class="max-h-60 overflow-auto rounded-md border border-line bg-inset p-3 text-[11px] font-mono text-fg-muted leading-relaxed"
        >{{ previewPayloadJson }}</pre
      >
    </div>
  </div>
</template>
