<script lang="ts" setup>
import { computed, ref, watch } from 'vue';
import { ArrowRight, Cloud, KeyRound, Link2, Loader2 } from '@lucide/vue';
import { useI18n } from '@/i18n/index.js';
import { fetchAgentDnsProviders, fetchAgentDnsZones, upsertAgentCloudflareDns } from '@/lib/agent-api.js';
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
import { Badge } from '@/components/ui/badge/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import SettingHelpTip from '@/components/settings/SettingHelpTip.vue';
import { formatPublicHost } from '../constants.js';
import { getDnsProviderCredentialHint, getDnsProviderTypeLabelKey } from '../domains-certs/types.js';
import type { DnsProviderInfo, DnsZone, WorkerInfo } from '../types.js';

const props = withDefaults(
  defineProps<{
    show: boolean;
    workers: WorkerInfo[];
    initialWorkerId?: string;
    initialProviders?: DnsProviderInfo[];
    initialProviderId?: string;
    initialZones?: DnsZone[];
    initialZoneId?: string;
    hideIp?: boolean;
  }>(),
  {
    initialWorkerId: '',
    initialProviders: () => [],
    initialProviderId: '',
    initialZones: () => [],
    initialZoneId: '',
    hideIp: false,
  },
);

const emit = defineEmits<{
  'update:show': [value: boolean];
  saved: [payload: { providerId: string; zoneId: string; recordName: string; workerId: string }];
  'manage-providers': [];
  flash: [message: string, isError?: boolean];
}>();

const { t } = useI18n();

const providers = ref<DnsProviderInfo[]>([]);
const selectedProviderId = ref('');
const zones = ref<DnsZone[]>([]);
const selectedZoneId = ref('');
const zonesByProvider = new Map<string, DnsZone[]>();

const loadingProviders = ref(false);
const loadingZones = ref(false);
const providersLoaded = ref(false);
const saving = ref(false);

const bindWorkerId = ref('');
const bindSubdomain = ref('');
const subdomainUserEdited = ref(false);
const bindProxied = ref(false);
const bindSyncWorkerHost = ref(true);
const bindEnableDdns = ref(false);

let openSeq = 0;
let zonesLoadSeq = 0;

function resolveWorkerBindTarget(wk?: WorkerInfo | null): string {
  if (!wk) return '';
  return (wk.reportedPublicIpv4 || wk.reportedPublicIpv6 || wk.reportedPublicHost || wk.publicHost || '').trim();
}

function inferDnsRecordType(host: string): 'A' | 'AAAA' | 'CNAME' {
  const trimmed = host.trim();
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(trimmed)) return 'A';
  if (trimmed.includes(':')) return 'AAAA';
  return 'CNAME';
}

function findMatchingZoneForWorker(wk: WorkerInfo | null | undefined, zoneList: DnsZone[]): DnsZone | null {
  if (!wk || zoneList.length === 0) return null;
  if (wk.ddns?.zoneId) {
    const byId = zoneList.find((z) => z.id === wk.ddns?.zoneId);
    if (byId) return byId;
  }
  const targetLower = resolveWorkerBindTarget(wk).toLowerCase();
  const wkPub = (wk.ddns?.recordName || wk.publicHost || '').trim().toLowerCase().replace(/\.+$/, '');
  if (!wkPub || wkPub === targetLower) return null;

  let best: DnsZone | null = null;
  for (const z of zoneList) {
    const zoneLower = z.name.trim().toLowerCase().replace(/\.+$/, '');
    if (!zoneLower) continue;
    if (wkPub === zoneLower || wkPub.endsWith(`.${zoneLower}`)) {
      if (!best || zoneLower.length > best.name.length) {
        best = z;
      }
    }
  }
  return best;
}

function deriveSubdomainForWorkerAndZone(wk: WorkerInfo | null | undefined, zone: DnsZone | null | undefined): string {
  if (!wk || !zone) return '';
  const zoneLower = zone.name.trim().toLowerCase().replace(/\.+$/, '');
  const targetLower = resolveWorkerBindTarget(wk).toLowerCase();
  const wkPub = (wk.ddns?.recordName || wk.publicHost || '').trim().toLowerCase().replace(/\.+$/, '');
  if (zoneLower && wkPub && wkPub !== targetLower) {
    if (wkPub === zoneLower) return '@';
    if (wkPub.endsWith(`.${zoneLower}`)) {
      return wkPub.slice(0, wkPub.length - zoneLower.length - 1);
    }
  }
  return '';
}

const selectedProvider = computed(
  () => providers.value.find((p) => p.id === selectedProviderId.value) || providers.value[0] || null,
);
const isCloudflareProvider = computed(
  () => (selectedProvider.value?.type || 'cloudflare').trim().toLowerCase() === 'cloudflare',
);
const defaultTtl = computed(() => (isCloudflareProvider.value ? 1 : 600));
const selectedZone = computed(() => zones.value.find((z) => z.id === selectedZoneId.value) || null);

const selectedBindWorker = computed(() => props.workers.find((w) => w.id === bindWorkerId.value) || null);
const selectedBindTargetHost = computed(() => resolveWorkerBindTarget(selectedBindWorker.value));
const selectedBindRecordType = computed(() => inferDnsRecordType(selectedBindTargetHost.value));
const isCnameBindTarget = computed(
  () => Boolean(selectedBindTargetHost.value) && selectedBindRecordType.value === 'CNAME',
);

const fullBindDomain = computed(() => {
  const zone = selectedZone.value;
  if (!zone) return '';
  const prefix = bindSubdomain.value.trim().replace(/\.+$/, '');
  if (!prefix || prefix === '@') return zone.name;
  return prefix.endsWith(`.${zone.name}`) ? prefix : `${prefix}.${zone.name}`;
});

const workerOptions = computed(() =>
  props.workers.map((wk) => {
    const rawHost = resolveWorkerBindTarget(wk);
    return {
      value: wk.id,
      label: `${wk.name} (${formatPublicHost(rawHost, props.hideIp)})`,
    };
  }),
);

const providerOptions = computed(() =>
  providers.value.map((p) => ({
    value: p.id,
    label: `${p.name} · ${t(getDnsProviderTypeLabelKey(p.type))}${
      p.isDefault ? ` (${t('agents.modals.cloudflare.providerDefaultBadge')})` : ''
    } · ${getDnsProviderCredentialHint(p)}`,
  })),
);

const zoneOptions = computed(() =>
  zones.value.map((z) => ({
    value: z.id,
    label: z.status ? `${z.name} (${z.status})` : z.name,
  })),
);

const canSubmit = computed(
  () =>
    !saving.value &&
    !loadingProviders.value &&
    !loadingZones.value &&
    providers.value.length > 0 &&
    Boolean(selectedZone.value) &&
    Boolean(selectedBindWorker.value) &&
    Boolean(selectedBindTargetHost.value),
);

function syncDdnsForWorker(wk: WorkerInfo | null) {
  const targetHost = resolveWorkerBindTarget(wk);
  const isCname = Boolean(targetHost) && inferDnsRecordType(targetHost) === 'CNAME';
  bindEnableDdns.value = isCname ? false : Boolean(wk?.ddns?.enabled);
}

function applyZonesList(list: DnsZone[], preferredZoneId?: string, preserveUserSubdomain = false) {
  zones.value = list;
  const matchedByPreferred = preferredZoneId ? list.find((z) => z.id === preferredZoneId) : null;
  const matchedByWorker = findMatchingZoneForWorker(selectedBindWorker.value, list);
  const chosen = matchedByPreferred || matchedByWorker || list[0] || null;
  selectedZoneId.value = chosen?.id || '';
  if (!preserveUserSubdomain || !subdomainUserEdited.value) {
    bindSubdomain.value = deriveSubdomainForWorkerAndZone(selectedBindWorker.value, chosen);
  }
}

async function loadZonesForProvider(
  providerId: string,
  seqOpen: number,
  options?: { preferredZoneId?: string; preserveUserSubdomain?: boolean },
) {
  const reqSeq = ++zonesLoadSeq;
  if (!providerId) {
    zones.value = [];
    selectedZoneId.value = '';
    loadingZones.value = false;
    return;
  }

  const cached = zonesByProvider.get(providerId);
  if (cached) {
    applyZonesList(cached, options?.preferredZoneId, options?.preserveUserSubdomain);
    loadingZones.value = false;
    return;
  }

  loadingZones.value = true;
  try {
    const res = await fetchAgentDnsZones<{ success: boolean; zones?: DnsZone[]; error?: string }>(providerId);
    if (seqOpen !== openSeq || reqSeq !== zonesLoadSeq || !props.show || providerId !== selectedProviderId.value) {
      return;
    }
    const list = Array.isArray(res.zones) ? res.zones : [];
    zonesByProvider.set(providerId, list);
    applyZonesList(list, options?.preferredZoneId, options?.preserveUserSubdomain);
  } catch (err) {
    if (seqOpen === openSeq && reqSeq === zonesLoadSeq && props.show && providerId === selectedProviderId.value) {
      zones.value = [];
      selectedZoneId.value = '';
      emit('flash', err instanceof Error ? err.message : String(err), true);
    }
  } finally {
    if (seqOpen === openSeq && reqSeq === zonesLoadSeq) {
      loadingZones.value = false;
    }
  }
}

async function initModal() {
  const seqOpen = ++openSeq;
  zonesLoadSeq += 1;
  zonesByProvider.clear();
  providers.value = [];
  selectedProviderId.value = '';
  zones.value = [];
  selectedZoneId.value = '';
  providersLoaded.value = false;
  loadingZones.value = false;
  subdomainUserEdited.value = false;
  bindProxied.value = false;
  bindSyncWorkerHost.value = true;

  const preferredWorkerId =
    props.initialWorkerId && props.workers.some((w) => w.id === props.initialWorkerId)
      ? props.initialWorkerId
      : props.workers[0]?.id || '';
  bindWorkerId.value = preferredWorkerId;
  const matchedWk = props.workers.find((w) => w.id === preferredWorkerId) || null;
  syncDdnsForWorker(matchedWk);
  bindSubdomain.value = '';

  let loadedProviders: DnsProviderInfo[] = [];
  if (props.initialProviders.length > 0) {
    loadedProviders = [...props.initialProviders];
    loadingProviders.value = false;
  } else {
    loadingProviders.value = true;
    try {
      const res = await fetchAgentDnsProviders<{ success: boolean; providers?: DnsProviderInfo[] }>();
      if (seqOpen !== openSeq || !props.show) return;
      loadedProviders = Array.isArray(res.providers) ? res.providers : [];
    } catch (err) {
      if (seqOpen === openSeq && props.show) {
        emit('flash', err instanceof Error ? err.message : String(err), true);
      }
      loadedProviders = [];
    } finally {
      if (seqOpen === openSeq) {
        loadingProviders.value = false;
      }
    }
  }

  if (seqOpen !== openSeq || !props.show) return;
  providers.value = loadedProviders;
  providersLoaded.value = true;

  if (loadedProviders.length === 0) {
    return;
  }

  const byInitialProvider =
    props.initialProviderId && loadedProviders.some((p) => p.id === props.initialProviderId)
      ? props.initialProviderId
      : '';
  const byWorkerDdns =
    matchedWk?.ddns?.providerId && loadedProviders.some((p) => p.id === matchedWk.ddns?.providerId)
      ? matchedWk.ddns.providerId
      : '';
  const resolvedProviderId =
    byInitialProvider || byWorkerDdns || loadedProviders.find((p) => p.isDefault)?.id || loadedProviders[0].id;
  selectedProviderId.value = resolvedProviderId;

  const canSeedInitialZones =
    props.initialZones.length > 0 &&
    (resolvedProviderId === props.initialProviderId || (!props.initialProviderId && loadedProviders.length === 1));
  if (canSeedInitialZones) {
    zonesByProvider.set(resolvedProviderId, [...props.initialZones]);
  }

  const stayedOnInitialProvider = !props.initialProviderId || resolvedProviderId === props.initialProviderId;
  const preferredZoneId = stayedOnInitialProvider ? props.initialZoneId : '';
  await loadZonesForProvider(resolvedProviderId, seqOpen, {
    preferredZoneId,
    preserveUserSubdomain: false,
  });
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      void initModal();
      return;
    }
    openSeq += 1;
    zonesLoadSeq += 1;
    loadingProviders.value = false;
    loadingZones.value = false;
    saving.value = false;
  },
  { immediate: true },
);

function handleWorkerChange(workerId: string) {
  if (!workerId || workerId === bindWorkerId.value) return;
  bindWorkerId.value = workerId;
  subdomainUserEdited.value = false;
  const wk = props.workers.find((w) => w.id === workerId) || null;
  syncDdnsForWorker(wk);
  const matchedZone = findMatchingZoneForWorker(wk, zones.value);
  if (matchedZone) {
    selectedZoneId.value = matchedZone.id;
  }
  bindSubdomain.value = deriveSubdomainForWorkerAndZone(wk, selectedZone.value);
}

function handleProviderChange(providerId: string) {
  if (!providerId || providerId === selectedProviderId.value) return;
  selectedProviderId.value = providerId;
  selectedZoneId.value = '';
  zones.value = [];
  if (!isCloudflareProvider.value) {
    bindProxied.value = false;
  }
  void loadZonesForProvider(providerId, openSeq, { preserveUserSubdomain: true });
}

function handleZoneChange(zoneId: string) {
  if (!zoneId || zoneId === selectedZoneId.value) return;
  selectedZoneId.value = zoneId;
  if (!subdomainUserEdited.value) {
    bindSubdomain.value = deriveSubdomainForWorkerAndZone(selectedBindWorker.value, selectedZone.value);
  }
}

function handleOpenProviderSettings() {
  emit('update:show', false);
  emit('manage-providers');
}

async function submitQuickBind() {
  const zone = selectedZone.value;
  const wk = selectedBindWorker.value;
  if (!zone) {
    emit('flash', t('agents.modals.cloudflare.zoneRequired'), true);
    return;
  }
  const targetHost = resolveWorkerBindTarget(wk);
  if (!wk || !targetHost) {
    emit('flash', t('agents.modals.cloudflare.workerHostMissing'), true);
    return;
  }
  const fullName = fullBindDomain.value || zone.name;
  const recType = inferDnsRecordType(targetHost);

  saving.value = true;
  try {
    const ddnsFlag = recType === 'CNAME' ? (wk.ddns?.enabled ? false : undefined) : bindEnableDdns.value;
    const res = await upsertAgentCloudflareDns<{
      success: boolean;
      action?: string;
      workerUpdated?: boolean;
      error?: string;
    }>(
      zone.id,
      {
        type: recType,
        name: fullName,
        content: targetHost,
        ttl: defaultTtl.value,
        ...(isCloudflareProvider.value ? { proxied: bindProxied.value } : {}),
        workerId: wk.id,
        syncWorkerPublicHost: bindSyncWorkerHost.value,
        ...(ddnsFlag !== undefined ? { enableDdns: ddnsFlag } : {}),
      },
      selectedProviderId.value || undefined,
    );
    if (!res.success) {
      emit('flash', res.error || t('agents.modals.cloudflare.bindFailed'), true);
      return;
    }
    if (res.workerUpdated) {
      emit(
        'flash',
        t('agents.modals.cloudflare.bindSuccessWithWorkerSync', {
          name: fullName,
          type: recType,
          worker: wk.name,
        }),
      );
    } else {
      emit('flash', t('agents.modals.cloudflare.bindSuccess', { name: fullName, type: recType, worker: wk.name }));
    }
    emit('saved', {
      providerId: selectedProviderId.value,
      zoneId: zone.id,
      recordName: fullName,
      workerId: wk.id,
    });
    emit('update:show', false);
  } catch (err) {
    emit('flash', err instanceof Error ? err.message : String(err), true);
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <Dialog :open="show" @update:open="(val) => emit('update:show', val)">
    <DialogContent :aria-describedby="undefined" size="md">
      <DialogHeader>
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2 min-w-0">
            <Link2 class="h-4 w-4 text-fg shrink-0" />
            <DialogTitle class="truncate">
              {{ t('agents.modals.cloudflare.quickBindModalTitle') }}
            </DialogTitle>
            <SettingHelpTip :content="t('agents.modals.cloudflare.quickBindHint')" />
          </div>
          <DialogCloseButton @click="emit('update:show', false)" />
        </div>
      </DialogHeader>

      <DialogBody class="p-0 sm:p-0">
        <div
          v-if="loadingProviders"
          class="py-8 flex flex-col items-center justify-center gap-2 text-xs text-fg-muted"
          data-testid="quick-bind-loading-providers"
        >
          <Loader2 class="h-5 w-5 animate-spin" />
          <span>{{ t('agents.modals.cloudflare.loadingProviders') }}</span>
        </div>

        <div
          v-else-if="providersLoaded && providers.length === 0"
          class="p-6 text-center space-y-3"
          data-testid="quick-bind-no-providers"
        >
          <div class="mx-auto flex h-9 w-9 items-center justify-center rounded-full border border-line bg-inset">
            <Cloud class="h-4 w-4 text-fg-muted" />
          </div>
          <p class="text-xs text-fg-muted leading-relaxed">
            {{ t('agents.modals.cloudflare.missingTokenDnsHint') }}
          </p>
          <Button
            data-testid="quick-bind-manage-providers-btn"
            size="sm"
            type="button"
            variant="secondary"
            @click="handleOpenProviderSettings"
          >
            <KeyRound class="h-3.5 w-3.5 mr-1.5" />
            {{ t('agents.modals.cloudflare.configureProvidersBtn') }}
          </Button>
        </div>

        <div v-else class="bezel-sections text-xs">
          <div class="space-y-3.5">
            <label class="flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.bindWorkerLabel') }}</span>
              <Select
                :model-value="bindWorkerId || undefined"
                @update:model-value="(val) => handleWorkerChange(String(val ?? ''))"
              >
                <SelectTrigger data-testid="quick-bind-worker-select" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in workerOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </label>

            <label v-if="providers.length > 1" class="flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.providerLabel') }}</span>
              <Select
                :model-value="selectedProviderId || undefined"
                @update:model-value="(val) => handleProviderChange(String(val ?? ''))"
              >
                <SelectTrigger data-testid="quick-bind-provider-select" size="sm">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in providerOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </label>

            <label class="flex flex-col gap-1.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.zoneLabel') }}</span>
                <span
                  v-if="loadingZones"
                  class="inline-flex items-center gap-1 text-[11px] text-fg-muted"
                  data-testid="quick-bind-loading-zones"
                >
                  <Loader2 class="h-3 w-3 animate-spin" />
                  {{ t('agents.modals.cloudflare.loadingZones') }}
                </span>
              </div>
              <Select
                :disabled="loadingZones || zones.length === 0"
                :model-value="selectedZoneId || undefined"
                @update:model-value="(val) => handleZoneChange(String(val ?? ''))"
              >
                <SelectTrigger data-testid="quick-bind-zone-select" size="sm">
                  <SelectValue :placeholder="t('agents.modals.cloudflare.selectZonePlaceholder')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="opt in zoneOptions" :key="opt.value" :value="opt.value">
                    {{ opt.label }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <p v-if="!loadingZones && zones.length === 0" class="text-[11px] text-fg-subtle">
                {{ t('agents.modals.cloudflare.emptyZonesHint') }}
              </p>
            </label>

            <label class="flex flex-col gap-1.5">
              <span class="font-medium text-fg">{{ t('agents.modals.cloudflare.bindSubdomainLabel') }}</span>
              <div class="flex items-center gap-1.5">
                <input
                  v-model="bindSubdomain"
                  :placeholder="t('agents.modals.cloudflare.bindSubdomainPlaceholder')"
                  class="flex-1 h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle font-mono focus:border-line-strong focus:outline-none"
                  data-testid="quick-bind-subdomain-input"
                  type="text"
                  @input="subdomainUserEdited = true"
                />
                <span v-if="selectedZone" class="text-[11px] font-mono text-fg-muted max-w-[45%] truncate shrink-0">
                  .{{ selectedZone.name }}
                </span>
              </div>
            </label>

            <div
              v-if="selectedBindTargetHost || fullBindDomain"
              class="rounded-md border border-line/70 bg-inset/50 px-3 py-2 text-[11px] font-mono text-fg-muted space-y-1"
              data-testid="quick-bind-preview"
            >
              <div v-if="fullBindDomain && selectedBindTargetHost" class="flex flex-wrap items-center gap-1.5">
                <span>{{ t('agents.modals.cloudflare.quickBindPreviewLabel') }}:</span>
                <span class="text-fg font-semibold">{{ fullBindDomain }}</span>
                <ArrowRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle" />
                <Badge class="bg-inset px-1 text-fg" size="2xs" variant="default">
                  {{ selectedBindRecordType }}
                </Badge>
                <ArrowRight aria-hidden="true" class="h-3 w-3 shrink-0 text-fg-subtle" />
                <span class="text-fg font-semibold">{{ formatPublicHost(selectedBindTargetHost, props.hideIp) }}</span>
              </div>
              <div v-else-if="selectedBindTargetHost">
                {{ t('agents.modals.cloudflare.quickBindTargetIpLabel') }}:
                <span class="text-fg font-semibold">{{ formatPublicHost(selectedBindTargetHost, props.hideIp) }}</span>
              </div>
            </div>
          </div>

          <div class="bezel-section-raw divide-y divide-line-subtle">
            <div v-if="isCloudflareProvider" class="flex items-center justify-between gap-2 px-3.5 py-2.5 sm:px-4">
              <span class="text-xs font-medium text-fg-muted">{{
                t('agents.modals.cloudflare.enableProxiedLabel')
              }}</span>
              <Switch v-model="bindProxied" class="shrink-0" data-testid="quick-bind-proxied-switch" />
            </div>
            <div class="flex items-center justify-between gap-2 px-3.5 py-2.5 sm:px-4">
              <span class="text-xs font-medium text-fg-muted">{{
                t('agents.modals.cloudflare.syncWorkerHostLabel')
              }}</span>
              <Switch v-model="bindSyncWorkerHost" class="shrink-0" data-testid="dns-quick-bind-sync-host-switch" />
            </div>
            <div
              :class="isCnameBindTarget ? 'opacity-60' : ''"
              class="flex items-center justify-between gap-2 px-3.5 py-2.5 sm:px-4"
            >
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-xs font-medium text-fg-muted truncate">{{
                  t('agents.modals.cloudflare.enableDdnsLabel')
                }}</span>
                <SettingHelpTip :content="t('agents.modals.cloudflare.enableDdnsHint')" />
              </div>
              <Switch
                v-model="bindEnableDdns"
                :disabled="isCnameBindTarget"
                class="shrink-0"
                data-testid="dns-enable-ddns-switch"
              />
            </div>
            <p
              v-if="isCnameBindTarget"
              class="px-3.5 py-2 sm:px-4 text-[11px] text-fg-subtle"
              data-testid="dns-ddns-cname-hint"
            >
              {{ t('agents.modals.cloudflare.ddnsCnameUnsupportedHint') }}
            </p>
          </div>
        </div>
      </DialogBody>

      <DialogFooter>
        <Button type="button" variant="secondary" @click="emit('update:show', false)">
          {{ t('agents.modals.cloudflare.cancel') }}
        </Button>
        <Button :disabled="!canSubmit" data-testid="dns-modal-submit" type="button" @click="submitQuickBind">
          <Loader2 v-if="saving" class="h-3.5 w-3.5 animate-spin mr-1.5" />
          {{ saving ? t('agents.modals.cloudflare.binding') : t('agents.modals.cloudflare.bindNow') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
