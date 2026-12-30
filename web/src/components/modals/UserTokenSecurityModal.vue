<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { Copy, Loader2, QrCode, RefreshCw, RotateCcw, Shield, ShieldAlert } from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogSection,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import {
  fetchMemberSubIPs,
  kickMemberSubIP,
  resetMemberUsage,
  rotateMemberToken,
  type GlobalMemberItem,
  type UserSubIPItem,
} from '@/lib/api/members.js';
import { normalizeSubPath } from '@/core/domain/reserved-paths.js';
import { useSettingsStore } from '@/stores/useSettingsStore.js';
import { useToastStore } from '@/stores/useToastStore.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useI18n } from '@/i18n/index.js';

const { t } = useI18n();
const settingsStore = useSettingsStore();
const { showToast } = useToastStore();

const props = withDefaults(
  defineProps<{
    show?: boolean;
    item?: GlobalMemberItem | null;
  }>(),
  {
    show: false,
    item: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  updated: [item?: GlobalMemberItem];
  'open-qrcode': [payload: { title: string; url: string }];
}>();

const actionBusy = ref(false);
const subIps = ref<UserSubIPItem[]>([]);
const loadingIps = ref(false);
const kickingIpKey = ref('');

const subPath = computed(() => normalizeSubPath(settingsStore.config?.profileToken || '', 'sub'));
const originBase = computed(() =>
  typeof window !== 'undefined' && window.location?.origin ? window.location.origin : '',
);
const activeToken = computed(() => props.item?.subscription?.token || '');

const mainUrl = computed(() => {
  if (!activeToken.value) return '';
  const base = `${originBase.value}/${subPath.value}/${activeToken.value}`;
  const passcode = props.item?.subscription?.passcode?.trim();
  return passcode ? `${base}?key=${encodeURIComponent(passcode)}` : base;
});

const displayTitle = computed(() => {
  if (!props.item) return t('members.openLinksModal');
  return props.item.member.email;
});

const boundPlanName = computed(() => props.item?.plan?.planName || props.item?.plan?.planId || '');

async function loadSubIps() {
  if (!props.item?.member.id) {
    subIps.value = [];
    return;
  }
  loadingIps.value = true;
  try {
    subIps.value = await fetchMemberSubIPs(props.item.member.id);
  } catch {
    subIps.value = [];
  } finally {
    loadingIps.value = false;
  }
}

watch(
  () => [props.show, props.item?.member.id],
  ([open]) => {
    if (open && props.item?.member.id) {
      void loadSubIps();
    } else if (!open) {
      subIps.value = [];
    }
  },
  { immediate: true },
);

async function copyMainUrl() {
  if (!mainUrl.value) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  const ok = await copyTextToClipboard(mainUrl.value);
  showToast(ok ? t('members.toastLinkCopied') : t('members.toastCopyFailed'), ok ? 'success' : 'error');
}

function openQr() {
  if (!mainUrl.value) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  const parts = [displayTitle.value];
  if (boundPlanName.value) parts.push(boundPlanName.value);
  emit('open-qrcode', {
    title: parts.join(' · '),
    url: mainUrl.value,
  });
}

async function handleRotateToken() {
  if (!props.item?.member.id || actionBusy.value) return;
  actionBusy.value = true;
  try {
    const updated = await rotateMemberToken(props.item.member.id);
    showToast(t('members.toastTokenRotated'), 'success');
    emit('updated', updated);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastActionFailed'), 'error');
  } finally {
    actionBusy.value = false;
  }
}

async function handleResetUsage() {
  if (!props.item?.member.id || actionBusy.value) return;
  actionBusy.value = true;
  try {
    const updated = await resetMemberUsage(props.item.member.id);
    subIps.value = [];
    showToast(t('members.toastUsageReset'), 'success');
    emit('updated', updated);
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastActionFailed'), 'error');
  } finally {
    actionBusy.value = false;
  }
}

async function handleKickIp(ipKey: string) {
  if (!props.item?.member.id || kickingIpKey.value) return;
  kickingIpKey.value = ipKey;
  try {
    await kickMemberSubIP(props.item.member.id, ipKey);
    subIps.value = subIps.value.filter((ip) => ip.ipKey !== ipKey);
    showToast(t('members.toastIpKicked'), 'success');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastActionFailed'), 'error');
  } finally {
    kickingIpKey.value = '';
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" data-testid="user-token-security-dialog" size="lg">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <Shield class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate"> {{ t('members.openLinksModal') }} · {{ displayTitle }} </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted">
                {{ t('members.securityModalSubtitle') }}
              </p>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div v-if="item" class="bezel-sections text-xs">
          <!-- Main Subscription URL + Token & Usage Management -->
          <DialogSection :title="t('members.mainLinkLabel')" body-class="space-y-3">
            <div class="flex items-center gap-2">
              <Input
                :model-value="mainUrl"
                class="font-mono text-xs flex-1"
                data-testid="user-link-modal-main-url"
                readonly
              />
              <Button size="sm" type="button" variant="secondary" @click="openQr">
                <QrCode class="h-3.5 w-3.5" />
              </Button>
              <Button
                data-testid="user-link-modal-copy-main"
                size="sm"
                type="button"
                variant="default"
                @click="copyMainUrl"
              >
                <Copy class="h-3.5 w-3.5" />
                <span>{{ t('members.copyLink') }}</span>
              </Button>
            </div>

            <div class="flex flex-wrap items-center gap-2 pt-1">
              <ConfirmPopover
                :confirm-text="t('members.rotateTokenConfirmBtn')"
                :description="t('members.rotateTokenConfirmDesc')"
                :title="t('members.rotateTokenConfirmTitle')"
                variant="danger"
                @confirm="handleRotateToken"
              >
                <template #trigger="{ toggle }">
                  <Button
                    :disabled="actionBusy"
                    data-testid="user-link-modal-rotate-btn"
                    size="xs"
                    type="button"
                    variant="secondary"
                    @click="toggle"
                  >
                    <RefreshCw class="h-3 w-3" />
                    <span>{{ t('members.rotateTokenBtn') }}</span>
                  </Button>
                </template>
              </ConfirmPopover>

              <ConfirmPopover
                :confirm-text="t('members.resetUsageConfirmBtn')"
                :description="t('members.resetUsageConfirmDesc')"
                :title="t('members.resetUsageConfirmTitle')"
                variant="danger"
                @confirm="handleResetUsage"
              >
                <template #trigger="{ toggle }">
                  <Button
                    :disabled="actionBusy"
                    data-testid="user-link-modal-reset-usage-btn"
                    size="xs"
                    type="button"
                    variant="secondary"
                    @click="toggle"
                  >
                    <RotateCcw class="h-3 w-3" />
                    <span>{{ t('members.resetUsageBtn') }}</span>
                  </Button>
                </template>
              </ConfirmPopover>
            </div>
          </DialogSection>

          <!-- Recorded Sub IPs -->
          <DialogSection :title="t('members.subIpsTitle')" body-class="space-y-2">
            <div v-if="loadingIps" class="flex items-center gap-2 text-fg-muted py-2">
              <Loader2 class="h-3.5 w-3.5 animate-spin" />
              <span>{{ t('common.loading') }}</span>
            </div>
            <div v-else-if="subIps.length === 0" class="text-[11px] text-fg-subtle py-1">
              {{ t('members.subIpsEmpty') }}
            </div>
            <div v-else class="space-y-1.5">
              <div
                v-for="ipItem in subIps"
                :key="ipItem.ipKey"
                class="flex items-center justify-between gap-2 rounded-md border border-line bg-inset/25 px-2.5 py-1.5"
              >
                <div class="min-w-0 flex-1 font-mono text-[11px]">
                  <span class="text-fg">{{ ipItem.ipKey }}</span>
                  <span class="ml-2 text-fg-subtle">× {{ ipItem.hitCount }}</span>
                </div>
                <Button
                  :disabled="kickingIpKey === ipItem.ipKey"
                  size="xs"
                  type="button"
                  variant="ghost"
                  @click="handleKickIp(ipItem.ipKey)"
                >
                  <ShieldAlert class="h-3 w-3" />
                  <span>{{ t('members.kickIpBtn') }}</span>
                </Button>
              </div>
            </div>
          </DialogSection>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>
