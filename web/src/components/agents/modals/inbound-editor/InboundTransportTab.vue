<script setup lang="ts">
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { KCP_HEADER_OPTIONS, NETWORK_OPTIONS, XHTTP_MODE_OPTIONS } from '../../constants.js';
import InboundSockoptSection from '../InboundSockoptSection.vue';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

defineProps<{
  form: InboundEditorFormState;
}>();
</script>

<template>
  <div class="space-y-3">
    <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
      <span class="text-fg-muted sm:text-right">传输协议</span>
      <Select
        :model-value="form.network"
        @update:model-value="(val) => { form.network = String(val) as typeof form.network; }"
      >
        <SelectTrigger size="sm">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem v-for="opt in NETWORK_OPTIONS" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </SelectItem>
        </SelectContent>
      </Select>
    </div>

    <template v-if="form.network === 'tcp'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ProxyProtocol</span>
        <Switch v-model="form.tcpAcceptProxyProtocol" aria-label="acceptProxyProtocol" />
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">HTTP 伪装</span>
        <Switch v-model="form.tcpHttpHeader" aria-label="启用 TCP HTTP 头伪装" />
      </div>
      <template v-if="form.tcpHttpHeader">
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">请求 Path</span>
          <input
            v-model="form.tcpHttpPath"
            type="text"
            placeholder="/,/api"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
          <span class="text-fg-muted sm:text-right">请求 Host</span>
          <input
            v-model="form.tcpHttpHost"
            type="text"
            placeholder="逗号分隔，如 www.example.com"
            class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
      </template>
    </template>

    <template v-else-if="form.network === 'kcp'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">伪装类型</span>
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
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Seed 密钥</span>
        <input
          v-model="form.kcpSeed"
          type="text"
          placeholder="可选混淆密码"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">MTU</span>
          <input
            v-model.number="form.kcpMtu"
            type="number"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">TTI (ms)</span>
          <input
            v-model.number="form.kcpTti"
            type="number"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">上行 Mbps</span>
          <input
            v-model.number="form.kcpUplinkCapacity"
            type="number"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">下行 Mbps</span>
          <input
            v-model.number="form.kcpDownlinkCapacity"
            type="number"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">BBR 拥塞控制</span>
        <Switch v-model="form.kcpCongestion" />
      </div>
    </template>

    <template v-else-if="form.network === 'ws'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">WS Path</span>
        <input
          v-model="form.wsPath"
          type="text"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">WS Host</span>
        <input
          v-model="form.wsHost"
          type="text"
          placeholder="可选"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ProxyProtocol / 心跳</span>
        <div class="flex flex-wrap items-center gap-3">
          <Switch v-model="form.wsAcceptProxyProtocol" />
          <span class="text-fg-muted">heartbeatPeriod(s):</span>
          <input
            v-model.number="form.wsHeartbeatPeriod"
            type="number"
            min="0"
            class="w-24 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </div>
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-1.5">自定义 Headers</span>
        <textarea
          v-model="form.wsHeadersText"
          rows="2"
          placeholder="每行一条 Header: Value"
          class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
    </template>

    <template v-else-if="form.network === 'grpc'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ServiceName</span>
        <input
          v-model="form.grpcServiceName"
          type="text"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Authority</span>
        <input
          v-model="form.grpcAuthority"
          type="text"
          placeholder="可选 HTTP/2 :authority"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">MultiMode / 超时</span>
        <div class="flex flex-wrap items-center gap-3">
          <Switch v-model="form.grpcMultiMode" />
          <input
            v-model.number="form.grpcIdleTimeout"
            type="number"
            min="0"
            placeholder="idle(s)"
            class="w-24 h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
          <input
            v-model.number="form.grpcHealthCheckTimeout"
            type="number"
            min="0"
            placeholder="health(s)"
            class="w-24 h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </div>
      </div>
    </template>

    <template v-else-if="form.network === 'xhttp'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">XHTTP Path</span>
        <input
          v-model="form.xhttpPath"
          type="text"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">XHTTP Host</span>
        <input
          v-model="form.xhttpHost"
          type="text"
          placeholder="可选"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">XHTTP Mode</span>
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
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">scMaxEachPostBytes</span>
          <input
            v-model="form.xhttpScMaxEachPostBytes"
            type="text"
            placeholder="如 1000000"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">scMinPostsIntervalMs</span>
          <input
            v-model="form.xhttpScMinPostsIntervalMs"
            type="text"
            placeholder="如 30"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[11px] text-fg-muted">xPaddingBytes</span>
          <input
            v-model="form.xhttpPaddingBytes"
            type="text"
            placeholder="如 100-1000"
            class="w-full h-8 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
        </label>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">noGRPCHeader</span>
        <Switch v-model="form.xhttpNoGrpcHeader" />
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-1.5">自定义 Headers</span>
        <textarea
          v-model="form.xhttpHeadersText"
          rows="2"
          placeholder="每行一条 Header: Value"
          class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
    </template>

    <template v-else-if="form.network === 'httpupgrade'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Path</span>
        <input
          v-model="form.httpupgradePath"
          type="text"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Host</span>
        <input
          v-model="form.httpupgradeHost"
          type="text"
          placeholder="可选（CDN 回源域名）"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">ProxyProtocol</span>
        <Switch v-model="form.httpupgradeAcceptProxyProtocol" />
      </div>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right pt-1.5">自定义 Headers</span>
        <textarea
          v-model="form.httpupgradeHeadersText"
          rows="2"
          placeholder="每行一条 Header: Value"
          class="w-full px-3 py-1.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
    </template>

    <InboundSockoptSection v-model="form.sockopt" :network="form.network" />
  </div>
</template>
