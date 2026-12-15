<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { CheckCircle2, Cloud, KeyRound, Loader2, Pencil, Plus, Star, Trash2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { confirmAction } from '@/composables/useConfirm.js';
import { deleteAgentDnsProvider, saveAgentDnsProvider, testAgentDnsProvider } from '@/lib/agent-api.js';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SecretInput from '@/components/settings/SecretInput.vue';
import { getDnsProviderCredentialHint, getDnsProviderTypeLabelKey } from '../domains-certs/types.js';
import type { DnsProviderInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  providers: DnsProviderInfo[];
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  changed: [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const formOpen = ref(false);
const editingId = ref<string | null>(null);
const typeInput = ref<'cloudflare' | 'aliyun' | 'dnspod'>('cloudflare');
const nameInput = ref('');
const tokenInput = ref('');
const accessKeyIdInput = ref('');
const accessKeySecretInput = ref('');
const defaultInput = ref(false);
const saving = ref(false);
const testingId = ref('');
const busyId = ref('');

const editingProvider = computed(() =>
  editingId.value ? props.providers.find((p) => p.id === editingId.value) || null : null,
);
const isEditingDefaultProvider = computed(() => Boolean(editingProvider.value?.isDefault));

function openCreateForm() {
  editingId.value = null;
  typeInput.value = 'cloudflare';
  nameInput.value = '';
  tokenInput.value = '';
  accessKeyIdInput.value = '';
  accessKeySecretInput.value = '';
  defaultInput.value = props.providers.length === 0;
  formOpen.value = true;
}

function openEditForm(provider: DnsProviderInfo) {
  editingId.value = provider.id;
  typeInput.value =
    provider.type === 'aliyun' ? 'aliyun' : provider.type === 'dnspod' ? 'dnspod' : 'cloudflare';
  nameInput.value = provider.name;
  tokenInput.value = '';
  accessKeyIdInput.value = '';
  accessKeySecretInput.value = '';
  defaultInput.value = provider.isDefault;
  formOpen.value = true;
}

function cancelForm() {
  formOpen.value = false;
  editingId.value = null;
  typeInput.value = 'cloudflare';
  nameInput.value = '';
  tokenInput.value = '';
  accessKeyIdInput.value = '';
  accessKeySecretInput.value = '';
  defaultInput.value = false;
}

function providerTypeLabel(pType?: string): string {
  return t(getDnsProviderTypeLabelKey(pType));
}

watch(
  () => props.show,
  (open) => {
    if (!open) return;
    if (props.providers.length === 0) {
      openCreateForm();
    } else {
      cancelForm();
    }
  },
  { immediate: true },
);

async function submitProvider() {
  const name = nameInput.value.trim();
  const apiToken = tokenInput.value.trim();
  const accessKeyId = accessKeyIdInput.value.trim();
  const accessKeySecret = accessKeySecretInput.value.trim();
  const isEdit = Boolean(editingId.value);
  if (!name) {
    emit('flash', t('agents.modals.cloudflare.providerNameRequired'), true);
    return;
  }
  if (!isEdit) {
    if (typeInput.value === 'aliyun') {
      if (!accessKeyId || !accessKeySecret) {
        emit('flash', t('agents.modals.cloudflare.providerAliyunRequired'), true);
        return;
      }
    } else if (!apiToken) {
      emit('flash', t('agents.modals.cloudflare.providerTokenRequired'), true);
      return;
    }
  }
  if (typeInput.value === 'dnspod' && (!isEdit || apiToken)) {
    const parts = apiToken.split(',');
    if (parts.length !== 2 || !parts[0].trim() || !parts[1].trim()) {
      emit('flash', t('agents.modals.cloudflare.providerDNSPodTokenInvalid'), true);
      return;
    }
  }

  saving.value = true;
  try {
    const payload: Record<string, unknown> = {
      name,
      ...(isEdit ? {} : { type: typeInput.value }),
      ...(isEditingDefaultProvider.value ? {} : { isDefault: defaultInput.value }),
    };
    if (typeInput.value === 'aliyun') {
      if (accessKeyId) payload.accessKeyId = accessKeyId;
      if (accessKeySecret) payload.accessKeySecret = accessKeySecret;
    } else if (apiToken) {
      payload.apiToken = apiToken;
    }
    const res = await saveAgentDnsProvider<{ success: boolean; provider?: DnsProviderInfo; error?: string }>(
      editingId.value,
      payload,
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.providerSaveFailed'), true);
      return;
    }
    emit(
      'flash',
      isEdit
        ? t('agents.modals.cloudflare.providerUpdated', { name: res.provider?.name || name })
        : t('agents.modals.cloudflare.providerCreated', { name: res.provider?.name || name }),
    );
    cancelForm();
    emit('changed');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.providerSaveFailed'), true);
  } finally {
    saving.value = false;
  }
}

async function handleSetDefault(provider: DnsProviderInfo) {
  if (provider.isDefault) return;
  busyId.value = provider.id;
  try {
    const res = await saveAgentDnsProvider<{ success: boolean; provider?: DnsProviderInfo; error?: string }>(
      provider.id,
      { isDefault: true },
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.providerSaveFailed'), true);
      return;
    }
    emit('flash', t('agents.modals.cloudflare.providerUpdated', { name: provider.name }));
    emit('changed');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.providerSaveFailed'), true);
  } finally {
    busyId.value = '';
  }
}

async function handleTestProvider(provider: DnsProviderInfo) {
  testingId.value = provider.id;
  try {
    const res = await testAgentDnsProvider<{ success: boolean; zoneCount?: number; error?: string }>(provider.id);
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.providerTestFailed', { name: provider.name }), true);
      return;
    }
    emit(
      'flash',
      t('agents.modals.cloudflare.providerTestSuccess', {
        name: provider.name,
        count: res.zoneCount ?? 0,
      }),
    );
  } catch (err) {
    emit(
      'flash',
      err instanceof Error ? err.message : t('agents.modals.cloudflare.providerTestFailed', { name: provider.name }),
      true,
    );
  } finally {
    testingId.value = '';
  }
}

async function handleDeleteProvider(provider: DnsProviderInfo) {
  const confirmed = await confirmAction({
    title: t('agents.modals.cloudflare.providerDeleteConfirmTitle'),
    message: t('agents.modals.cloudflare.providerDeleteConfirmMessage', { name: provider.name }),
    confirmText: t('agents.modals.cloudflare.deleteAction'),
    cancelText: t('agents.modals.cloudflare.cancel'),
    variant: 'danger',
  });
  if (!confirmed) return;

  busyId.value = provider.id;
  try {
    const res = await deleteAgentDnsProvider(provider.id);
    const detachedParts: string[] = [];
    if ((res?.detachedCerts ?? 0) > 0) {
      detachedParts.push(t('agents.modals.cloudflare.providerDeletedDetachedCerts', { count: res.detachedCerts }));
    }
    if ((res?.detachedDdnsWorkers ?? 0) > 0) {
      detachedParts.push(
        t('agents.modals.cloudflare.providerDeletedDetachedDdns', { count: res.detachedDdnsWorkers }),
      );
    }
    emit(
      'flash',
      detachedParts.length > 0
        ? t('agents.modals.cloudflare.providerDeletedWithDetached', {
            name: provider.name,
            details: detachedParts.join('，'),
          })
        : t('agents.modals.cloudflare.providerDeleted', { name: provider.name }),
    );
    if (editingId.value === provider.id) {
      cancelForm();
    }
    emit('changed');
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('agents.modals.cloudflare.providerDeleteFailed'), true);
  } finally {
    busyId.value = '';
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="lg">
      <DialogHeader>
        <div class="flex items-center gap-2">
          <KeyRound class="h-4 w-4 text-fg" />
          <DialogTitle>{{ t('agents.modals.cloudflare.providersModalTitle') }}</DialogTitle>
        </div>
      </DialogHeader>

      <div class="modal-scrollbar grow min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5">
        <div class="space-y-4 text-xs">
          <p class="text-[11px] text-fg-muted leading-relaxed">
            {{ t('agents.modals.cloudflare.providersModalHint') }}
          </p>

          <!-- Empty State -->
          <div v-if="providers.length === 0" class="callout-warning">
            {{ t('agents.modals.cloudflare.providerEmptyHint') }}
          </div>

          <!-- Provider List -->
          <div v-else class="space-y-2" data-testid="dns-providers-list">
            <div
              v-for="item in providers"
              :key="item.id"
              class="rounded-md border border-line bg-inset/40 p-3 flex flex-col sm:flex-row sm:items-center sm:justify-between gap-2.5"
            >
              <div class="min-w-0 space-y-1">
                <div class="flex flex-wrap items-center gap-1.5">
                  <Cloud class="h-3.5 w-3.5 text-fg-muted shrink-0" />
                  <span class="font-semibold text-fg truncate">{{ item.name }}</span>
                  <span
                    class="px-1.5 py-0.5 rounded bg-inset text-fg-muted border border-line text-[10px] font-mono"
                    data-testid="dns-provider-type-badge"
                  >
                    {{ providerTypeLabel(item.type) }}
                  </span>
                  <span
                    v-if="item.isDefault"
                    class="px-1.5 py-0.5 rounded bg-status-success-bg text-status-success border border-status-success-border text-[10px] font-medium"
                  >
                    {{ t('agents.modals.cloudflare.providerDefaultBadge') }}
                  </span>
                </div>
                <div class="font-mono text-[11px] text-fg-muted">
                  {{ getDnsProviderCredentialHint(item) }}
                </div>
              </div>

              <div class="flex flex-wrap items-center gap-1.5">
                <button
                  :disabled="testingId === item.id || busyId === item.id"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                  data-testid="dns-provider-test-btn"
                  type="button"
                  @click="handleTestProvider(item)"
                >
                  <Loader2 v-if="testingId === item.id" class="h-3 w-3 animate-spin" />
                  <CheckCircle2 v-else class="h-3 w-3" />
                  {{
                    testingId === item.id
                      ? t('agents.modals.cloudflare.providerTesting')
                      : t('agents.modals.cloudflare.providerTestAction')
                  }}
                </button>

                <button
                  v-if="!item.isDefault"
                  :disabled="busyId === item.id"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                  data-testid="dns-provider-default-btn"
                  type="button"
                  @click="handleSetDefault(item)"
                >
                  <Star class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.providerSetDefaultAction') }}
                </button>

                <button
                  :disabled="busyId === item.id"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-fg-muted hover:border-line-strong hover:bg-hover hover:text-fg transition-colors disabled:opacity-50 cursor-pointer"
                  type="button"
                  @click="openEditForm(item)"
                >
                  <Pencil class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.editAction') }}
                </button>

                <button
                  :disabled="busyId === item.id"
                  class="inline-flex h-7 px-2.5 items-center gap-1 rounded-md border border-line bg-transparent text-xs font-medium text-status-danger hover:border-status-danger-border hover:bg-status-danger-bg transition-colors disabled:opacity-50 cursor-pointer"
                  data-testid="dns-provider-delete-btn"
                  type="button"
                  @click="handleDeleteProvider(item)"
                >
                  <Trash2 class="h-3 w-3" />
                  {{ t('agents.modals.cloudflare.deleteAction') }}
                </button>
              </div>
            </div>
          </div>

          <div v-if="!formOpen" class="flex justify-end">
            <button
              class="inline-flex h-8 px-3 items-center gap-1.5 rounded-md border border-line-strong bg-active text-xs font-semibold text-fg hover:bg-hover transition-colors cursor-pointer"
              data-testid="dns-provider-add-btn"
              type="button"
              @click="openCreateForm"
            >
              <Plus class="h-3.5 w-3.5" />
              {{ t('agents.modals.cloudflare.addProviderBtn') }}
            </button>
          </div>

          <!-- Add / Edit Form -->
          <div
            v-if="formOpen"
            class="rounded-md border border-line bg-inset/50 p-3.5 space-y-3"
            data-testid="dns-provider-form"
          >
            <div class="font-semibold text-fg">
              {{
                editingId
                  ? t('agents.modals.cloudflare.editProviderTitle')
                  : t('agents.modals.cloudflare.createProviderTitle')
              }}
            </div>

            <div v-if="!editingId" class="space-y-1.5">
              <span class="block font-medium text-fg">{{ t('agents.modals.cloudflare.providerTypeLabel') }}</span>
              <Select
                :model-value="typeInput"
                @update:model-value="typeInput = String($event ?? 'cloudflare') as 'cloudflare' | 'aliyun' | 'dnspod'"
              >
                <SelectTrigger class="bg-surface" data-testid="dns-provider-type-select" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="cloudflare">{{ t('agents.modals.cloudflare.providerTypeCloudflare') }}</SelectItem>
                  <SelectItem value="aliyun">{{ t('agents.modals.cloudflare.providerTypeAliyun') }}</SelectItem>
                  <SelectItem value="dnspod">{{ t('agents.modals.cloudflare.providerTypeDNSPod') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <label class="block space-y-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.providerNameLabel') }}</span>
              <input
                v-model="nameInput"
                :placeholder="t('agents.modals.cloudflare.providerNamePlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                data-testid="dns-provider-name-input"
                type="text"
              />
            </label>

            <template v-if="typeInput === 'aliyun'">
              <label class="block space-y-1.5">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.providerAccessKeyIdLabel') }}</span>
                <input
                  v-model="accessKeyIdInput"
                  :placeholder="
                    editingId
                      ? t('agents.modals.cloudflare.providerTokenKeepPlaceholder')
                      : t('agents.modals.cloudflare.providerAccessKeyIdPlaceholder')
                  "
                  class="w-full h-8 px-3 rounded-md border border-line bg-surface text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="dns-provider-ak-id-input"
                  type="text"
                />
              </label>
              <SecretInput
                v-model="accessKeySecretInput"
                :label="t('agents.modals.cloudflare.providerAccessKeySecretLabel')"
                :placeholder="
                  editingId
                    ? t('agents.modals.cloudflare.providerTokenKeepPlaceholder')
                    : t('agents.modals.cloudflare.providerAccessKeySecretPlaceholder')
                "
                autocomplete="new-password"
                input-test-id="dns-provider-ak-secret-input"
              />
            </template>

            <SecretInput
              v-else
              v-model="tokenInput"
              :label="
                typeInput === 'dnspod'
                  ? t('agents.modals.cloudflare.providerDNSPodTokenLabel')
                  : t('agents.modals.cloudflare.providerTokenLabel')
              "
              :placeholder="
                editingId
                  ? t('agents.modals.cloudflare.providerTokenKeepPlaceholder')
                  : typeInput === 'dnspod'
                    ? t('agents.modals.cloudflare.providerDNSPodTokenPlaceholder')
                    : t('agents.modals.cloudflare.providerTokenPlaceholder')
              "
              autocomplete="new-password"
              input-test-id="dns-provider-token-input"
            />

            <label
              :class="isEditingDefaultProvider ? 'opacity-70 cursor-not-allowed' : 'cursor-pointer'"
              class="inline-flex items-center gap-2.5 select-none"
            >
              <Switch v-model="defaultInput" :disabled="isEditingDefaultProvider" />
              <span class="text-xs font-medium text-fg-muted">
                {{ t('agents.modals.cloudflare.providerSetDefaultLabel') }}
              </span>
            </label>
            <p v-if="isEditingDefaultProvider" class="text-[11px] text-fg-subtle pl-11">
              {{ t('agents.modals.cloudflare.providerDefaultLockedHint') }}
            </p>

            <div class="flex items-center justify-end gap-2 pt-1">
              <Button v-if="providers.length > 0" size="sm" type="button" variant="secondary" @click="cancelForm">
                {{ t('agents.modals.cloudflare.cancel') }}
              </Button>
              <Button
                :disabled="saving"
                data-testid="dns-provider-submit-btn"
                size="sm"
                type="button"
                @click="submitProvider"
              >
                <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin mr-1.5" />
                {{
                  saving
                    ? t('agents.modals.cloudflare.providerSaving')
                    : editingId
                      ? t('agents.modals.cloudflare.providerUpdateBtn')
                      : t('agents.modals.cloudflare.providerSaveBtn')
                }}
              </Button>
            </div>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.close') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
