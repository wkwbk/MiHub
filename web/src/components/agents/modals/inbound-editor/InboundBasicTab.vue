<script setup lang="ts">
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { INBOUND_PROTOCOL_OPTIONS, TRAFFIC_RESET_OPTIONS } from '../../constants.js';
import type { ProtocolName } from '../../types.js';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

defineProps<{
  form: InboundEditorFormState;
  workerOptions: Array<{ value: string; label: string }>;
}>();
</script>

<template>
  <div class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">启用</span>
      <div class="flex flex-wrap items-center gap-3">
        <Switch v-model="form.enabled" aria-label="启用该入站" />
        <span
          v-if="form.protocol === 'hysteria2' || form.protocol === 'tuic' || form.protocol === 'anytls'"
          class="text-[11px] text-fg-muted"
        >
          <code class="px-1 py-0.5 rounded bg-hover">sing-box</code> 按需托管
        </span>
      </div>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">目标主机</span>
      <Select v-model="form.workerId">
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in workerOptions" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">备注</span>
      <input
        v-model="form.remark"
        type="text"
        placeholder="如 JP-Reality-Main"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
      />
    </label>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">入站 Tag</span>
      <input
        v-model="form.tag"
        type="text"
        placeholder="留空自动生成，如 vless-24443（供路由规则 inboundTag 匹配）"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
      />
    </label>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">协议</span>
      <Select
        :model-value="form.protocol"
        @update:model-value="(val) => { form.protocol = String(val) as ProtocolName; }"
      >
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in INBOUND_PROTOCOL_OPTIONS" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">监听地址</span>
      <input
        v-model="form.listen"
        type="text"
        placeholder="留空或 0.0.0.0 监听全部网卡"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
      />
    </label>

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">端口</span>
      <input
        v-model.number="form.port"
        type="number"
        min="1"
        max="65535"
        class="w-full sm:w-36 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
      />
    </label>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">总流量 / 重置</span>
      <div class="flex flex-wrap items-center gap-2">
        <input
          v-model.number="form.totalGBInput"
          type="number"
          min="0"
          step="1"
          class="w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
        />
        <span class="text-[11px] text-fg-muted">GB（0=不限）</span>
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

    <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">到期时间</span>
      <input
        v-model="form.expiryLocal"
        type="datetime-local"
        class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg focus:border-line-strong focus:outline-none"
      />
    </label>

    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">分享覆盖</span>
      <div class="flex flex-col sm:flex-row gap-2">
        <input
          v-model="form.shareHost"
          type="text"
          placeholder="可选 NAT / CDN 域名（更多端点请用 Host 覆写页签）"
          class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
        />
        <input
          v-model.number="form.sharePort"
          type="number"
          min="0"
          max="65535"
          placeholder="端口(0=同上)"
          class="w-full sm:w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg font-mono focus:border-line-strong focus:outline-none"
        />
      </div>
    </div>
  </div>
</template>
