<script lang="ts" setup>
import { reactive, ref, watch } from 'vue';
import { Loader2, RefreshCw, Users } from '@lucide/vue';
import type { InboundScope, InboundSpec, UpsertAgentUserPayload, UserSpec, WorkerInfo } from '@/core/agent-types.js';
import { fetchAgentXrayUuid, saveAgentUser } from '@/lib/agent-api.js';
import { createDefaultInboundScope, normalizeInboundScope } from '@/core/domain/inbound-scope.js';
import { useI18n } from '@/i18n/index.js';
import InboundScopeSelector from '@/components/agents/InboundScopeSelector.vue';
import {
  Dialog,
  DialogBody,
  DialogCloseButton,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogSubheader,
  DialogTitle,
} from '@/components/ui/dialog/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Label } from '@/components/ui/label/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import TagInput from '@/components/ui/TagInput.vue';

const BYTES_PER_GB = 1024 ** 3;

const props = withDefaults(
  defineProps<{
    show: boolean;
    editingUser?: UserSpec | null;
    workers?: WorkerInfo[];
    inbounds?: InboundSpec[];
  }>(),
  {
    editingUser: null,
    workers: () => [],
    inbounds: () => [],
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const activeTab = ref<'basic' | 'scope'>('basic');
const saving = ref(false);
const genLoading = ref(false);

const form = reactive({
  email: '',
  note: '',
  tags: [] as string[],
  uuid: '',
  password: '',
  flow: '',
  enable: true,
  totalGBInput: 0,
  resetDay: 0,
  expiryDate: '',
  maxOnlineIps: 0,
  maxIpAction: 'alert' as 'alert' | 'disable',
  scope: createDefaultInboundScope() as InboundScope,
});

function formatDateInput(tsMs?: number): string {
  if (!tsMs || tsMs <= 0) return '';
  try {
    return new Date(tsMs).toISOString().slice(0, 10);
  } catch {
    return '';
  }
}

function parseDateEndOfDayMs(dateStr: string): number {
  const trimmed = dateStr.trim();
  if (!trimmed) return 0;
  const parsed = Date.parse(`${trimmed}T23:59:59.999Z`);
  return Number.isFinite(parsed) ? parsed : 0;
}

watch(
  () => [props.show, props.editingUser] as const,
  ([open, user]) => {
    if (!open) return;
    activeTab.value = 'basic';
    if (user) {
      form.email = user.email || '';
      form.note = user.note || '';
      form.tags = Array.isArray(user.tags) ? [...user.tags] : [];
      form.uuid = user.uuid || '';
      form.password = user.password || '';
      form.flow = user.flow || '';
      form.enable = user.enable !== false;
      form.totalGBInput = user.totalGB ? Number((user.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
      form.resetDay = user.resetDay || 0;
      form.expiryDate = formatDateInput(user.expiryTime);
      form.maxOnlineIps = user.maxOnlineIps || 0;
      form.maxIpAction = user.maxIpAction === 'disable' ? 'disable' : 'alert';
      form.scope = normalizeInboundScope(user.scope);
    } else {
      form.email = '';
      form.note = '';
      form.tags = [];
      form.uuid = '';
      form.password = '';
      form.flow = '';
      form.enable = true;
      form.totalGBInput = 0;
      form.resetDay = 0;
      form.expiryDate = '';
      form.maxOnlineIps = 0;
      form.maxIpAction = 'alert';
      form.scope = createDefaultInboundScope();
    }
  },
  { immediate: true },
);

async function regenerateUUID() {
  if (genLoading.value) return;
  genLoading.value = true;
  try {
    const res = await fetchAgentXrayUuid();
    if (res.success && res.uuid) {
      form.uuid = res.uuid;
    }
  } finally {
    genLoading.value = false;
  }
}

async function regeneratePassword() {
  if (genLoading.value) return;
  genLoading.value = true;
  try {
    const res = await fetchAgentXrayUuid();
    if (res.success && res.uuid) {
      form.password = res.uuid;
    }
  } finally {
    genLoading.value = false;
  }
}

async function handleSave() {
  if (saving.value) return;
  const email = form.email.trim();
  if (!email) {
    activeTab.value = 'basic';
    emit('flash', t('members.toastEmailRequired'), true);
    return;
  }
  saving.value = true;
  try {
    const payload: UpsertAgentUserPayload = {
      email,
      note: form.note.trim(),
      tags: [...form.tags],
      uuid: form.uuid.trim() || undefined,
      password: form.password.trim() || undefined,
      flow: form.flow.trim(),
      enable: form.enable,
      totalGB: form.totalGBInput > 0 ? Math.round(form.totalGBInput * BYTES_PER_GB) : 0,
      resetDay: Math.max(0, Math.min(28, Number(form.resetDay) || 0)),
      expiryTime: parseDateEndOfDayMs(form.expiryDate),
      maxOnlineIps: Math.max(0, Number(form.maxOnlineIps) || 0),
      maxIpAction: form.maxIpAction,
      scope: normalizeInboundScope(form.scope),
    };
    const res = await saveAgentUser(props.editingUser?.id, payload);
    if (!res.success) {
      emit('flash', res.error || t('members.toastSaveFailed'), true);
      return;
    }
    emit('update:show', false);
    emit('saved', props.editingUser ? t('agents.users.toastUpdated') : t('agents.users.toastCreated'));
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : t('members.toastSaveFailed'), true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="emit('update:show', $event)">
    <DialogContent :aria-describedby="undefined" data-testid="agent-user-editor-dialog" size="3xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <Users class="h-5 w-5 text-fg-muted shrink-0" />
            <div class="min-w-0">
              <DialogTitle class="truncate">
                {{ editingUser ? t('agents.users.editTitle') : t('agents.users.createTitle') }}
              </DialogTitle>
              <p class="mt-0.5 text-xs text-fg-muted">{{ t('agents.users.editorSubtitle') }}</p>
            </div>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogSubheader>
        <Tabs :model-value="activeTab" @update:model-value="activeTab = $event as 'basic' | 'scope'">
          <TabsList class="flex w-full" variant="modal">
            <TabsTrigger data-testid="agent-user-tab-basic" value="basic" variant="modal">
              <span>{{ t('agents.users.tabBasic') }}</span>
            </TabsTrigger>
            <TabsTrigger data-testid="agent-user-tab-scope" value="scope" variant="modal">
              <span>{{ t('agents.users.tabScope') }}</span>
              <span
                v-if="form.scope.enabled"
                aria-hidden="true"
                class="h-1.5 w-1.5 rounded-full bg-emerald-500 shrink-0"
              />
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody flush>
        <div v-if="activeTab === 'basic'" class="bezel-sections text-xs">
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <label class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('agents.users.emailLabel') }}</span>
              <Input
                v-model="form.email"
                :placeholder="t('agents.users.emailPlaceholder')"
                data-testid="agent-user-email-input"
              />
            </label>

            <div class="flex items-center justify-between gap-2 rounded-md border border-line bg-inset/20 px-3 py-2">
              <span class="text-fg-muted">{{ t('members.statusEnabled') }}</span>
              <Switch v-model="form.enable" />
            </div>

            <div class="flex flex-col gap-1.5">
              <span class="text-fg-muted">UUID</span>
              <div class="flex items-center gap-1.5">
                <Input
                  v-model="form.uuid"
                  :placeholder="t('agents.users.autoGeneratePlaceholder')"
                  class="font-mono flex-1"
                />
                <Button :disabled="genLoading" size="sm" type="button" variant="secondary" @click="regenerateUUID">
                  <RefreshCw :class="genLoading ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>

            <div class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('agents.users.passwordLabel') }}</span>
              <div class="flex items-center gap-1.5">
                <Input
                  v-model="form.password"
                  :placeholder="t('agents.users.autoGeneratePlaceholder')"
                  class="font-mono flex-1"
                />
                <Button :disabled="genLoading" size="sm" type="button" variant="secondary" @click="regeneratePassword">
                  <RefreshCw :class="genLoading ? 'animate-spin' : ''" class="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>

            <div class="flex flex-col gap-1.5">
              <span class="text-fg-muted">VLESS Flow</span>
              <Select
                :model-value="form.flow || '__none__'"
                @update:model-value="form.flow = $event === '__none__' ? '' : String($event)"
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__none__">{{ t('agents.users.flowNone') }}</SelectItem>
                  <SelectItem value="xtls-rprx-vision">xtls-rprx-vision</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <label class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('members.dialogQuotaLabel') }}</span>
              <Input v-model.number="form.totalGBInput" min="0" step="1" type="number" />
            </label>

            <label class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('members.dialogResetDayLabel') }}</span>
              <Input v-model.number="form.resetDay" max="28" min="0" type="number" />
            </label>

            <label class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('members.dialogExpiryLabel') }}</span>
              <Input v-model="form.expiryDate" type="date" />
            </label>

            <label class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('agents.users.maxOnlineIpsLabel') }}</span>
              <Input v-model.number="form.maxOnlineIps" min="0" step="1" type="number" />
            </label>

            <div class="flex flex-col gap-1.5">
              <span class="text-fg-muted">{{ t('agents.users.maxIpActionLabel') }}</span>
              <Select
                :model-value="form.maxIpAction"
                @update:model-value="form.maxIpAction = $event === 'disable' ? 'disable' : 'alert'"
              >
                <SelectTrigger size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="alert">{{ t('agents.users.maxIpActionAlert') }}</SelectItem>
                  <SelectItem value="disable">{{ t('agents.users.maxIpActionDisable') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div class="sm:col-span-2 space-y-1.5">
              <Label class="text-fg-muted">{{ t('members.tagsLabel') }}</Label>
              <TagInput v-model="form.tags" :placeholder="t('members.tagsPlaceholder')" />
            </div>

            <label class="flex flex-col gap-1.5 sm:col-span-2">
              <span class="text-fg-muted">{{ t('members.dialogNoteLabel') }}</span>
              <Textarea v-model="form.note" :placeholder="t('members.dialogNotePlaceholder')" rows="2" />
            </label>
          </div>
        </div>

        <div v-else class="p-4">
          <InboundScopeSelector v-model="form.scope" :inbounds="inbounds" :workers="workers" />
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('actions.cancel') }}
        </Button>
        <Button :disabled="saving" data-testid="agent-user-save-btn" type="button" @click="handleSave">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin" />
          <span>{{ editingUser ? t('members.saveChanges') : t('members.confirmCreate') }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
