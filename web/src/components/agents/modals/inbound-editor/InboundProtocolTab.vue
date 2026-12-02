<script setup lang="ts">
import { Plus, Trash2 } from '@lucide/vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { HY2_OBFS_OPTIONS, SS_METHOD_OPTIONS, TUIC_CC_OPTIONS } from '../../constants.js';
import InboundFallbacksEditor from '../InboundFallbacksEditor.vue';
import InboundWireguardSection from './InboundWireguardSection.vue';
import {
  MIXED_AUTH_OPTIONS,
  NONE_SENTINEL,
  SS_NETWORK_OPTIONS,
  type InboundEditorFormState,
} from './useInboundEditorForm.js';

defineProps<{
  form: InboundEditorFormState;
  generatingWgKeys: boolean;
}>();

const emit = defineEmits<{
  'generate-wg-keys': [];
  'add-wg-peer': [];
}>();
</script>

<template>
  <div class="space-y-3">
    <template v-if="form.protocol === 'vless'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Decryption</span>
        <input
          v-model="form.decryption"
          type="text"
          placeholder="none"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">Encryption</span>
        <input
          v-model="form.encryption"
          type="text"
          placeholder="none（分享链接加密参数）"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label
        v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
        class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
      >
        <span class="text-fg-muted sm:text-right">Vision Testseed</span>
        <input
          v-model="form.testseedText"
          type="text"
          placeholder="可选 4 个整数，如 900,500,900,256"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <InboundFallbacksEditor
        v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
        v-model="form.fallbacks"
      />
    </template>

    <template v-else-if="form.protocol === 'trojan'">
      <InboundFallbacksEditor
        v-if="form.network === 'tcp' && (form.security === 'tls' || form.security === 'reality')"
        v-model="form.fallbacks"
      />
      <p v-else class="text-fg-muted py-2">
        端口回落（Fallbacks）仅在传输层为 TCP 且安全层为 TLS / REALITY 时生效。
      </p>
    </template>

    <template v-else-if="form.protocol === 'shadowsocks'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">加密方式</span>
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
        <span class="text-fg-muted sm:text-right">服务端密码</span>
        <input
          v-model="form.password"
          type="text"
          placeholder="留空自动生成（SS2022 自动生成 Base64 PSK）"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">传输网络</span>
        <Select v-model="form.ssNetwork">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in SS_NETWORK_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">IV Check</span>
        <Switch v-model="form.ivCheck" aria-label="启用 Shadowsocks IV 检查" />
      </div>
    </template>

    <template v-else-if="form.protocol === 'wireguard'">
      <InboundWireguardSection
        :form="form"
        :generating-wg-keys="generatingWgKeys"
        @generate-keys="emit('generate-wg-keys')"
        @add-peer="emit('add-wg-peer')"
      />
    </template>

    <template v-else-if="form.protocol === 'mixed'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">认证模式</span>
        <Select v-model="form.mixedAuth">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in MIXED_AUTH_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">UDP 转发</span>
        <div class="flex items-center gap-3">
          <Switch v-model="form.mixedUdp" class="shrink-0" />
          <input
            v-if="form.mixedUdp"
            v-model="form.mixedIp"
            type="text"
            placeholder="UDP 监听 IP (如 127.0.0.1)"
            class="flex-1 min-w-0 h-8 px-2.5 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
        </div>
      </div>
      <div v-if="form.mixedAuth === 'password'" class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-fg">认证账号列表</span>
          <button
            type="button"
            class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover"
            @click="form.mixedAccounts.push({ user: '', pass: '' })"
          >
            <Plus class="h-3.5 w-3.5" /> 添加账号
          </button>
        </div>
        <div v-for="(acc, idx) in form.mixedAccounts" :key="idx" class="flex items-center gap-2">
          <input
            v-model="acc.user"
            type="text"
            placeholder="用户名"
            class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
          <input
            v-model="acc.pass"
            type="text"
            placeholder="密码"
            class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
          <button
            type="button"
            class="p-1 shrink-0 text-status-danger hover:bg-status-danger-bg rounded"
            @click="form.mixedAccounts.splice(idx, 1)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </template>

    <template v-else-if="form.protocol === 'http'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">透明代理模式</span>
        <Switch v-model="form.httpAllowTransparent" aria-label="允许透明代理" />
      </div>
      <div class="rounded-md border border-line bg-inset/50 p-3 space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="font-medium text-fg">Basic 认证账号（可选，留空为无认证）</span>
          <button
            type="button"
            class="inline-flex h-7 px-2.5 items-center gap-1 whitespace-nowrap shrink-0 rounded-md border border-line text-xs text-fg hover:bg-hover"
            @click="form.httpAccounts.push({ user: '', pass: '' })"
          >
            <Plus class="h-3.5 w-3.5" /> 添加账号
          </button>
        </div>
        <div v-for="(acc, idx) in form.httpAccounts" :key="idx" class="flex items-center gap-2">
          <input
            v-model="acc.user"
            type="text"
            placeholder="用户名"
            class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
          <input
            v-model="acc.pass"
            type="text"
            placeholder="密码"
            class="flex-1 min-w-0 h-7 px-2 rounded border border-line bg-inset text-xs font-mono text-fg"
          />
          <button
            type="button"
            class="p-1 shrink-0 text-status-danger hover:bg-status-danger-bg rounded"
            @click="form.httpAccounts.splice(idx, 1)"
          >
            <Trash2 class="h-3.5 w-3.5" />
          </button>
        </div>
      </div>
    </template>

    <template v-else-if="form.protocol === 'dokodemo-door'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">目标地址</span>
        <input
          v-model="form.tunnelAddress"
          type="text"
          placeholder="转发目的地 IP/域名（TProxy 模式可留空）"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">目标端口</span>
        <input
          v-model.number="form.tunnelPort"
          type="number"
          min="0"
          max="65535"
          class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">网络类型</span>
        <Select v-model="form.tunnelNetwork">
          <SelectTrigger size="sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="opt in SS_NETWORK_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">FollowRedirect</span>
        <div class="flex items-center gap-2">
          <Switch v-model="form.tunnelFollowRedirect" />
          <span class="text-[11px] text-fg-muted">配合「高级 / 预览」页签下的 Sockopt TProxy 使用</span>
        </div>
      </div>
    </template>

    <template v-else-if="form.protocol === 'hysteria2'">
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">上行带宽</span>
        <div class="flex items-center gap-2">
          <input
            v-model.number="form.hy2UpMbps"
            type="number"
            min="0"
            class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
          <span class="text-[11px] text-fg-muted">Mbps（0 不限 / BBR）</span>
        </div>
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">下行带宽</span>
        <div class="flex items-center gap-2">
          <input
            v-model.number="form.hy2DownMbps"
            type="number"
            min="0"
            class="w-32 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
          />
          <span class="text-[11px] text-fg-muted">Mbps（0 不限 / BBR）</span>
        </div>
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">混淆模式</span>
        <Select
          :model-value="form.hy2ObfsType || NONE_SENTINEL"
          @update:model-value="(val) => { form.hy2ObfsType = (val === NONE_SENTINEL ? '' : String(val ?? '')) as typeof form.hy2ObfsType; }"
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
        <span class="text-fg-muted sm:text-right">混淆密码</span>
        <input
          v-model="form.hy2ObfsPassword"
          type="text"
          placeholder="填写客户端一致的 Salamander 密钥"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">UDP 端口跳跃</span>
        <input
          v-model="form.hy2PortHopping"
          type="text"
          placeholder="如 20000-30000（Linux nftables，自动写入 mport=）"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg"
        />
      </label>
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">忽略客户端带宽</span>
        <div class="flex flex-wrap items-center gap-2.5">
          <Switch v-model="form.hy2IgnoreClientBandwidth" aria-label="忽略客户端上报带宽" />
          <span class="text-[11px] text-fg-muted">强制使用服务端 Brutal / BBR 速率控制</span>
        </div>
      </div>
    </template>

    <template v-else-if="form.protocol === 'tuic'">
      <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
        <span class="text-fg-muted sm:text-right">拥塞控制</span>
        <Select
          :model-value="form.tuicCongestionControl"
          @update:model-value="(val) => { form.tuicCongestionControl = String(val) as typeof form.tuicCongestionControl; }"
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
        <span class="text-fg-muted sm:text-right">0-RTT 握手</span>
        <Switch v-model="form.tuicZeroRttHandshake" aria-label="开启 0-RTT 握手加速" />
      </div>
    </template>
  </div>
</template>
