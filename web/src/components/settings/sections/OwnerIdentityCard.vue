<script lang="ts" setup>
import { ref } from 'vue';
import { ChevronDown, ChevronRight, Copy, Eye, EyeOff, KeyRound, Loader2, RefreshCw } from '@lucide/vue';
import type { UserSpec } from '@/components/agents/types.js';
import { fetchMembers, updateMember } from '@/lib/api.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useToastStore } from '@/stores/useToastStore.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import { Button } from '@/components/ui/button/index.js';

const { showToast } = useToastStore();

const expanded = ref(false);
const loading = ref(false);
const resetting = ref(false);
const showSecrets = ref(false);
const ownerUser = ref<UserSpec | null>(null);
const loadError = ref('');

function generateUuid(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  globalThis.crypto?.getRandomValues?.(bytes);
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}

function generatePassword(len = 20): string {
  const alphabet = 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789';
  const bytes = new Uint8Array(len);
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes);
  } else {
    for (let i = 0; i < len; i++) bytes[i] = Math.floor(Math.random() * 256);
  }
  return Array.from(bytes, (b) => alphabet[b % alphabet.length]).join('');
}

async function loadOwnerCredential() {
  loading.value = true;
  loadError.value = '';
  try {
    const list = await fetchMembers(true);
    const found = list.find((item) => item.member.isOwner || item.member.id === 'usr_owner');
    ownerUser.value = found?.member || null;
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : '读取默认身份凭据失败';
  } finally {
    loading.value = false;
  }
}

function toggleExpanded() {
  expanded.value = !expanded.value;
  if (expanded.value && !ownerUser.value && !loading.value) {
    void loadOwnerCredential();
  }
}

async function copyField(label: string, value?: string) {
  if (!value) return;
  const ok = await copyTextToClipboard(value);
  showToast(ok ? `已复制 ${label}` : '复制失败', ok ? 'success' : 'error');
}

async function handleResetOwnerCredentials() {
  if (!ownerUser.value || resetting.value) return;
  resetting.value = true;
  try {
    const updated = await updateMember(ownerUser.value.id, {
      uuid: generateUuid(),
      password: generatePassword(24),
    });
    ownerUser.value = updated;
    showToast('默认身份凭据已重置并同步下发至自建主机，请更新自用设备订阅。', 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : '重置默认身份凭据失败', 'error');
  } finally {
    resetting.value = false;
  }
}
</script>

<template>
  <SettingCard
    :icon="KeyRound"
    data-testid="owner-identity-card"
    description="个人自用主订阅链接默认使用内置 Owner 身份连接自建主机，无需单独创建分发成员。"
    title="默认身份（Owner）凭据管理"
  >
    <div class="space-y-3 text-xs">
      <button
        class="flex w-full items-center justify-between rounded-md border border-line bg-inset/40 px-3.5 py-2.5 text-left font-medium text-fg hover:bg-hover/60 transition-colors cursor-pointer"
        data-testid="owner-identity-toggle-btn"
        type="button"
        @click="toggleExpanded"
      >
        <span>展开查看或重置默认身份（usr_owner）的 UUID 与密码</span>
        <ChevronDown v-if="expanded" class="h-4 w-4 text-fg-muted" />
        <ChevronRight v-else class="h-4 w-4 text-fg-muted" />
      </button>

      <div v-if="expanded" class="space-y-3 pt-1" data-testid="owner-identity-panel">
        <div v-if="loading" class="py-4 flex items-center gap-2 text-fg-muted">
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>正在加载默认身份信息...</span>
        </div>

        <div v-else-if="loadError" class="callout-danger">
          {{ loadError }}
        </div>

        <div v-else-if="!ownerUser" class="text-fg-subtle py-2">
          当前尚未初始化默认个人身份（接入自建主机或在订阅组开启自建节点后将自动创建）。
        </div>

        <template v-else>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div class="rounded-md border border-line bg-inset/40 p-3 space-y-1.5">
              <div class="flex items-center justify-between text-[11px] text-fg-muted">
                <span>UUID（VLESS / VMess / TUIC）</span>
                <button
                  class="inline-flex items-center gap-1 hover:text-fg cursor-pointer"
                  type="button"
                  @click="copyField('UUID', ownerUser.uuid)"
                >
                  <Copy class="h-3 w-3" />复制
                </button>
              </div>
              <div class="font-mono text-xs text-fg break-all select-all">
                {{ showSecrets ? ownerUser.uuid || '-' : '••••••••-••••-••••-••••-••••••••••••' }}
              </div>
            </div>

            <div class="rounded-md border border-line bg-inset/40 p-3 space-y-1.5">
              <div class="flex items-center justify-between text-[11px] text-fg-muted">
                <span>Password（Trojan / Hysteria2 / SS / AnyTLS / Naive）</span>
                <button
                  class="inline-flex items-center gap-1 hover:text-fg cursor-pointer"
                  type="button"
                  @click="copyField('密码', ownerUser.password)"
                >
                  <Copy class="h-3 w-3" />复制
                </button>
              </div>
              <div class="font-mono text-xs text-fg break-all select-all">
                {{ showSecrets ? ownerUser.password || '-' : '••••••••••••••••••••' }}
              </div>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
            <button
              class="inline-flex h-8 px-2.5 items-center gap-1.5 rounded-md border border-line text-xs text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
              data-testid="owner-identity-reveal-btn"
              type="button"
              @click="showSecrets = !showSecrets"
            >
              <EyeOff v-if="showSecrets" class="h-3.5 w-3.5" />
              <Eye v-else class="h-3.5 w-3.5" />
              <span>{{ showSecrets ? '隐藏凭据' : '显示明文凭据' }}</span>
            </button>

            <ConfirmPopover
              confirm-text="确认重置"
              description="重置后旧的 UUID 与密码将立即失效并同步到所有自建主机，您的所有个人设备需要重新更新一次订阅才能恢复连接。"
              title="重置默认身份（Owner）凭据？"
              @confirm="handleResetOwnerCredentials"
            >
              <template #trigger="{ toggle }">
                <Button
                  :disabled="resetting"
                  data-testid="owner-identity-reset-btn"
                  size="sm"
                  type="button"
                  variant="secondary"
                  @click.stop="toggle"
                >
                  <Loader2 v-if="resetting" class="h-3.5 w-3.5 animate-spin" />
                  <RefreshCw v-else class="h-3.5 w-3.5" />
                  <span>重置 Owner 凭据</span>
                </Button>
              </template>
            </ConfirmPopover>
          </div>
        </template>
      </div>
    </div>
  </SettingCard>
</template>
