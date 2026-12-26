<script lang="ts" setup>
import { computed, reactive, ref, watch } from 'vue';
import { Loader2, Wifi, WifiOff } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { saveAgentOutbound } from '@/lib/agent-api.js';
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
import { Button } from '@/components/ui/button/index.js';
import { Input } from '@/components/ui/input/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import CountryFlag from '@/components/shared/CountryFlag.vue';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import {
  BLURRED_IP_CLASS,
  getPublicHostText,
  OUTBOUND_IP_STRATEGY_OPTIONS,
  OUTBOUND_PROTOCOL_OPTIONS,
  splitCommaList,
} from '../constants.js';
import type { GlobalOutboundSpec, WorkerInfo } from '../types.js';

const props = defineProps<{
  show: boolean;
  editingOutbound: GlobalOutboundSpec | null;
  workers: WorkerInfo[];
  hideIp?: boolean;
}>();

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [message: string];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();
const activeTab = ref<'config' | 'scope'>('config');
const inputMode = ref<'uri' | 'manual'>('uri');
const saving = ref(false);

const outboundProtocolOptions = computed(() =>
  OUTBOUND_PROTOCOL_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'socks'
        ? t('agents.modals.globalOutbound.protoSocks')
        : opt.value === 'wireguard'
          ? t('agents.modals.globalOutbound.protoWireguard')
          : opt.value === 'freedom'
            ? t('agents.modals.globalOutbound.protoFreedom')
            : opt.value === 'blackhole'
              ? t('agents.modals.globalOutbound.protoBlackhole')
              : opt.label,
  })),
);

const outboundIpStrategyOptions = computed(() =>
  OUTBOUND_IP_STRATEGY_OPTIONS.map((opt) => ({
    value: opt.value,
    label:
      opt.value === 'auto'
        ? t('agents.modals.globalOutbound.strategyAuto')
        : opt.value === 'prefer_ipv4'
          ? t('agents.modals.globalOutbound.strategyPreferV4')
          : opt.value === 'prefer_ipv6'
            ? t('agents.modals.globalOutbound.strategyPreferV6')
            : opt.value === 'ipv4_only'
              ? t('agents.modals.globalOutbound.strategyV4Only')
              : opt.value === 'ipv6_only'
                ? t('agents.modals.globalOutbound.strategyV6Only')
                : opt.label,
  })),
);

const form = reactive({
  tag: '',
  remark: '',
  enabled: true,
  sourceUri: '',
  protocol: 'wireguard' as 'socks' | 'wireguard' | 'freedom' | 'blackhole',
  domainStrategy: 'auto',
  socksHost: '',
  socksPort: 1080,
  socksUser: '',
  socksPass: '',
  wgSecretKey: '',
  wgLocalAddress: '172.16.0.2/32',
  wgPeerPublicKey: 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=',
  wgEndpoint: 'engage.cloudflareclient.com:2408',
  wgReserved: '',
  applyAllWorkers: true,
  workerIds: [] as string[],
});

function initForm() {
  activeTab.value = 'config';
  const ob = props.editingOutbound;
  if (ob) {
    form.tag = ob.tag || '';
    form.remark = ob.remark || '';
    form.enabled = ob.enabled !== false;
    form.sourceUri = ob.sourceUri || '';
    form.domainStrategy = ob.domainStrategy || 'auto';
    form.applyAllWorkers = Boolean(ob.applyAllWorkers);
    form.workerIds = [...(ob.workerIds || [])];

    if (ob.sourceUri) {
      inputMode.value = 'uri';
    } else {
      inputMode.value = 'manual';
      const proto = ob.protocol;
      form.protocol =
        proto === 'socks' || proto === 'wireguard' || proto === 'freedom' || proto === 'blackhole' ? proto : 'socks';
      const settings = (ob.settings || {}) as Record<string, unknown>;
      if (proto === 'socks' && Array.isArray(settings.servers) && settings.servers.length > 0) {
        const srv = settings.servers[0] as Record<string, unknown>;
        form.socksHost = String(srv.address || '');
        form.socksPort = Number(srv.port || 1080);
        const users = Array.isArray(srv.users) ? srv.users : [];
        const u0 = (users[0] || {}) as Record<string, unknown>;
        form.socksUser = String(u0.user || '');
        form.socksPass = String(u0.pass || '');
      } else if (proto === 'wireguard') {
        form.wgSecretKey = String(settings.secretKey || '');
        const addrs = Array.isArray(settings.address) ? settings.address : [];
        const normalizedAddrs = addrs.map((addr) => String(addr ?? '').trim()).filter(Boolean);
        form.wgLocalAddress = normalizedAddrs.length > 0 ? normalizedAddrs.join(', ') : '172.16.0.2/32';
        const peers = Array.isArray(settings.peers) ? settings.peers : [];
        const p0 = (peers[0] || {}) as Record<string, unknown>;
        form.wgPeerPublicKey = String(p0.publicKey || 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=');
        form.wgEndpoint = String(p0.endpoint || 'engage.cloudflareclient.com:2408');
        form.wgReserved = Array.isArray(settings.reserved) ? settings.reserved.join(',') : '';
      }
    }
    return;
  }

  inputMode.value = 'uri';
  form.tag = '';
  form.remark = '';
  form.enabled = true;
  form.sourceUri = '';
  form.protocol = 'wireguard';
  form.domainStrategy = 'auto';
  form.socksHost = '';
  form.socksPort = 1080;
  form.socksUser = '';
  form.socksPass = '';
  form.wgSecretKey = '';
  form.wgLocalAddress = '172.16.0.2/32';
  form.wgPeerPublicKey = 'bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo=';
  form.wgEndpoint = 'engage.cloudflareclient.com:2408';
  form.wgReserved = '';
  form.applyAllWorkers = true;
  form.workerIds = [];
}

watch(
  () => props.show,
  (open) => {
    if (open) initForm();
  },
  { immediate: true },
);

function toggleWorker(id: string) {
  if (form.workerIds.includes(id)) {
    form.workerIds = form.workerIds.filter((x) => x !== id);
  } else {
    form.workerIds = [...form.workerIds, id];
  }
}

async function submitOutbound() {
  if (inputMode.value === 'uri' && !form.sourceUri.trim() && !props.editingOutbound) {
    emit('flash', t('agents.modals.globalOutbound.shareLinkRequired'), true);
    activeTab.value = 'config';
    return;
  }

  saving.value = true;
  try {
    const body: Record<string, unknown> = {
      tag: form.tag.trim(),
      remark: form.remark.trim(),
      enabled: form.enabled,
      applyAllWorkers: form.applyAllWorkers,
      workerIds: form.applyAllWorkers ? [] : form.workerIds,
    };

    if (inputMode.value === 'uri' && form.sourceUri.trim()) {
      body.sourceUri = form.sourceUri.trim();
    } else {
      body.protocol = form.protocol;
      if (form.protocol === 'freedom') {
        body.domainStrategy = form.domainStrategy;
      } else if (form.protocol === 'socks') {
        body.settings = {
          servers: [
            {
              address: form.socksHost.trim(),
              port: Number(form.socksPort) || 1080,
              ...(form.socksUser.trim() ? { users: [{ user: form.socksUser.trim(), pass: form.socksPass }] } : {}),
            },
          ],
        };
      } else if (form.protocol === 'wireguard') {
        body.secretKey = form.wgSecretKey.trim();
        body.localAddress = form.wgLocalAddress.trim();
        body.peerPublicKey = form.wgPeerPublicKey.trim();
        body.endpoint = form.wgEndpoint.trim();
        const resNums = splitCommaList(form.wgReserved)
          .map((n) => Number(n))
          .filter((n) => Number.isInteger(n));
        if (resNums.length === 3) {
          body.reserved = resNums;
        }
      }
    }

    const editId = props.editingOutbound?.id;
    const res = await saveAgentOutbound<{ success: boolean; error?: string }>(editId, body);
    if (res.success) {
      emit('update:show', false);
      emit('saved', editId ? t('agents.modals.globalOutbound.updated') : t('agents.modals.globalOutbound.created'));
    } else {
      emit('flash', res.error || t('agents.modals.globalOutbound.saveFailed'), true);
    }
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="xl">
      <DialogHeader>
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0">
            <DialogTitle class="truncate">
              {{
                editingOutbound
                  ? t('agents.modals.globalOutbound.editTitle', { tag: editingOutbound.tag })
                  : t('agents.modals.globalOutbound.createTitle')
              }}
            </DialogTitle>
            <p class="text-xs text-fg-muted mt-0.5">
              {{ t('agents.modals.globalOutbound.subtitle') }}
            </p>
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <!-- Site-wide segmented modal tabs -->
      <DialogSubheader>
        <Tabs
          :model-value="activeTab"
          @update:model-value="
            (val) => {
              activeTab = val as 'config' | 'scope';
            }
          "
        >
          <TabsList class="flex w-full" variant="modal">
            <TabsTrigger value="config" variant="modal">{{ t('agents.modals.globalOutbound.tabConfig') }} </TabsTrigger>
            <TabsTrigger value="scope" variant="modal">
              {{
                t('agents.modals.globalOutbound.tabScope', {
                  scope: form.applyAllWorkers ? t('agents.modals.globalOutbound.scopeAll') : form.workerIds.length,
                })
              }}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </DialogSubheader>

      <DialogBody flush>
        <div class="bezel-sections text-xs">
          <!-- TAB: config -->
          <div v-if="activeTab === 'config'" class="space-y-3">
            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.enabledStatus') }}</span>
              <label class="inline-flex items-center gap-2.5 cursor-pointer select-none">
                <Switch v-model="form.enabled" />
                <span class="text-xs sm:text-sm font-medium text-fg-muted whitespace-nowrap shrink-0">{{
                  t('agents.modals.globalOutbound.enableThis')
                }}</span>
              </label>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.inputMode') }}</span>
              <Tabs
                :model-value="inputMode"
                @update:model-value="
                  (val) => {
                    inputMode = val as 'uri' | 'manual';
                  }
                "
              >
                <TabsList class="w-fit" variant="modal">
                  <TabsTrigger class="px-2.5" value="uri" variant="modal"
                    >{{ t('agents.modals.globalOutbound.modeUri') }}
                  </TabsTrigger>
                  <TabsTrigger class="px-2.5" value="manual" variant="modal">
                    {{ t('agents.modals.globalOutbound.modeManual') }}
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            </div>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.outboundTag') }}</span>
              <input
                v-model="form.tag"
                :placeholder="t('agents.modals.globalOutbound.tagPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
              <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.remark') }}</span>
              <input
                v-model="form.remark"
                :placeholder="t('agents.modals.globalOutbound.remarkPlaceholder')"
                class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                type="text"
              />
            </label>

            <template v-if="inputMode === 'uri'">
              <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-start gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right pt-1.5">{{
                  t('agents.modals.globalOutbound.shareLink')
                }}</span>
                <Textarea
                  v-model="form.sourceUri"
                  :placeholder="t('agents.modals.globalOutbound.shareLinkPlaceholder')"
                  class="text-xs font-mono"
                  rows="3"
                />
              </label>
            </template>

            <template v-else>
              <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.protocol') }}</span>
                <Select
                  :model-value="form.protocol"
                  @update:model-value="
                    (val) => {
                      form.protocol = String(val) as typeof form.protocol;
                    }
                  "
                >
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in outboundProtocolOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div
                v-if="form.protocol === 'freedom'"
                class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5"
              >
                <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.ipStrategy') }}</span>
                <Select v-model="form.domainStrategy">
                  <SelectTrigger size="sm">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="opt in outboundIpStrategyOptions" :key="opt.value" :value="opt.value">
                      {{ opt.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <template v-else-if="form.protocol === 'socks'">
                <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.socksAddr') }}</span>
                  <div class="flex flex-col sm:flex-row gap-2">
                    <input
                      v-model="form.socksHost"
                      :placeholder="t('agents.modals.globalOutbound.socksHostPlaceholder')"
                      class="flex-1 min-w-0 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                      type="text"
                    />
                    <input
                      v-model.number="form.socksPort"
                      :placeholder="t('agents.modals.globalOutbound.socksPortPlaceholder')"
                      class="w-full sm:w-28 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                      type="number"
                    />
                  </div>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">{{ t('agents.modals.globalOutbound.socksAuth') }}</span>
                  <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    <input
                      v-model="form.socksUser"
                      :placeholder="t('agents.modals.globalOutbound.socksUserPlaceholder')"
                      class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
                      type="text"
                    />
                    <Input
                      size="sm"
                      v-model="form.socksPass"
                      :placeholder="t('agents.modals.globalOutbound.socksPassPlaceholder')"
                      type="password"
                    />
                  </div>
                </div>
              </template>

              <template v-else-if="form.protocol === 'wireguard'">
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">PrivateKey</span>
                  <input
                    v-model="form.wgSecretKey"
                    :placeholder="t('agents.modals.globalOutbound.wgPrivateKeyPlaceholder')"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                </label>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">Peer PublicKey</span>
                  <input
                    v-model="form.wgPeerPublicKey"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                </label>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">{{
                    t('agents.modals.globalOutbound.wgLocalAddress')
                  }}</span>
                  <input
                    v-model="form.wgLocalAddress"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    placeholder="172.16.0.2/32"
                    type="text"
                  />
                </label>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">Endpoint</span>
                  <input
                    v-model="form.wgEndpoint"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    placeholder="engage.cloudflareclient.com:2408"
                    type="text"
                  />
                </label>
                <label class="grid grid-cols-1 sm:grid-cols-[120px_1fr] items-center gap-x-4 gap-y-1.5">
                  <span class="text-fg-muted sm:text-right">Reserved</span>
                  <input
                    v-model="form.wgReserved"
                    :placeholder="t('agents.modals.globalOutbound.wgReservedPlaceholder')"
                    class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                    type="text"
                  />
                </label>
              </template>
            </template>
          </div>

          <!-- TAB: scope -->
          <div v-else class="space-y-3">
            <div class="flex items-center justify-between gap-3">
              <div class="flex items-center gap-1.5 min-w-0">
                <div class="font-medium text-fg">{{ t('agents.modals.globalOutbound.applyAllWorkers') }}</div>
                <SettingHelpTip :content="t('agents.modals.globalOutbound.applyAllHint')" />
              </div>
              <Switch v-model="form.applyAllWorkers" :aria-label="t('agents.modals.globalOutbound.applyAllAria')" />
            </div>

            <div v-if="!form.applyAllWorkers" class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-fg-muted">{{
                  t('agents.modals.globalOutbound.selectWorkers', {
                    selected: form.workerIds.length,
                    total: workers.length,
                  })
                }}</span>
                <div class="flex items-center gap-1">
                  <Button size="xs" type="button" variant="ghost" @click="form.workerIds = workers.map((w) => w.id)">
                    {{ t('agents.modals.globalOutbound.selectAll') }}
                  </Button>
                  <Button size="xs" type="button" variant="ghost" @click="form.workerIds = []">
                    {{ t('agents.modals.globalOutbound.clear') }}
                  </Button>
                </div>
              </div>
              <ScrollArea class="max-h-56" content-class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                <label
                  v-for="wk in workers"
                  :key="wk.id"
                  :class="
                    form.workerIds.includes(wk.id)
                      ? 'border-line-strong bg-active/60'
                      : 'border-line bg-inset/40 hover:border-line-strong'
                  "
                  class="flex items-center justify-between gap-2 rounded-md border px-3 py-2 cursor-pointer transition-colors"
                >
                  <div class="flex items-center gap-2 min-w-0">
                    <Checkbox :model-value="form.workerIds.includes(wk.id)" @update:model-value="toggleWorker(wk.id)" />
                    <Wifi
                      v-if="wk.online"
                      :title="t('agents.telemetry.online')"
                      aria-hidden="true"
                      class="h-3.5 w-3.5 text-emerald-500 shrink-0"
                    />
                    <WifiOff
                      v-else
                      :title="t('agents.telemetry.offline')"
                      aria-hidden="true"
                      class="h-3.5 w-3.5 text-fg-muted shrink-0"
                    />
                    <CountryFlag :code="wk.region" size="xs" />
                    <span :class="wk.online ? 'text-fg' : 'text-fg-muted'" class="font-medium truncate">{{
                      wk.name
                    }}</span>
                  </div>
                  <span
                    :class="hideIp && wk.publicHost?.trim() ? BLURRED_IP_CLASS : ''"
                    class="font-mono text-[11px] text-fg-muted shrink-0"
                  >
                    {{ getPublicHostText(wk.publicHost) }}
                  </span>
                </label>
              </ScrollArea>
            </div>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.globalOutbound.cancel') }}
        </Button>
        <Button :disabled="saving" type="button" variant="default" @click="submitOutbound">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin shrink-0" />
          <span>{{
            saving ? t('agents.modals.globalOutbound.saving') : t('agents.modals.globalOutbound.saveAndSync')
          }}</span>
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
