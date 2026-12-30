<script lang="ts" setup>
import { computed, markRaw, onUnmounted, ref, watch } from 'vue';
import {
  Box,
  Check,
  Code2,
  Copy,
  FileText,
  KeyRound,
  Link2,
  Loader2,
  Monitor,
  QrCode,
  Send,
  Sparkles,
  Zap,
} from '@lucide/vue';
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
import { createUserShortLink, type GlobalMemberItem } from '@/lib/api/members.js';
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

const copiedTarget = ref('');
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;

const customSlug = ref('');
const shortUrl = ref('');
const creatingShort = ref(false);

onUnmounted(() => {
  if (copyResetTimer) {
    clearTimeout(copyResetTimer);
  }
});

const subPath = computed(() => normalizeSubPath(settingsStore.config?.profileToken || '', 'sub'));
const originBase = computed(() =>
  typeof window !== 'undefined' && window.location?.origin ? window.location.origin : '',
);
const shortLinkEnabled = computed(() =>
  Boolean(settingsStore.config?.shortLink?.enabled && String(settingsStore.config?.shortLink?.apiUrl || '').trim()),
);

const activeToken = computed(() => props.item?.subscription?.token || '');

function buildSubscriptionUrl(target = 'auto'): string {
  if (!activeToken.value) return '';
  const base = `${originBase.value}/${subPath.value}/${activeToken.value}`;
  const params: string[] = [];
  if (target && target !== 'auto') {
    params.push(target);
  }
  const passcode = props.item?.subscription?.passcode?.trim();
  if (passcode) {
    params.push(`key=${encodeURIComponent(passcode)}`);
  }
  return params.length > 0 ? `${base}?${params.join('&')}` : base;
}

const mainUrl = computed(() => buildSubscriptionUrl('auto'));

interface ClientOption {
  value: string;
  label?: string;
  labelKey?: string;
  hint?: string;
  hintKey?: string;
  icon: unknown;
}

const clientTargets: ClientOption[] = [
  { value: 'auto', labelKey: 'members.targetAuto', hintKey: 'members.targetAutoHint', icon: markRaw(Link2) },
  { value: 'nodes', labelKey: 'members.plainNodes', hint: '?nodes', icon: markRaw(FileText) },
  { value: 'base64', label: 'Base64', hint: '?base64', icon: markRaw(Code2) },
  { value: 'clash', label: 'Clash', hint: '?clash', icon: markRaw(Link2) },
  { value: 'singbox', label: 'Sing-Box', hint: '?singbox', icon: markRaw(Box) },
  { value: 'surge', label: 'Surge', hint: '?surge', icon: markRaw(Zap) },
  { value: 'loon', label: 'Loon', hint: '?loon', icon: markRaw(Send) },
  { value: 'quanx', label: 'Quantumult X', hint: '?quanx', icon: markRaw(Monitor) },
];

const displayTitle = computed(() => {
  if (!props.item) return t('members.copySubscription');
  return props.item.member.email;
});

const boundPlanName = computed(() => props.item?.plan?.planName || props.item?.plan?.planId || '');

function clientLabel(opt: ClientOption): string {
  return opt.label || t(opt.labelKey || '');
}

function clientHint(opt: ClientOption): string {
  return opt.hint || t(opt.hintKey || '');
}

watch(
  () => [props.show, props.item?.member.id, props.item?.subscription?.shortLink],
  () => {
    copiedTarget.value = '';
    shortUrl.value = props.item?.subscription?.shortLink || '';
    customSlug.value = '';
  },
  { immediate: true },
);

async function copyUrl(url: string, targetKey = '') {
  if (!url) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  const ok = await copyTextToClipboard(url);
  if (ok && targetKey) {
    copiedTarget.value = targetKey;
    if (copyResetTimer) clearTimeout(copyResetTimer);
    copyResetTimer = setTimeout(() => {
      copiedTarget.value = '';
    }, 1500);
  }
  showToast(ok ? t('members.toastLinkCopied') : t('members.toastCopyFailed'), ok ? 'success' : 'error');
}

function openQr(url: string, suffix?: string) {
  if (!url) {
    showToast(t('members.toastMissingToken'), 'warning');
    return;
  }
  const parts = [displayTitle.value];
  if (boundPlanName.value) parts.push(boundPlanName.value);
  if (suffix) parts.push(suffix);
  emit('open-qrcode', {
    title: parts.join(' · '),
    url,
  });
}

async function handleCreateShortLink() {
  if (!props.item?.member.id || !mainUrl.value || creatingShort.value) return;
  creatingShort.value = true;
  try {
    const res = await createUserShortLink({
      url: mainUrl.value,
      slug: customSlug.value.trim(),
      userId: props.item.member.id,
      saveToUser: true,
    });
    if (!res?.success || !res.shortUrl) {
      showToast(res?.error || t('members.shortLinkFailed'), 'error');
      return;
    }
    shortUrl.value = res.shortUrl;
    customSlug.value = '';
    await copyTextToClipboard(res.shortUrl);
    showToast(t('members.shortLinkSaved'), 'success');
    emit('updated');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.toastActionFailed'), 'error');
  } finally {
    creatingShort.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" data-testid="user-subscription-link-dialog" size="lg">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <Link2 class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate"> {{ t('members.copySubscription') }} · {{ displayTitle }} </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted">
                {{ t('members.copyModalSubtitle') }}
              </p>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <div v-if="item" class="bezel-sections text-xs">
          <!-- One-Click Client Format Links -->
          <DialogSection :title="t('members.clientLinksLabel')" body-class="space-y-2">
            <div v-if="item.subscription?.passcode" class="flex items-center gap-1.5 text-[11px] text-fg-muted">
              <KeyRound class="h-3.5 w-3.5 shrink-0" />
              <span class="font-mono">{{ item.subscription.passcode }}</span>
            </div>
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
              <div
                v-for="client in clientTargets"
                :key="client.value"
                :class="
                  copiedTarget === client.value
                    ? 'border-accent bg-accent/5'
                    : 'border-line bg-inset/25 hover:border-line-strong hover:bg-hover'
                "
                :data-testid="`user-client-copy-${client.value}`"
                class="group flex items-center justify-between gap-2 rounded-md border px-3 py-2 transition-colors cursor-pointer"
                role="button"
                tabindex="0"
                @click="copyUrl(buildSubscriptionUrl(client.value), client.value)"
                @keydown.enter.prevent="copyUrl(buildSubscriptionUrl(client.value), client.value)"
              >
                <div class="flex min-w-0 items-center gap-2">
                  <div
                    class="flex h-7 w-7 shrink-0 items-center justify-center rounded-md border border-line bg-card-inner text-fg-muted group-hover:text-fg transition-colors"
                  >
                    <component :is="client.icon" class="h-3.5 w-3.5" />
                  </div>
                  <div class="min-w-0">
                    <div class="font-medium text-fg truncate">{{ clientLabel(client) }}</div>
                    <div class="text-[11px] font-mono text-fg-subtle truncate">{{ clientHint(client) }}</div>
                  </div>
                </div>

                <div class="flex items-center gap-1 shrink-0">
                  <button
                    :aria-label="t('members.qrTitle')"
                    :data-testid="`user-client-qr-${client.value}`"
                    :title="t('members.qrTitle')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-card-inner hover:text-fg transition-colors cursor-pointer"
                    type="button"
                    @click.stop="openQr(buildSubscriptionUrl(client.value), clientLabel(client))"
                  >
                    <QrCode class="h-3.5 w-3.5" />
                  </button>
                  <span
                    class="inline-flex h-7 w-7 items-center justify-center rounded-md text-fg-muted group-hover:text-fg transition-colors"
                  >
                    <Check v-if="copiedTarget === client.value" class="h-3.5 w-3.5 text-emerald-500" />
                    <Copy v-else class="h-3.5 w-3.5" />
                  </span>
                </div>
              </div>
            </div>
          </DialogSection>

          <!-- Short Link -->
          <DialogSection
            v-if="shortLinkEnabled || shortUrl"
            :title="t('members.shortLinkLabel')"
            body-class="space-y-2"
          >
            <div v-if="shortUrl" class="flex items-center gap-2">
              <Input :model-value="shortUrl" class="font-mono text-xs flex-1" readonly />
              <Button
                size="sm"
                type="button"
                variant="secondary"
                @click="openQr(shortUrl, t('members.shortLinkLabel'))"
              >
                <QrCode class="h-3.5 w-3.5" />
              </Button>
              <Button size="sm" type="button" variant="secondary" @click="copyUrl(shortUrl)">
                <Copy class="h-3.5 w-3.5" />
              </Button>
            </div>
            <div v-if="shortLinkEnabled" class="flex items-center gap-2">
              <Input
                v-model="customSlug"
                :placeholder="t('members.shortLinkSlugPlaceholder')"
                class="font-mono text-xs flex-1"
              />
              <Button :disabled="creatingShort || !mainUrl" size="sm" type="button" @click="handleCreateShortLink">
                <Loader2 v-if="creatingShort" class="h-3.5 w-3.5 animate-spin" />
                <Sparkles v-else class="h-3.5 w-3.5" />
                <span>{{ t('members.shortLinkBtn') }}</span>
              </Button>
            </div>
          </DialogSection>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>
