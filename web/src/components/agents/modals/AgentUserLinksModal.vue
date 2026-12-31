<script lang="ts" setup>
import { computed } from 'vue';
import { Copy, Link2, QrCode } from '@lucide/vue';
import type { UserInboundLink, UserSpec } from '@/core/agent-types.js';
import { copyTextToClipboard } from '@/utils/clipboard.js';
import { useI18n } from '@/i18n/index.js';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Badge } from '@/components/ui/badge/index.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    user?: UserSpec | null;
  }>(),
  {
    user: null,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'open-qrcode': [payload: { title: string; url: string }];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const links = computed<UserInboundLink[]>(() => (props.user?.links || []).filter((l) => Boolean(l.shareLink)));

async function copyOne(link: UserInboundLink) {
  if (!link.shareLink) return;
  const ok = await copyTextToClipboard(link.shareLink);
  emit('flash', ok ? t('members.toastLinkCopied') : t('members.toastCopyFailed'), !ok);
}

async function copyAll() {
  if (links.value.length === 0) return;
  const ok = await copyTextToClipboard(links.value.map((l) => l.shareLink).join('\n'));
  emit(
    'flash',
    ok ? t('agents.users.copiedAllLinks', { count: links.value.length }) : t('members.toastCopyFailed'),
    !ok,
  );
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" data-testid="agent-user-links-dialog" size="2xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <Link2 class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate"> {{ t('agents.users.linksModalTitle') }} · {{ user?.email }} </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted">
                {{ t('agents.users.nodeCountBadge', { count: links.length }) }}
              </p>
            </div>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <Button v-if="links.length > 0" size="xs" type="button" variant="secondary" @click="copyAll">
              <Copy class="h-3.5 w-3.5" />
              <span>{{ t('agents.users.copyAllLinks') }}</span>
            </Button>
            <DialogCloseButton @click="emit('update:show', false)" />
          </div>
        </div>
      </DialogHeader>

      <DialogBody>
        <div v-if="links.length === 0" class="py-8 text-center text-xs text-fg-muted">
          {{ t('agents.users.noLinksEmpty') }}
        </div>
        <div v-else class="space-y-2 text-xs">
          <div
            v-for="(item, idx) in links"
            :key="`${item.inboundId}-${item.hostOverrideId || 'direct'}-${idx}`"
            class="rounded-md border border-line bg-inset/20 p-3 flex items-center justify-between gap-3"
          >
            <div class="min-w-0 flex-1 space-y-1">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="font-medium text-fg truncate">{{ item.remark || item.inboundId }}</span>
                <Badge class="font-mono uppercase" size="2xs" variant="muted">{{ item.protocol }}</Badge>
                <span class="font-mono text-[11px] text-fg-subtle">{{ item.workerName }}:{{ item.port }}</span>
                <Badge v-if="item.hostRemark" size="2xs" variant="info">{{ item.hostRemark }}</Badge>
              </div>
              <div class="font-mono text-[11px] text-fg-subtle truncate">{{ item.shareLink }}</div>
            </div>
            <div class="flex items-center gap-1 shrink-0">
              <Button
                size="xs"
                type="button"
                variant="secondary"
                @click="
                  item.shareLink &&
                  emit('open-qrcode', {
                    title: `${user?.email || ''} · ${item.remark || item.inboundId}`,
                    url: item.shareLink,
                  })
                "
              >
                <QrCode class="h-3.5 w-3.5" />
              </Button>
              <Button size="xs" type="button" variant="secondary" @click="copyOne(item)">
                <Copy class="h-3.5 w-3.5" />
              </Button>
            </div>
          </div>
        </div>
      </DialogBody>
    </DialogContent>
  </Dialog>
</template>
