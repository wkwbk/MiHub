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
  Trash2,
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
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import {
  createUserShortLink,
  deleteUserShortLink,
  type GlobalMemberItem,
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

const copiedTarget = ref('');
let copyResetTimer: ReturnType<typeof setTimeout> | undefined;

const customSlug = ref('');
const creatingShort = ref(false);
const deletingSlug = ref('');
const localCreatedLinks = ref<Array<{ slug: string; shortUrl: string; targetUrl: string; apiUrl: string }>>([]);
const localDeletedSlugs = ref<Set<string>>(new Set());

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

function extractSlugFromUrl(rawUrl: string): string {
  try {
    const u = new URL(rawUrl);
    const segs = u.pathname.split('/').filter(Boolean);
    return segs[segs.length - 1] || '';
  } catch {
    const trimmed = rawUrl.replace(/[?#].*$/, '').replace(/\/+$/, '');
    const idx = trimmed.lastIndexOf('/');
    return idx >= 0 ? trimmed.slice(idx + 1) : '';
  }
}

function extractFormatHint(targetUrl: string): string {
  if (!targetUrl) return '';
  const qIdx = targetUrl.indexOf('?');
  if (qIdx < 0) return '';
  const params = targetUrl
    .slice(qIdx + 1)
    .split('&')
    .filter((p) => p && !p.toLowerCase().startsWith('key='));
  return params.length > 0 ? `?${params[0]}` : '';
}

interface DisplayShortLink {
  slug: string;
  shortUrl: string;
  targetUrl: string;
  apiUrl: string;
  isPrimary: boolean;
  formatHint: string;
}

const trackedShortLinks = computed<DisplayShortLink[]>(() => {
  const primaryUrl = String(props.item?.subscription?.shortLink || '').trim();
  const deleted = localDeletedSlugs.value;
  const bySlug = new Map<string, DisplayShortLink>();

  const addEntry = (entry: { slug: string; shortUrl: string; targetUrl?: string; apiUrl?: string }) => {
    const slug = String(entry.slug || '').trim();
    const shortUrl = String(entry.shortUrl || '').trim();
    if (!slug || !shortUrl || deleted.has(slug)) return;
    const targetUrl = String(entry.targetUrl || '').trim();
    bySlug.set(slug, {
      slug,
      shortUrl,
      targetUrl,
      apiUrl: String(entry.apiUrl || '').trim(),
      isPrimary: primaryUrl !== '' && shortUrl === primaryUrl,
      formatHint: extractFormatHint(targetUrl),
    });
  };

  for (const rec of props.item?.shortLinks ?? []) {
    addEntry(rec);
  }
  for (const rec of localCreatedLinks.value) {
    addEntry(rec);
  }
  if (primaryUrl) {
    const primarySlug = extractSlugFromUrl(primaryUrl);
    if (primarySlug && !bySlug.has(primarySlug)) {
      addEntry({ slug: primarySlug, shortUrl: primaryUrl });
    }
  }
  return Array.from(bySlug.values());
});

watch(
  () => [props.show, props.item?.member.id, props.item?.shortLinks, props.item?.subscription?.shortLink],
  () => {
    copiedTarget.value = '';
    customSlug.value = '';
    localCreatedLinks.value = [];
    localDeletedSlugs.value = new Set();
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
    const createdSlug = res.slug || extractSlugFromUrl(res.shortUrl);
    if (createdSlug) {
      localDeletedSlugs.value.delete(createdSlug);
      localCreatedLinks.value = [
        ...localCreatedLinks.value.filter((item) => item.slug !== createdSlug),
        {
          slug: createdSlug,
          shortUrl: res.shortUrl,
          targetUrl: res.url || mainUrl.value,
          apiUrl: String(settingsStore.config?.shortLink?.apiUrl || '').trim(),
        },
      ];
    }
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

async function handleDeleteShortLink(entry: DisplayShortLink) {
  if (!props.item?.member.id || !entry.slug || deletingSlug.value) return;
  deletingSlug.value = entry.slug;
  try {
    const res = await deleteUserShortLink({
      slug: entry.slug,
      userId: props.item.member.id,
      apiUrl: entry.apiUrl || undefined,
    });
    if (!res?.success) {
      showToast(res?.error || t('members.shortLinkDeleteFailed'), 'error');
      return;
    }
    const nextDeleted = new Set(localDeletedSlugs.value);
    nextDeleted.add(entry.slug);
    localDeletedSlugs.value = nextDeleted;
    localCreatedLinks.value = localCreatedLinks.value.filter((item) => item.slug !== entry.slug);
    showToast(t('members.shortLinkDeleted'), 'success');
    emit('updated');
  } catch (err) {
    showToast(err instanceof Error ? err.message : t('members.shortLinkDeleteFailed'), 'error');
  } finally {
    deletingSlug.value = '';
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

          <!-- Short Links -->
          <DialogSection
            v-if="shortLinkEnabled || trackedShortLinks.length > 0"
            :title="t('members.shortLinkLabel')"
            body-class="space-y-2"
          >
            <div v-if="trackedShortLinks.length > 0" class="space-y-1.5">
              <div
                v-for="entry in trackedShortLinks"
                :key="entry.slug"
                class="flex items-center gap-2 rounded-md border border-line bg-inset/25 px-2.5 py-1.5"
                data-testid="user-tracked-shortlink-row"
              >
                <div class="flex min-w-0 flex-1 items-center gap-1.5">
                  <span class="truncate font-mono text-xs text-fg">{{ entry.shortUrl }}</span>
                  <Badge v-if="entry.isPrimary" class="shrink-0" size="xs" variant="info">
                    {{ t('members.shortLinkPrimaryBadge') }}
                  </Badge>
                  <Badge v-if="entry.formatHint" class="shrink-0 font-mono" size="xs" variant="default">
                    {{ entry.formatHint }}
                  </Badge>
                </div>
                <div class="flex items-center gap-1 shrink-0">
                  <Button
                    size="xs"
                    type="button"
                    variant="secondary"
                    @click="openQr(entry.shortUrl, t('members.shortLinkLabel'))"
                  >
                    <QrCode class="h-3.5 w-3.5" />
                  </Button>
                  <Button size="xs" type="button" variant="secondary" @click="copyUrl(entry.shortUrl)">
                    <Copy class="h-3.5 w-3.5" />
                  </Button>
                  <Button
                    :disabled="deletingSlug === entry.slug"
                    data-testid="user-shortlink-delete-btn"
                    size="xs"
                    type="button"
                    variant="ghost"
                    @click="handleDeleteShortLink(entry)"
                  >
                    <Loader2 v-if="deletingSlug === entry.slug" class="h-3.5 w-3.5 animate-spin" />
                    <Trash2 v-else class="h-3.5 w-3.5 text-status-danger" />
                  </Button>
                </div>
              </div>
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
