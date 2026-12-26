<script lang="ts" setup>
import type {
  ProfileConfig,
  ProfileShareClientPolicy,
  ProfileShareExpireMode,
  ProfileShareFailAction,
} from '@/core/types.js';
import {
  AlertTriangle,
  ArrowLeft,
  ChevronDown,
  Copy,
  KeyRound,
  Link2,
  Network,
  Pencil,
  Plus,
  QrCode,
  RefreshCw,
  RotateCcw,
  Share2,
  Shield,
  Sparkles,
  Trash2,
  UserX,
} from '@lucide/vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import ConfirmPopover from '@/components/ui/ConfirmPopover.vue';
import DatePicker from '@/components/ui/DatePicker.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { CLIENT_FAMILY_OPTIONS, LOCKED_TARGET_OPTIONS, useProfileSharesModal } from './useProfileSharesModal.js';

const props = withDefaults(
  defineProps<{
    show?: boolean;
    profile?: ProfileConfig | null;
    profileToken?: string | null;
  }>(),
  {
    show: false,
    profile: null,
    profileToken: '',
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  'open-qrcode': [payload: { title: string; url: string }];
}>();

const {
  t,
  subPath,
  shares,
  hasSelfHostedSource,
  isLoading,
  isMutating,
  showForm,
  showFormAdvanced,
  editingShareId,
  selectedIds,
  batchBusy,
  expandedIPShareId,
  loadingIPShareId,
  kickingIPKey,
  shareIPsMap,
  shortlinkLoadingId,
  shareShortLinks,
  form,
  datePresets,
  toggleSelectShare,
  handleBatchDisable,
  handleCleanExpired,
  toggleShareIPsPanel,
  handleKickShareIP,
  handleCreateShareShortLink,
  formatDateTime,
  openCreateForm,
  openEditForm,
  cancelForm,
  applyPreset,
  onToggleBurnAfterRead,
  generateRandomPasscode,
  toggleAllowedClient,
  handleSaveForm,
  handleToggleShareEnabled,
  handleRotateToken,
  handleResetUsage,
  handleDeleteShare,
  buildShareBaseUrl,
  handleCopyShareUrl,
  handleCopyShareWithPasscode,
  handleOpenQr,
  statusDotClass,
  statusBadgeLabel,
  describeShareMeta,
} = useProfileSharesModal(props, emit);
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" data-testid="profile-shares-modal" size="3xl">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2.5 min-w-0">
            <button
              v-if="showForm"
              :aria-label="t('actions.cancel')"
              class="flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-transparent text-fg-muted transition-colors hover:border-line hover:bg-hover hover:text-fg cursor-pointer"
              type="button"
              @click="cancelForm"
            >
              <ArrowLeft class="h-4 w-4" />
            </button>
            <Share2 v-else class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate">
                {{
                  showForm
                    ? editingShareId
                      ? t('profileShares.editTitle')
                      : t('profileShares.createTitle')
                    : t('profileShares.modalTitle', { name: profile?.name || '' })
                }}
              </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted truncate">
                {{ showForm ? profile?.name || t('profileShares.modalSubtitle') : t('profileShares.modalSubtitle') }}
              </p>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody flush>
        <!-- Create / Edit Form View (mutually exclusive with list) -->
        <div v-if="showForm" class="bezel-sections overflow-hidden" data-testid="share-editor-form">
          <!-- Presets strip -->
          <div class="flex flex-wrap items-center gap-2 bg-inset/20 px-4 py-2.5 sm:px-5">
            <span class="text-[11px] font-medium text-fg-muted shrink-0">{{ t('profileShares.presetLabel') }}</span>
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                class="h-6 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                data-testid="share-preset-burn"
                type="button"
                @click="applyPreset('burn')"
              >
                {{ t('profileShares.presetBurn') }}
              </button>
              <button
                class="h-6 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                data-testid="share-preset-temp3"
                type="button"
                @click="applyPreset('temp3')"
              >
                {{ t('profileShares.presetTemp3') }}
              </button>
              <button
                class="h-6 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                data-testid="share-preset-7d-2ip"
                type="button"
                @click="applyPreset('week2ip')"
              >
                {{ t('profileShares.presetWeek2Ip') }}
              </button>
              <button
                class="h-6 inline-flex items-center justify-center rounded-md border border-line bg-surface px-2 text-[11px] font-medium text-fg-muted hover:border-line-strong hover:text-fg transition-colors cursor-pointer"
                data-testid="share-preset-permanent"
                type="button"
                @click="applyPreset('permanent')"
              >
                {{ t('profileShares.presetPermanent') }}
              </button>
            </div>
          </div>

          <!-- Basic info -->
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5 px-4 py-4 sm:px-5">
            <div>
              <Label class="mb-1.5" for="share-remark">{{ t('profileShares.remarkLabel') }}</Label>
              <Input
                id="share-remark"
                v-model="form.remark"
                :placeholder="t('profileShares.remarkPlaceholder')"
                size="sm"
              />
            </div>
            <div>
              <Label class="mb-1.5" for="share-display-name">{{ t('profileShares.displayNameLabel') }}</Label>
              <Input
                id="share-display-name"
                v-model="form.displayName"
                :placeholder="t('profileShares.displayNamePlaceholder')"
                size="sm"
              />
            </div>
            <div class="sm:col-span-2">
              <Label class="mb-1.5" for="share-custom-token">{{ t('profileShares.tokenLabel') }}</Label>
              <div
                class="flex h-8 w-full items-center overflow-hidden rounded-md border border-line bg-inset transition-colors focus-within:border-line-strong"
              >
                <span
                  class="flex h-full shrink-0 items-center border-r border-line bg-surface/60 px-2.5 font-mono text-[11px] text-fg-muted select-none"
                >
                  /{{ subPath }}/
                </span>
                <input
                  id="share-custom-token"
                  v-model="form.token"
                  :placeholder="t('profileShares.tokenPlaceholder')"
                  class="h-full w-full min-w-0 bg-transparent px-2.5 font-mono text-xs text-fg placeholder:font-sans placeholder:text-fg-subtle focus:outline-none"
                  type="text"
                />
              </div>
            </div>
          </div>

          <!-- Limits & Expiry -->
          <div class="space-y-3.5 px-4 py-4 sm:px-5">
            <div class="flex items-center justify-between gap-3">
              <div class="min-w-0">
                <div class="text-xs font-medium text-fg">{{ t('profileShares.burnAfterReadLabel') }}</div>
                <p class="mt-0.5 text-[11px] text-fg-muted">{{ t('profileShares.burnAfterReadHint') }}</p>
              </div>
              <Switch
                :aria-label="t('profileShares.burnAfterReadLabel')"
                :model-value="form.burnAfterRead"
                class="shrink-0"
                data-testid="share-burn-switch"
                @update:model-value="onToggleBurnAfterRead"
              />
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
              <div>
                <div class="flex items-center gap-1.5 mb-1.5">
                  <Label for="share-max-uses">{{ t('profileShares.maxUsesLabel') }}</Label>
                  <SettingHelpTip :content="t('profileShares.maxUsesHint')" />
                </div>
                <Input
                  id="share-max-uses"
                  v-model.number="form.maxUses"
                  :disabled="form.burnAfterRead"
                  class="font-mono"
                  data-testid="share-max-uses-input"
                  min="0"
                  size="sm"
                  type="number"
                />
              </div>
              <div>
                <div class="flex items-center gap-1.5 mb-1.5">
                  <Label for="share-grace-seconds">{{ t('profileShares.graceSecondsLabel') }}</Label>
                  <SettingHelpTip :content="t('profileShares.graceSecondsHint')" />
                </div>
                <Input
                  id="share-grace-seconds"
                  v-model.number="form.graceSeconds"
                  class="font-mono"
                  max="600"
                  min="0"
                  size="sm"
                  type="number"
                />
              </div>

              <div :class="form.expireMode === 'never' ? 'sm:col-span-2' : ''">
                <Label class="mb-1.5">{{ t('profileShares.expireModeLabel') }}</Label>
                <Select
                  :model-value="form.expireMode"
                  @update:model-value="form.expireMode = String($event) as ProfileShareExpireMode"
                >
                  <SelectTrigger data-testid="share-expire-mode-select" size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="never">{{ t('profileShares.expireModeNever') }}</SelectItem>
                    <SelectItem value="duration">{{ t('profileShares.expireModeDuration') }}</SelectItem>
                    <SelectItem value="after_first_use">{{ t('profileShares.expireModeAfterFirstUse') }}</SelectItem>
                    <SelectItem value="fixed">{{ t('profileShares.expireModeFixed') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div v-if="form.expireMode === 'duration' || form.expireMode === 'after_first_use'">
                <Label class="mb-1.5" for="share-duration-amount">{{ t('profileShares.durationAmountLabel') }}</Label>
                <div class="grid grid-cols-[minmax(0,1fr)_96px] gap-1.5">
                  <Input
                    id="share-duration-amount"
                    v-model.number="form.durationAmount"
                    class="font-mono"
                    min="1"
                    size="sm"
                    type="number"
                  />
                  <Select
                    :model-value="form.durationUnit"
                    @update:model-value="form.durationUnit = String($event) as 'hours' | 'days'"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="hours">{{ t('profileShares.unitHours') }}</SelectItem>
                      <SelectItem value="days">{{ t('profileShares.unitDays') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>

              <div v-else-if="form.expireMode === 'fixed'">
                <Label class="mb-1.5">{{ t('profileShares.fixedDateLabel') }}</Label>
                <DatePicker
                  :model-value="form.fixedDate"
                  :placeholder="t('profileModal.expiresPlaceholder')"
                  :presets="datePresets"
                  size="sm"
                  @update:model-value="form.fixedDate = $event"
                />
              </div>
            </div>
          </div>

          <!-- Collapsible Advanced Options -->
          <div class="bezel-section-raw">
            <button
              :aria-expanded="showFormAdvanced"
              class="flex w-full items-center justify-between gap-2 rounded-none px-4 py-3 text-left text-xs font-medium text-fg hover:bg-hover/40 transition-colors cursor-pointer sm:px-5"
              type="button"
              @click="showFormAdvanced = !showFormAdvanced"
            >
              <span class="inline-flex items-center gap-1.5">
                <Shield class="h-3.5 w-3.5 text-fg-muted" />
                {{ t('profileShares.advancedTitle') }}
              </span>
              <ChevronDown
                :class="{ 'rotate-180': showFormAdvanced }"
                class="h-3.5 w-3.5 text-fg-muted transition-transform"
              />
            </button>

            <div v-show="showFormAdvanced" class="border-t border-line-subtle px-4 py-4 space-y-3.5 sm:px-5">
              <div class="flex items-center justify-between gap-3">
                <div class="min-w-0">
                  <div class="text-xs font-medium text-fg">{{ t('profileShares.hideTrafficLabel') }}</div>
                  <p class="mt-0.5 text-[11px] text-fg-muted">{{ t('profileShares.hideTrafficHint') }}</p>
                </div>
                <Switch
                  :aria-label="t('profileShares.hideTrafficLabel')"
                  :model-value="form.hideTrafficInfo"
                  class="shrink-0"
                  @update:model-value="form.hideTrafficInfo = Boolean($event)"
                />
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3.5">
                <div>
                  <Label class="mb-1.5" for="share-passcode">{{ t('profileShares.passcodeLabel') }}</Label>
                  <div class="flex items-center gap-1.5">
                    <Input
                      id="share-passcode"
                      v-model="form.passcode"
                      :placeholder="t('profileShares.passcodePlaceholder')"
                      class="font-mono"
                      size="sm"
                    />
                    <Button
                      class="shrink-0"
                      size="sm"
                      type="button"
                      variant="secondary"
                      @click="generateRandomPasscode"
                    >
                      <KeyRound class="h-3.5 w-3.5" />
                      <span>{{ t('profileShares.generatePasscode') }}</span>
                    </Button>
                  </div>
                </div>

                <div>
                  <Label class="mb-1.5">{{ t('profileShares.lockedTargetLabel') }}</Label>
                  <Select :model-value="form.lockedTarget" @update:model-value="form.lockedTarget = String($event)">
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="opt in LOCKED_TARGET_OPTIONS" :key="opt.value" :value="opt.value">
                        {{ 'labelKey' in opt ? t(opt.labelKey) : opt.label }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div>
                  <Label class="mb-1.5" for="share-max-ips">{{ t('profileShares.maxUniqueIpsLabel') }}</Label>
                  <Input
                    id="share-max-ips"
                    v-model.number="form.maxUniqueIps"
                    class="font-mono"
                    min="0"
                    size="sm"
                    type="number"
                  />
                </div>

                <div>
                  <Label class="mb-1.5" for="share-ip-window">{{ t('profileShares.ipWindowHoursLabel') }}</Label>
                  <Input
                    id="share-ip-window"
                    v-model.number="form.ipWindowHours"
                    class="font-mono"
                    max="720"
                    min="1"
                    size="sm"
                    type="number"
                  />
                </div>

                <div>
                  <Label class="mb-1.5">{{ t('profileShares.clientPolicyLabel') }}</Label>
                  <Select
                    :model-value="form.clientPolicy"
                    @update:model-value="form.clientPolicy = String($event) as ProfileShareClientPolicy"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="inherit">{{ t('profileShares.clientPolicyInherit') }}</SelectItem>
                      <SelectItem value="proxy_only">{{ t('profileShares.clientPolicyProxyOnly') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div>
                  <Label class="mb-1.5">{{ t('profileShares.failActionLabel') }}</Label>
                  <Select
                    :model-value="form.failAction"
                    @update:model-value="form.failAction = String($event) as ProfileShareFailAction"
                  >
                    <SelectTrigger size="sm">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="disguise">{{ t('profileShares.failActionDisguise') }}</SelectItem>
                      <SelectItem value="notice_node">{{ t('profileShares.failActionNoticeNode') }}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>

                <div class="sm:col-span-2">
                  <div class="flex items-center gap-1.5 mb-1.5">
                    <Label>{{ t('profileShares.allowedClientsLabel') }}</Label>
                    <SettingHelpTip :content="t('profileShares.allowedClientsHint')" />
                  </div>
                  <div class="flex flex-wrap gap-1.5">
                    <button
                      v-for="clientOpt in CLIENT_FAMILY_OPTIONS"
                      :key="clientOpt.id"
                      :class="
                        form.allowedClients.includes(clientOpt.id)
                          ? 'border-accent bg-accent text-accent-fg'
                          : 'border-line bg-transparent text-fg-muted hover:border-line-strong hover:text-fg'
                      "
                      class="h-7 inline-flex items-center justify-center rounded-md border px-2 text-[11px] font-medium transition-colors cursor-pointer"
                      type="button"
                      @click="toggleAllowedClient(clientOpt.id)"
                    >
                      {{ clientOpt.label }}
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Shares List View -->
        <template v-else>
          <!-- Temporary shares toolbar -->
          <div
            class="flex flex-wrap items-center justify-between gap-2 border-b border-line-subtle bg-inset/20 px-4 py-2.5 sm:px-5"
          >
            <div class="flex flex-wrap items-center gap-2 text-xs text-fg-muted">
              <span v-if="selectedIds.length > 0">{{
                t('profileShares.selectedCount', { count: selectedIds.length })
              }}</span>
              <span v-else>{{ t('profileShares.totalCount', { count: shares.length }) }}</span>
            </div>
            <div class="flex flex-wrap items-center gap-1.5">
              <Button
                v-if="selectedIds.length > 0"
                :disabled="batchBusy"
                data-testid="shares-batch-disable-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleBatchDisable"
              >
                <span>{{ t('profileShares.batchDisableBtn') }}</span>
              </Button>
              <Button
                v-if="shares.length > 0"
                :disabled="batchBusy"
                data-testid="shares-clean-expired-btn"
                size="sm"
                type="button"
                variant="secondary"
                @click="handleCleanExpired"
              >
                <Sparkles class="h-3.5 w-3.5" />
                <span>{{ t('profileShares.cleanExpiredBtn') }}</span>
              </Button>
              <Button
                data-testid="share-create-toggle-btn"
                size="sm"
                type="button"
                variant="default"
                @click="openCreateForm"
              >
                <Plus class="h-3.5 w-3.5 shrink-0" />
                <span>{{ t('profileShares.createBtn') }}</span>
              </Button>
            </div>
          </div>

          <!-- Concise flush notice when Self-Hosted Source is enabled -->
          <div
            v-if="hasSelfHostedSource"
            class="flex items-center gap-2 border-b border-line-subtle px-4 py-2 text-[11px] text-amber-600 dark:text-amber-400 sm:px-5"
            data-testid="temporary-share-self-hosted-warning"
          >
            <AlertTriangle class="h-3.5 w-3.5 shrink-0" />
            <span>临时分享不含自建节点，完整订阅请在「用户管理」中复制。</span>
          </div>

          <!-- Shares List -->
          <div v-if="isLoading" class="py-8 text-center text-xs text-fg-muted">
            {{ t('common.loading') }}
          </div>
          <div
            v-else-if="shares.length === 0"
            class="px-6 py-10 text-center space-y-2"
            data-testid="profile-shares-empty"
          >
            <p class="text-sm font-medium text-fg">{{ t('profileShares.emptyTitle') }}</p>
            <p class="text-xs text-fg-muted">{{ t('profileShares.emptyDesc') }}</p>
          </div>
          <div v-else class="divide-y divide-line-subtle">
            <div
              v-for="item in shares"
              :key="item.id"
              :data-testid="`share-item-${item.id}`"
              class="px-4 py-3.5 sm:px-5"
            >
              <div class="flex items-start gap-3">
                <Checkbox
                  :aria-label="t('profileShares.selectShareAria')"
                  :model-value="selectedIds.includes(item.id)"
                  class="mt-1 h-3.5 w-3.5 shrink-0"
                  @update:model-value="toggleSelectShare(item.id)"
                />

                <div class="min-w-0 flex-1 space-y-2">
                  <div class="space-y-1">
                    <div class="flex items-center justify-between gap-3">
                      <span class="text-sm font-semibold text-fg truncate">
                        {{ item.remark || item.displayName || item.token }}
                      </span>
                      <div class="flex items-center gap-2.5 shrink-0">
                        <span
                          class="inline-flex items-center gap-1.5 text-[11px] font-medium text-fg-muted whitespace-nowrap"
                        >
                          <span :class="statusDotClass(item.status)" class="h-1.5 w-1.5 rounded-full shrink-0"></span>
                          <span>{{ statusBadgeLabel(item.status) }}</span>
                        </span>
                        <Switch
                          :aria-label="t('profiles.enable')"
                          :model-value="item.enabled"
                          @update:model-value="handleToggleShareEnabled(item, Boolean($event))"
                        />
                      </div>
                    </div>

                    <div class="text-xs font-mono text-fg-muted truncate select-all">
                      {{ buildShareBaseUrl(item) }}
                    </div>

                    <div
                      :title="
                        item.lastUsedAt
                          ? `${t('profileShares.lastUsedLabel')}: ${formatDateTime(item.lastUsedAt)}`
                          : undefined
                      "
                      class="text-[11px] font-mono text-fg-subtle truncate tabular-nums"
                    >
                      {{ describeShareMeta(item) }}
                    </div>
                  </div>

                  <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <Button size="sm" type="button" variant="secondary" @click="handleCopyShareUrl(item)">
                        <Copy class="h-3.5 w-3.5" />
                        <span>{{ t('profileShares.copyLinkBtn') }}</span>
                      </Button>
                      <Button
                        v-if="item.passcode"
                        size="sm"
                        type="button"
                        variant="secondary"
                        @click="handleCopyShareWithPasscode(item)"
                      >
                        <KeyRound class="h-3.5 w-3.5" />
                        <span>{{ t('profileShares.copyWithKeyBtn') }}</span>
                      </Button>
                      <Button size="sm" type="button" variant="secondary" @click="handleOpenQr(item)">
                        <QrCode class="h-3.5 w-3.5" />
                        <span>{{ t('actions.showQrCode') }}</span>
                      </Button>
                      <Button
                        :disabled="shortlinkLoadingId === item.id"
                        data-testid="share-shortlink-btn"
                        size="sm"
                        type="button"
                        variant="secondary"
                        @click="handleCreateShareShortLink(item)"
                      >
                        <Link2 class="h-3.5 w-3.5" />
                        <span>{{
                          shareShortLinks[item.id]
                            ? t('profileShares.shortlinkReadyBtn')
                            : t('profileShares.shortlinkBtn')
                        }}</span>
                      </Button>
                      <Button
                        data-testid="share-ips-toggle-btn"
                        size="sm"
                        type="button"
                        variant="secondary"
                        @click="toggleShareIPsPanel(item)"
                      >
                        <Network class="h-3.5 w-3.5" />
                        <span>{{ t('profileShares.ipsBtn', { count: item.activeIpCount || 0 }) }}</span>
                      </Button>
                    </div>

                    <div class="flex items-center gap-1">
                      <ConfirmPopover
                        :confirm-text="t('profileShares.resetUsageConfirmBtn')"
                        :description="t('profileShares.resetUsageConfirmDesc')"
                        :title="t('profileShares.resetUsageConfirmTitle')"
                        variant="primary"
                        @confirm="handleResetUsage(item)"
                      >
                        <template #trigger="{ toggle }">
                          <button
                            :title="t('profileShares.resetUsageBtn')"
                            class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                            type="button"
                            @click.stop="toggle"
                          >
                            <RotateCcw class="h-3.5 w-3.5" />
                          </button>
                        </template>
                      </ConfirmPopover>

                      <ConfirmPopover
                        :confirm-text="t('profileShares.rotateTokenConfirmBtn')"
                        :description="t('profileShares.rotateTokenConfirmDesc')"
                        :title="t('profileShares.rotateTokenConfirmTitle')"
                        @confirm="handleRotateToken(item)"
                      >
                        <template #trigger="{ toggle }">
                          <button
                            :title="t('profileShares.rotateTokenBtn')"
                            class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                            type="button"
                            @click.stop="toggle"
                          >
                            <RefreshCw class="h-3.5 w-3.5" />
                          </button>
                        </template>
                      </ConfirmPopover>

                      <button
                        :title="t('actions.edit')"
                        class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-line hover:bg-hover hover:text-fg transition-colors cursor-pointer"
                        type="button"
                        @click="openEditForm(item)"
                      >
                        <Pencil class="h-3.5 w-3.5" />
                      </button>

                      <ConfirmPopover
                        :confirm-text="t('actions.delete')"
                        :description="t('profileShares.deleteConfirmDesc')"
                        :title="t('profileShares.deleteConfirmTitle')"
                        @confirm="handleDeleteShare(item)"
                      >
                        <template #trigger="{ toggle }">
                          <button
                            :title="t('actions.delete')"
                            class="flex h-7 w-7 items-center justify-center rounded-md border border-transparent text-fg-muted hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-500 transition-colors cursor-pointer"
                            type="button"
                            @click.stop="toggle"
                          >
                            <Trash2 class="h-3.5 w-3.5" />
                          </button>
                        </template>
                      </ConfirmPopover>
                    </div>
                  </div>

                  <div v-if="shareShortLinks[item.id]" class="text-[11px] font-mono text-sky-400 truncate">
                    Sink: {{ shareShortLinks[item.id] }}
                  </div>
                </div>
              </div>

              <div
                v-if="expandedIPShareId === item.id"
                class="-mx-4 -mb-3.5 mt-3 border-t border-line-subtle bg-inset/35 px-4 py-2.5 sm:-mx-5 sm:px-5 space-y-1.5"
                data-testid="share-ips-panel"
              >
                <div v-if="loadingIPShareId === item.id" class="text-[11px] text-fg-muted">
                  {{ t('common.loading') }}
                </div>
                <div v-else-if="(shareIPsMap[item.id] || []).length === 0" class="text-[11px] text-fg-muted">
                  {{ t('profileShares.ipsEmpty') }}
                </div>
                <div
                  v-for="ipRow in shareIPsMap[item.id] || []"
                  v-else
                  :key="ipRow.ipKey"
                  class="flex items-center justify-between gap-2 text-[11px] font-mono"
                >
                  <div class="min-w-0 truncate text-fg">
                    {{ ipRow.ipKey }}
                    <span class="text-fg-muted ml-2">{{
                      t('profileShares.ipHitCount', { count: ipRow.hitCount })
                    }}</span>
                  </div>
                  <button
                    :disabled="kickingIPKey === `${item.id}:${ipRow.ipKey}`"
                    class="inline-flex h-6 px-2 items-center gap-1 rounded-sm border border-red-500/30 bg-red-500/10 text-[10px] font-medium text-red-400 hover:bg-red-500/20 transition-colors cursor-pointer"
                    data-testid="share-ip-kick-btn"
                    type="button"
                    @click="handleKickShareIP(item, ipRow.ipKey)"
                  >
                    <UserX class="h-3 w-3" />
                    <span>{{ t('profileShares.kickIpBtn') }}</span>
                  </button>
                </div>
              </div>
            </div>
          </div>
        </template>
      </DialogBody>

      <DialogFooter v-if="showForm">
        <Button type="button" variant="secondary" @click="cancelForm">
          {{ t('actions.cancel') }}
        </Button>
        <Button
          :disabled="isMutating"
          data-testid="share-form-submit"
          type="button"
          variant="default"
          @click="handleSaveForm"
        >
          {{ editingShareId ? t('actions.save') : t('profileShares.createConfirmBtn') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
