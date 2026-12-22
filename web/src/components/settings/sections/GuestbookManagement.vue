<script lang="ts" setup>
import { computed, onMounted, ref } from 'vue';
import type { GuestbookConfig } from '@/core/types.js';
import { Eye, EyeOff, MessageSquare, RefreshCw, Reply, Trash2 } from '@lucide/vue';
import { useToastStore } from '@/stores/useToastStore.js';
import { fetchGuestbookMessages, type GuestbookManageItem, manageGuestbookMessage } from '@/lib/api/resources.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import SettingCard from '@/components/settings/SettingCard.vue';
import { useI18n } from '@/i18n/index.js';
import type { AppSettingsConfig } from '@/queries/useAppDataQueries.js';

const props = defineProps<{
  settings: AppSettingsConfig;
}>();

const emit = defineEmits<{
  'update:settings': [value: AppSettingsConfig];
}>();

const { showToast } = useToastStore();
const { t } = useI18n();

const messages = ref<GuestbookManageItem[]>([]);
const loading = ref(true);
const filterStatus = ref('all');
const replyingId = ref<string | null>(null);
const replyContent = ref('');

const defaultGuestbookConfig: GuestbookConfig = {
  enabled: false,
  allowAnonymous: true,
};

const guestbookConfig = computed<GuestbookConfig>(() => ({
  ...defaultGuestbookConfig,
  ...props.settings?.guestbook,
}));

const updateGuestbookConfig = (patch: Partial<GuestbookConfig>): void => {
  emit('update:settings', {
    ...props.settings,
    guestbook: {
      ...guestbookConfig.value,
      ...patch,
    },
  });
};

const fetchMessages = async () => {
  loading.value = true;
  try {
    const data = await fetchGuestbookMessages();
    if (data.success) {
      messages.value = Array.isArray(data.data) ? data.data : [];
    } else {
      showToast(String(data.message || t('settings.guestbookFetchFailed')), 'error');
    }
  } catch (e) {
    showToast(t('settings.networkError'), 'error');
    console.error(e);
  } finally {
    loading.value = false;
  }
};

const filteredMessages = computed(() => {
  if (filterStatus.value === 'all') return messages.value;
  return messages.value.filter((m) => {
    if (filterStatus.value === 'pending') return m.status === 'pending';
    if (filterStatus.value === 'approved') return m.status === 'approved';
    if (filterStatus.value === 'replied') return m.status === 'replied';
    return true;
  });
});

const handleAction = async (action: string, id: string, replyContentText?: string) => {
  try {
    const data = await manageGuestbookMessage({
      action,
      id,
      ...(replyContentText !== undefined ? { replyContent: replyContentText } : {}),
    });

    if (data.success) {
      showToast(t('settings.guestbookActionSuccess'), 'success');
      if (action === 'delete') {
        messages.value = messages.value.filter((m) => m.id !== id);
      } else if (data.data) {
        const index = messages.value.findIndex((m) => m.id === id);
        if (index !== -1) {
          messages.value[index] = data.data;
        }
      }
      if (action === 'reply') {
        replyingId.value = null;
        replyContent.value = '';
      }
    } else {
      showToast(String(data.message || t('settings.guestbookActionFailed')), 'error');
    }
  } catch (e) {
    showToast(t('settings.networkError'), 'error');
    console.error(e);
  }
};

const startReply = (msg: GuestbookManageItem) => {
  replyingId.value = msg.id;
  replyContent.value = msg.reply || '';
};

const cancelReply = () => {
  replyingId.value = null;
  replyContent.value = '';
};

const submitReply = (id: string) => {
  if (!replyContent.value.trim()) return;
  handleAction('reply', id, replyContent.value);
};

const formatDate = (isoString: string | null | undefined) => {
  if (!isoString) return '-';
  return new Date(isoString).toLocaleString();
};

const getStatusBadgeClass = (status: string) => {
  switch (status) {
    case 'pending':
      return 'border border-line bg-transparent text-status-warning font-mono';
    case 'approved':
      return 'border border-line bg-transparent text-status-success font-mono';
    case 'replied':
      return 'border border-line bg-transparent text-status-info font-mono';
    default:
      return 'border border-line bg-transparent text-fg-muted font-mono';
  }
};

const getStatusLabel = (status: string) => {
  switch (status) {
    case 'pending':
      return t('settings.guestbookPending');
    case 'approved':
      return t('settings.guestbookApproved');
    case 'replied':
      return t('settings.guestbookReplied');
    default:
      return status;
  }
};

const getTypeLabel = (type?: string) => {
  switch (type) {
    case 'bug':
      return t('settings.guestbookBug');
    case 'feature':
      return t('settings.guestbookFeature');
    default:
      return t('settings.guestbookNormal');
  }
};

onMounted(() => {
  fetchMessages();
});
</script>

<template>
  <!-- 头部说明 & 开关 -->
  <SettingCard
    :description="t('settings.guestbookEnableDesc')"
    :no-margin="!guestbookConfig.enabled"
    :title="t('settings.guestbookTitle')"
  >
    <template #icon>
      <MessageSquare class="h-4 w-4" />
    </template>
    <template #actions>
      <Switch
        :model-value="Boolean(guestbookConfig.enabled)"
        @update:model-value="updateGuestbookConfig({ enabled: Boolean($event) })"
      />
    </template>

    <!-- 留言板区域 -->
    <Transition name="setting-reveal">
      <div v-if="guestbookConfig.enabled" class="space-y-3">
        <div class="bezel-well px-3 py-2 flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
          <div class="flex items-center gap-2">
            <h3 class="text-xs font-semibold text-fg">
              {{ t('settings.guestbookList') }}
            </h3>
            <span
              class="px-1.5 py-0.5 rounded-sm border border-[var(--card-inner-border)] bg-card-inner font-mono text-xs text-fg-muted"
              >{{ messages.length }}</span
            >
          </div>

          <div class="flex items-center gap-2">
            <div class="w-full sm:w-36">
              <Select v-model="filterStatus">
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{{ t('settings.guestbookAllStatus') }}</SelectItem>
                  <SelectItem value="pending">{{ t('settings.guestbookPending') }}</SelectItem>
                  <SelectItem value="approved">{{ t('settings.guestbookApproved') }}</SelectItem>
                  <SelectItem value="replied">{{ t('settings.guestbookReplied') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <button
              :aria-label="t('actions.refresh')"
              class="h-8 w-8 inline-flex items-center justify-center rounded-md border border-[var(--card-inner-border)] bg-card-inner text-fg-muted hover:bg-hover hover:text-fg transition-colors"
              @click="fetchMessages"
            >
              <RefreshCw class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <div
          v-if="loading"
          class="rounded-lg border border-dashed border-line bg-card-well/40 py-8 text-center text-xs text-fg-subtle"
        >
          {{ t('settings.guestbookLoading') }}
        </div>
        <div
          v-else-if="filteredMessages.length === 0"
          class="rounded-lg border border-dashed border-line bg-card-well/40 py-8 text-center text-xs text-fg-subtle"
        >
          {{ t('settings.guestbookEmpty') }}
        </div>

        <div v-else class="divide-y divide-line-subtle">
          <div v-for="msg in filteredMessages" :key="msg.id" class="py-3.5 first:pt-1 last:pb-0 transition-colors">
            <div class="flex flex-wrap items-start justify-between gap-2 mb-2">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-sm font-medium text-fg">{{ msg.nickname || t('settings.guestbookAnonymous') }}</span>
                <Badge class="px-2" size="sm" variant="default">
                  {{ getTypeLabel(msg.type) }}
                </Badge>
                <span :class="['text-xs px-2 py-0.5 rounded-sm', getStatusBadgeClass(msg.status)]">
                  {{ getStatusLabel(msg.status) }}
                </span>
              </div>
              <span class="text-xs font-mono text-fg-subtle">{{ formatDate(msg.createdAt) }}</span>
            </div>

            <div class="mb-3 text-sm text-fg-muted wrap-break-word leading-relaxed">
              {{ msg.content }}
            </div>

            <div v-if="msg.reply && replyingId !== msg.id" class="bezel-well px-3 py-2 mb-3">
              <div class="text-xs text-fg-muted font-medium mb-0.5 flex flex-wrap justify-between gap-1">
                <span>{{ t('settings.guestbookAdminReply') }}</span>
                <span class="text-fg-subtle font-mono font-normal">{{ formatDate(msg.replyAt) }}</span>
              </div>
              <div class="text-xs text-fg-muted leading-relaxed">{{ msg.reply }}</div>
            </div>

            <div v-if="replyingId === msg.id" class="bezel-well p-3 mb-3">
              <Textarea
                v-model="replyContent"
                :placeholder="t('settings.guestbookReplyPlaceholder')"
                class="sm:text-sm px-3 py-2"
                rows="3"
              />
              <div class="mt-2.5 flex justify-end gap-2">
                <button
                  class="h-8 inline-flex items-center justify-center px-3 text-xs font-medium text-fg-muted border border-line bg-transparent hover:bg-hover rounded-md"
                  @click="cancelReply"
                >
                  {{ t('actions.cancel') }}
                </button>
                <button
                  class="h-8 inline-flex items-center justify-center px-3 text-xs font-semibold text-accent-fg bg-accent border border-accent hover:opacity-90 rounded-md shadow-none"
                  @click="submitReply(msg.id)"
                >
                  {{ t('settings.guestbookSendReply') }}
                </button>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-4 text-xs">
              <button
                v-if="!msg.isVisible"
                class="text-status-success hover:text-emerald-300 font-medium flex items-center gap-1"
                @click="handleAction('toggle', msg.id)"
              >
                <Eye class="w-3.5 h-3.5" />
                {{ t('settings.guestbookApproveShow') }}
              </button>
              <button
                v-else
                class="text-status-warning hover:text-amber-300 font-medium flex items-center gap-1"
                @click="handleAction('toggle', msg.id)"
              >
                <EyeOff class="w-3.5 h-3.5" />
                {{ t('settings.guestbookHide') }}
              </button>

              <button class="text-fg-muted hover:text-fg font-medium flex items-center gap-1" @click="startReply(msg)">
                <Reply class="w-3.5 h-3.5" />
                {{ t('settings.guestbookReply') }}
              </button>

              <button
                class="text-status-danger hover:text-status-danger font-medium flex items-center gap-1 ml-auto"
                @click="handleAction('delete', msg.id)"
              >
                <Trash2 class="w-3.5 h-3.5" />
                {{ t('actions.delete') }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </Transition>
  </SettingCard>
</template>
