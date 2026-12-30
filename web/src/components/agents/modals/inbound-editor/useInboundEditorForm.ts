import { computed, nextTick, onScopeDispose, reactive, ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.js';
import {
  fetchAgentCerts,
  fetchAgentXrayUuid,
  generateAgentRealityKeypair,
  generateAgentVlessEncryptionKeypair,
  generateAgentWireguardKeypair,
  issueAgentWorkerCert,
  saveAgentInbound,
  scanAgentRealityTargets,
} from '@/lib/agent-api.js';
import {
  BYTES_PER_GB,
  formatPublicHost,
  NETWORK_OPTIONS,
  SECURITY_OPTIONS,
  splitCommaList,
  toDatetimeLocal,
} from '../../constants.js';
import type {
  CertInfo,
  CertKeyType,
  InboundModalTab,
  InboundSpec,
  ManagedCertInfo,
  ProtocolName,
  RealityScanResult,
  WorkerInfo,
} from '../../types.js';
import {
  coreCatalog,
  ensureCoreCapabilitiesLoaded,
  getCoreDescriptor,
  getProtocolCapability,
  getTransportDescriptor,
  getWorkerCoreStatus,
  normalizeCoreId,
  resolveDefaultCoreForProtocol,
} from './coreCapabilities.js';
import { hydrateProtocolFields } from './protocolRegistry.js';
import {
  buildInboundPayload,
  certMatchesAnyName,
  createDefaultInboundFormState,
  defaultSockopt,
  getCertCandidateDomains,
  serializeHeaderMap,
} from './inboundFormHelpers.js';

export {
  AUTO_TLS_SENTINEL,
  certMatchesAnyName,
  certMatchesDomain,
  createDefaultInboundFormState,
  DEFAULT_RELAY_SENTINEL,
  defaultSockopt,
  getCertCandidateDomains,
  MANUAL_CERT_SENTINEL,
  MIXED_AUTH_OPTIONS,
  NONE_SENTINEL,
  parseHeaderMap,
  serializeHeaderMap,
  SS_NETWORK_OPTIONS,
  type InboundEditorFormState,
} from './inboundFormHelpers.js';

export interface InboundEditorProps {
  show: boolean;
  editingInbound: InboundSpec | null;
  cloningInbound?: InboundSpec | null;
  workers: WorkerInfo[];
  defaultWorkerId: string;
  inboundsCount: number;
  hideIp?: boolean;
}

export interface InboundEditorCallbacks {
  onClose: () => void;
  onSaved: (inboundId: string | undefined, message: string) => void;
  onRefreshWorkers: () => void;
  onFlash: (message: string, isError?: boolean) => void;
}

const PRESET_FLASH_KEY_MAP: Record<string, string> = {
  'reality-vision': 'agents.modals.inboundEditor.presetAppliedRealityVision',
  'xhttp-reality': 'agents.modals.inboundEditor.presetAppliedXhttpReality',
  'ws-tls-cf': 'agents.modals.inboundEditor.presetAppliedWsTlsCf',
  'httpupgrade-tls-cf': 'agents.modals.inboundEditor.presetAppliedHttpupgradeTlsCf',
  hysteria2: 'agents.modals.inboundEditor.presetAppliedHysteria2',
  anytls: 'agents.modals.inboundEditor.presetAppliedAnytls',
  tuic: 'agents.modals.inboundEditor.presetAppliedTuic',
};

export function useInboundEditorForm(props: InboundEditorProps, callbacks: InboundEditorCallbacks) {
  const { t } = useI18n();
  const activeModalTab = ref<InboundModalTab>('basic');
  const selectedPreset = ref('');
  const savingInbound = ref(false);
  const generatingKeys = ref(false);
  const generatingWgKeys = ref(false);
  const generatingVlessEnc = ref(false);
  const selectedTlsCertDomain = ref('');
  const issueCertDomain = ref('');
  const issueCertEmail = ref('');
  const issueCertKeyType = ref<CertKeyType>('ecdsa256');
  const issuingCert = ref(false);
  const showScannerModal = ref(false);
  const scanningReality = ref(false);
  const realityScanResult = ref<RealityScanResult | null>(null);
  const showJsonPreview = ref(false);
  const masterCerts = ref<ManagedCertInfo[]>([]);
  let masterCertsLoaded = false;
  let certRefreshTimer: ReturnType<typeof setTimeout> | null = null;

  function clearCertRefreshTimer() {
    if (certRefreshTimer !== null) {
      clearTimeout(certRefreshTimer);
      certRefreshTimer = null;
    }
  }

  onScopeDispose(clearCertRefreshTimer);

  const form = reactive(createDefaultInboundFormState());

  // Capability-driven computed state
  const availableCores = computed(() => coreCatalog.value.cores);
  const currentCoreDesc = computed(() => getCoreDescriptor(form.core));
  const availableProtocols = computed(() => currentCoreDesc.value.protocols);
  const currentCap = computed(() => getProtocolCapability(form.core, form.protocol));
  const currentTransportDesc = computed(() => getTransportDescriptor(form.network));

  const allowedNetworkOptions = computed(() =>
    NETWORK_OPTIONS.filter((opt) => currentCap.value.allowedNetworks.includes(opt.value)),
  );
  const effectiveAllowedSecurities = computed(() => {
    const base = currentCap.value.allowedSecurities;
    const trAllowed = currentTransportDesc.value?.allowedSecurities;
    if (trAllowed && trAllowed.length > 0) {
      const narrowed = base.filter((sec) => trAllowed.includes(sec));
      if (narrowed.length > 0) return narrowed;
    }
    return base;
  });
  const allowedSecurityOptions = computed(() =>
    SECURITY_OPTIONS.filter((opt) => effectiveAllowedSecurities.value.includes(opt.value)),
  );

  const transportSchemaValues = computed<Record<string, unknown>>(() => {
    if (form.network === 'xdrive') {
      return {
        service: form.xdriveService,
        remoteFolder: form.xdriveRemoteFolder,
        secrets: form.xdriveSecrets,
        s3Endpoint: form.xdriveS3Endpoint,
        s3Region: form.xdriveS3Region,
        s3Bucket: form.xdriveS3Bucket,
        s3PathStyle: form.xdriveS3PathStyle,
        extra: form.xdriveExtra,
      };
    }
    return {};
  });

  function updateTransportSchemaField(key: string, value: unknown) {
    if (form.network === 'xdrive') {
      switch (key) {
        case 'service':
          form.xdriveService = String(value ?? 's3');
          break;
        case 'remoteFolder':
          form.xdriveRemoteFolder = String(value ?? '');
          break;
        case 'secrets':
          form.xdriveSecrets = String(value ?? '');
          break;
        case 's3Endpoint':
          form.xdriveS3Endpoint = String(value ?? '');
          break;
        case 's3Region':
          form.xdriveS3Region = String(value ?? '');
          break;
        case 's3Bucket':
          form.xdriveS3Bucket = String(value ?? '');
          break;
        case 's3PathStyle':
          form.xdriveS3PathStyle = Boolean(value);
          break;
        case 'extra':
          form.xdriveExtra = String(value ?? '');
          break;
      }
    }
  }

  const presetOptions = computed(() => [
    { value: '', label: t('agents.modals.inboundEditor.presetPlaceholder'), core: '' },
    ...coreCatalog.value.presets.map((p) => ({
      value: p.id,
      label: `[${getCoreDescriptor(p.core).name}] ${p.label}`,
      core: p.core,
    })),
  ]);

  const modalTabs = computed<Array<{ id: InboundModalTab; label: string }>>(() => {
    const tabs: Array<{ id: InboundModalTab; label: string }> = [
      { id: 'basic', label: t('agents.modals.inboundEditor.tabBasic') },
    ];
    if (currentCap.value.canTransport || currentCap.value.canSecurity) {
      tabs.push({ id: 'network', label: t('agents.modals.inboundEditor.tabNetwork') });
    }
    tabs.push({ id: 'advanced', label: t('agents.modals.inboundEditor.tabAdvanced') });
    tabs.push({ id: 'preview', label: t('agents.modals.inboundEditor.tabPreview') });
    return tabs;
  });

  // 回填已有入站或套用预设时关闭联动默认值覆写，待本轮微任务刷完再恢复
  let isHydrating = false;
  let hydrateToken = 0;

  function runWhileHydrating(fn: () => void) {
    isHydrating = true;
    const token = ++hydrateToken;
    try {
      fn();
    } finally {
      void nextTick(() => {
        if (hydrateToken === token) {
          isHydrating = false;
        }
      });
    }
  }

  function syncFormToCapability(previousProto?: string) {
    const coreDesc = getCoreDescriptor(form.core);
    if (!coreDesc.protocols.some((p) => p.id === form.protocol)) {
      form.protocol = (coreDesc.protocols[0]?.id || 'vless') as ProtocolName;
    }
    const cap = getProtocolCapability(form.core, form.protocol);

    if (!modalTabs.value.some((tab) => tab.id === activeModalTab.value)) {
      activeModalTab.value = 'basic';
    }

    if (!cap.canTransport) {
      form.network = (cap.defaultNetwork || 'tcp') as typeof form.network;
    } else if (!cap.allowedNetworks.includes(form.network)) {
      form.network = (cap.defaultNetwork || cap.allowedNetworks[0] || 'tcp') as typeof form.network;
    }

    if (!cap.canSecurity) {
      form.security = 'none';
    } else if (!effectiveAllowedSecurities.value.includes(form.security)) {
      const preferred = effectiveAllowedSecurities.value.includes(cap.defaultSecurity)
        ? cap.defaultSecurity
        : effectiveAllowedSecurities.value[0] || 'none';
      form.security = preferred as typeof form.security;
    }

    if (!cap.supportsSniMux) {
      form.sniMux = false;
    }
    if (!cap.canSockopt) {
      form.sockopt.enabled = false;
    }

    if (cap.canSecurity && form.security === 'tls') {
      const targetAlpn = (cap.defaultAlpn && cap.defaultAlpn.length > 0 ? cap.defaultAlpn : ['h2', 'http/1.1']).join(
        ',',
      );
      if (!form.tlsAlpn.trim() || form.tlsAlpn === 'h3' || form.tlsAlpn === 'h2,http/1.1') {
        form.tlsAlpn = targetAlpn;
      }
      if (cap.supportsSelfSignedTls && !form.tlsCertFile.trim() && !form.tlsKeyFile.trim() && !form.tlsCertPem.trim()) {
        form.tlsAllowInsecure = true;
      }
    }

    if (!props.editingInbound && previousProto && previousProto !== form.protocol && cap.defaultPort > 0) {
      const prevKnownPorts = new Set(coreCatalog.value.cores.flatMap((c) => c.protocols.map((p) => p.defaultPort)));
      if (prevKnownPorts.has(form.port) || form.port === 24443 + props.inboundsCount) {
        form.port = cap.defaultPort;
      }
    }

    if (previousProto && previousProto !== form.protocol) {
      form.protocolSettings = buildDefaultProtocolSettings(cap);
    } else if (cap.fields?.length) {
      for (const f of cap.fields) {
        if (form.protocolSettings[f.key] === undefined && f.default !== undefined) {
          form.protocolSettings[f.key] = f.default;
        }
      }
    }
  }

  function buildDefaultProtocolSettings(cap: typeof currentCap.value): Record<string, unknown> {
    const out: Record<string, unknown> = {};
    for (const f of cap.fields || []) {
      if (f.default !== undefined) {
        out[f.key] = f.default;
      }
    }
    return out;
  }

  function updateProtocolSchemaField(key: string, value: unknown) {
    form.protocolSettings = {
      ...form.protocolSettings,
      [key]: value,
    };
  }

  watch(
    () => [form.core, form.protocol, form.network] as const,
    ([, newProto], [, oldProto]) => {
      if (isHydrating) return;
      syncFormToCapability(oldProto !== newProto ? oldProto : undefined);
    },
  );

  function selectCore(coreId: string) {
    const norm = normalizeCoreId(coreId);
    if (!norm || form.core === norm) return;
    form.core = norm;
  }

  function selectProtocol(protoId: string) {
    if (!protoId || form.protocol === protoId) return;
    form.protocol = protoId as ProtocolName;
  }

  const workerOptions = computed(() =>
    props.workers.map((wk) => ({
      value: wk.id,
      label: `${wk.name} (${formatPublicHost(wk.publicHost, Boolean(props.hideIp))})`,
    })),
  );
  const formWorker = computed(() => props.workers.find((wk) => wk.id === form.workerId) || null);
  const workerCoreStatusMap = computed(() => {
    const out: Record<string, ReturnType<typeof getWorkerCoreStatus>> = {};
    for (const core of availableCores.value) {
      out[core.id] = getWorkerCoreStatus(formWorker.value, core.id);
    }
    return out;
  });
  const formWorkerCertOptions = computed(() => {
    const workerCerts = formWorker.value?.certs || [];
    const coveredDomains = new Set(workerCerts.map((c) => c.domain.toLowerCase()));
    const options: Array<{ value: string; label: string }> = [
      { value: '', label: t('agents.modals.inboundEditor.manualCertOption') },
      ...workerCerts.map((c) => ({
        value: c.domain,
        label: t('agents.modals.inboundEditor.certDaysLeftOption', { domain: c.domain, days: c.daysLeft }),
      })),
    ];
    for (const mc of masterCerts.value) {
      const dom = String(mc.domain || '').trim();
      if (!dom || coveredDomains.has(dom.toLowerCase())) continue;
      options.push({
        value: `master:${dom}`,
        label: t('agents.modals.inboundEditor.masterCertAutoPushOption', { domain: dom, days: mc.daysLeft }),
      });
    }
    return options;
  });
  const relayTargetOptions = computed(() => [
    { value: '', label: t('agents.modals.inboundEditor.defaultRelayOption') },
    ...props.workers
      .filter((wk) => wk.id !== form.workerId)
      .map((wk) => ({
        value: wk.id,
        label: t('agents.modals.inboundEditor.relayTargetOption', {
          name: wk.name,
          status: wk.online
            ? t('agents.modals.inboundEditor.relayTargetOnline')
            : t('agents.modals.inboundEditor.relayTargetOffline'),
          host: formatPublicHost(wk.publicHost, Boolean(props.hideIp)),
        }),
      })),
  ]);

  function toggleSniffDest(dest: string) {
    if (form.sniffDestOverride.includes(dest)) {
      form.sniffDestOverride = form.sniffDestOverride.filter((d) => d !== dest);
    } else {
      form.sniffDestOverride = [...form.sniffDestOverride, dest];
    }
  }

  function populateFormFromInbound(ib: InboundSpec, isClone: boolean) {
    runWhileHydrating(() => {
      Object.assign(form, createDefaultInboundFormState());
      const resolvedCore = normalizeCoreId(ib.core) || resolveDefaultCoreForProtocol(ib.protocol);
      form.workerId = isClone ? props.defaultWorkerId || ib.workerId || props.workers[0]?.id || '' : ib.workerId;
      form.core = resolvedCore;
      form.tag = isClone ? '' : ib.tag || '';
      form.remark = isClone ? (ib.remark ? `${ib.remark}-copy` : '') : ib.remark;
      form.tagsText = Array.isArray(ib.tags) ? ib.tags.join(', ') : '';
      form.protocol = ib.protocol;
      form.port = isClone ? (ib.port < 65535 ? ib.port + 1 : 24443 + props.inboundsCount) : ib.port;
      form.listen = ib.listen || '0.0.0.0';
      form.shareHost = ib.shareHost || '';
      form.sharePort = ib.sharePort || 0;
      form.enabled = ib.enabled !== false;
      form.sniMux = Boolean(ib.sniMux);
      form.totalGBInput = ib.totalGB ? Number((ib.totalGB / BYTES_PER_GB).toFixed(2)) : 0;
      form.expiryLocal = toDatetimeLocal(ib.expiryTime || 0);
      form.trafficReset = ib.trafficReset || 'never';

      hydrateProtocolFields(form, ib, isClone);

      const cap = getProtocolCapability(resolvedCore, ib.protocol);
      const seeded = buildDefaultProtocolSettings(cap);
      if (ib.protocolSettings) {
        Object.assign(seeded, ib.protocolSettings);
      }
      if (isClone) {
        if ('psk' in seeded) seeded.psk = '';
        if ('authKey' in seeded) seeded.authKey = '';
      }
      form.protocolSettings = seeded;

      form.sniffingEnabled = ib.sniffing?.enabled !== false;
      form.sniffDestOverride = ib.sniffing?.destOverride?.length
        ? [...ib.sniffing.destOverride]
        : ['http', 'tls', 'quic', 'fakedns'];
      form.sniffMetadataOnly = Boolean(ib.sniffing?.metadataOnly);
      form.sniffRouteOnly = Boolean(ib.sniffing?.routeOnly);
      form.sniffDomainsExcluded = (ib.sniffing?.domainsExcluded || []).join(',');

      const ss = ib.streamSettings || { network: cap.defaultNetwork || 'tcp', security: cap.defaultSecurity || 'none' };
      form.network = (ss.network || cap.defaultNetwork || 'tcp') as typeof form.network;
      form.security = (ss.security || cap.defaultSecurity || 'none') as typeof form.security;

      form.tcpAcceptProxyProtocol = Boolean(ss.tcpSettings?.acceptProxyProtocol);
      form.tcpHttpHeader = ss.tcpSettings?.headerType === 'http';
      form.tcpHttpPath = (ss.tcpSettings?.httpPath || ['/']).join(',');
      form.tcpHttpHost = (ss.tcpSettings?.httpHost || []).join(',');

      form.kcpMtu = ss.kcpSettings?.mtu || 1350;
      form.kcpTti = ss.kcpSettings?.tti || 50;
      form.kcpUplinkCapacity = ss.kcpSettings?.uplinkCapacity ?? 5;
      form.kcpDownlinkCapacity = ss.kcpSettings?.downlinkCapacity ?? 20;
      form.kcpCongestion = Boolean(ss.kcpSettings?.congestion);
      form.kcpReadBufferSize = ss.kcpSettings?.readBufferSize ?? 2;
      form.kcpWriteBufferSize = ss.kcpSettings?.writeBufferSize ?? 2;
      form.kcpHeaderType = ss.kcpSettings?.headerType || 'none';
      form.kcpSeed = ss.kcpSettings?.seed || '';

      form.wsPath = ss.wsSettings?.path || '/';
      form.wsHost = ss.wsSettings?.host || '';
      form.wsAcceptProxyProtocol = Boolean(ss.wsSettings?.acceptProxyProtocol);
      form.wsHeartbeatPeriod = ss.wsSettings?.heartbeatPeriod || 0;
      form.wsHeadersText = serializeHeaderMap(ss.wsSettings?.headers);

      form.grpcServiceName = ss.grpcSettings?.serviceName || 'grpc';
      form.grpcAuthority = ss.grpcSettings?.authority || '';
      form.grpcMultiMode = Boolean(ss.grpcSettings?.multiMode);
      form.grpcIdleTimeout = ss.grpcSettings?.idleTimeout || 0;
      form.grpcHealthCheckTimeout = ss.grpcSettings?.healthCheckTimeout || 0;

      form.xhttpPath = ss.xhttpSettings?.path || '/';
      form.xhttpHost = ss.xhttpSettings?.host || '';
      form.xhttpMode = ss.xhttpSettings?.mode || 'auto';
      form.xhttpScMaxEachPostBytes = ss.xhttpSettings?.scMaxEachPostBytes || '';
      form.xhttpScMaxBufferedPosts = ss.xhttpSettings?.scMaxBufferedPosts || 0;
      form.xhttpScMinPostsIntervalMs = ss.xhttpSettings?.scMinPostsIntervalMs || '';
      form.xhttpPaddingBytes = ss.xhttpSettings?.xPaddingBytes || '';
      form.xhttpNoGrpcHeader = Boolean(ss.xhttpSettings?.noGRPCHeader);
      form.xhttpHeadersText = serializeHeaderMap(ss.xhttpSettings?.headers);

      form.httpupgradePath = ss.httpupgradeSettings?.path || '/';
      form.httpupgradeHost = ss.httpupgradeSettings?.host || '';
      form.httpupgradeAcceptProxyProtocol = Boolean(ss.httpupgradeSettings?.acceptProxyProtocol);
      form.httpupgradeHeadersText = serializeHeaderMap(ss.httpupgradeSettings?.headers);

      form.xdriveService = ss.xdriveSettings?.service || 's3';
      form.xdriveRemoteFolder = ss.xdriveSettings?.remoteFolder || '';
      form.xdriveSecrets = isClone ? '' : (ss.xdriveSettings?.secrets || []).join(',');
      form.xdriveS3Endpoint = ss.xdriveSettings?.s3?.endpoint || '';
      form.xdriveS3Region = ss.xdriveSettings?.s3?.region || 'auto';
      form.xdriveS3Bucket = ss.xdriveSettings?.s3?.bucket || '';
      form.xdriveS3PathStyle = ss.xdriveSettings?.s3?.pathStyle ?? true;
      form.xdriveExtra = ss.xdriveSettings?.extra || '';
      form.rawStreamPatchText =
        ss.rawStreamPatch && Object.keys(ss.rawStreamPatch).length > 0
          ? JSON.stringify(ss.rawStreamPatch, null, 2)
          : '';

      form.tlsServerName = ss.tlsSettings?.serverName || '';
      form.tlsAlpn = (
        ss.tlsSettings?.alpn || (cap.defaultAlpn && cap.defaultAlpn.length > 0 ? cap.defaultAlpn : ['h2', 'http/1.1'])
      ).join(',');
      form.tlsFingerprint = ss.tlsSettings?.fingerprint || 'chrome';
      form.tlsCertMode = ss.tlsSettings?.certPem ? 'content' : 'file';
      form.tlsCertFile = ss.tlsSettings?.certFile || '';
      form.tlsKeyFile = ss.tlsSettings?.keyFile || '';
      form.tlsCertPem = ss.tlsSettings?.certPem || '';
      form.tlsKeyPem = ss.tlsSettings?.keyPem || '';
      form.tlsAllowInsecure = Boolean(ss.tlsSettings?.allowInsecure);
      form.tlsMinVersion = ss.tlsSettings?.minVersion || '';
      form.tlsMaxVersion = ss.tlsSettings?.maxVersion || '';
      form.tlsCipherSuites = ss.tlsSettings?.cipherSuites || '';
      form.tlsRejectUnknownSni = Boolean(ss.tlsSettings?.rejectUnknownSni);
      form.tlsOcspStapling = ss.tlsSettings?.ocspStapling || 0;
      form.tlsEchServerKeys = ss.tlsSettings?.echServerKeys || '';
      form.tlsEchConfigList = ss.tlsSettings?.echConfigList || '';
      selectedTlsCertDomain.value =
        (props.workers.find((w) => w.id === form.workerId)?.certs || []).find((c) => c.certFile === form.tlsCertFile)
          ?.domain || '';
      issueCertDomain.value = form.tlsServerName;
      issueCertEmail.value = '';
      issueCertKeyType.value = 'ecdsa256';

      form.realityShow = Boolean(ss.realitySettings?.show);
      form.realityXver = ss.realitySettings?.xver || 0;
      form.realityDest = ss.realitySettings?.dest || 'www.microsoft.com:443';
      form.realityServerNames = (ss.realitySettings?.serverNames || ['www.microsoft.com']).join(',');
      form.realityPrivateKey = isClone ? '' : ss.realitySettings?.privateKey || '';
      form.realityPublicKey = isClone ? '' : ss.realitySettings?.publicKey || '';
      form.realityShortIds = isClone ? '' : (ss.realitySettings?.shortIds || []).join(',');
      form.realityFingerprint = ss.realitySettings?.fingerprint || 'chrome';
      form.realitySpiderX = ss.realitySettings?.spiderX || '/';
      form.realityMaxTimeDiff = ss.realitySettings?.maxTimediff || 0;
      form.realityMinClientVer = ss.realitySettings?.minClientVer || '';
      form.realityMaxClientVer = ss.realitySettings?.maxClientVer || '';
      form.realityMldsa65Seed = isClone ? '' : ss.realitySettings?.mldsa65Seed || '';
      form.realityMldsa65Verify = isClone ? '' : ss.realitySettings?.mldsa65Verify || '';

      form.sockopt = ss.sockopt
        ? { ...defaultSockopt(), ...ss.sockopt, trustedXForwardedFor: [...(ss.sockopt.trustedXForwardedFor || [])] }
        : defaultSockopt();

      form.relayTargetWorkerId = isClone ? '' : ib.relayTargetWorkerId || '';
      realityScanResult.value = null;
    });
  }

  function initForm() {
    activeModalTab.value = 'basic';
    showJsonPreview.value = false;
    realityScanResult.value = null;
    const ib = props.editingInbound;
    if (ib) {
      populateFormFromInbound(ib, false);
      return;
    }
    if (props.cloningInbound) {
      populateFormFromInbound(props.cloningInbound, true);
      return;
    }

    runWhileHydrating(() => {
      Object.assign(form, createDefaultInboundFormState(), {
        workerId: props.defaultWorkerId || props.workers[0]?.id || '',
        core: availableCores.value[0]?.id || 'xray',
        protocol: (availableCores.value[0]?.protocols[0]?.id || 'vless') as ProtocolName,
        port: 24443 + props.inboundsCount,
      });
      selectedTlsCertDomain.value = '';
      issueCertDomain.value = '';
      issueCertEmail.value = '';
      issueCertKeyType.value = 'ecdsa256';
    });
  }

  async function loadMasterCertsForSelect() {
    if (masterCertsLoaded) return;
    masterCertsLoaded = true;
    try {
      const res = await fetchAgentCerts<{ success?: boolean; certs?: ManagedCertInfo[] }>();
      masterCerts.value = Array.isArray(res?.certs) ? res.certs : [];
    } catch {
      masterCerts.value = [];
    }
  }

  watch(
    () => [props.show, activeModalTab.value] as const,
    ([open, tab], prev) => {
      const prevOpen = prev?.[0] ?? false;
      if (open && !prevOpen) {
        masterCertsLoaded = false;
        void ensureCoreCapabilitiesLoaded();
        initForm();
      }
      if (open && tab === 'network' && !masterCertsLoaded) {
        void loadMasterCertsForSelect();
      }
    },
    { immediate: true },
  );

  function safeCertDomainDir(domain: string): string {
    const trimmed = domain.trim().toLowerCase();
    return trimmed.startsWith('*.') ? `_wildcard.${trimmed.slice(2)}` : trimmed;
  }

  function applyCertDomainToHostFields(resolvedHost: string) {
    const host = resolvedHost.trim();
    if (!host || host.startsWith('*.')) return;
    if (!form.shareHost.trim()) {
      form.shareHost = host;
    }
    if (form.network === 'ws' && !form.wsHost.trim()) {
      form.wsHost = host;
    } else if (form.network === 'xhttp' && !form.xhttpHost.trim()) {
      form.xhttpHost = host;
    } else if (form.network === 'httpupgrade' && !form.httpupgradeHost.trim()) {
      form.httpupgradeHost = host;
    }
  }

  function handleTlsCertSelect(domain: string) {
    selectedTlsCertDomain.value = domain;
    if (!domain) {
      form.managedCertDomain = '';
      return;
    }
    if (domain.startsWith('master:')) {
      const masterDom = domain.slice('master:'.length).trim();
      const mc = masterCerts.value.find((c) => c.domain.toLowerCase() === masterDom.toLowerCase());
      if (!mc) return;
      const currentSni = form.tlsServerName.trim();
      const fakeCertInfo: Pick<CertInfo, 'domain' | 'dnsNames'> = {
        domain: mc.domain,
        dnsNames: mc.domains,
      };
      const currentValidForCert =
        Boolean(currentSni) && currentSni.toLowerCase() !== 'bing.com' && certMatchesAnyName(fakeCertInfo, currentSni);
      if (!mc.domain.startsWith('*.')) {
        if (!currentValidForCert) {
          form.tlsServerName = mc.domain;
        }
      } else if (!currentValidForCert) {
        const apex = mc.domain.slice(2).toLowerCase();
        const hasExactApex = getCertCandidateDomains(fakeCertInfo).some((name) => name.toLowerCase() === apex);
        form.tlsServerName = hasExactApex ? apex : `node.${apex}`;
      }
      applyCertDomainToHostFields(form.tlsServerName);
      const existingCertFile = (formWorker.value?.certs || []).find((c) => c.certFile?.trim())?.certFile?.trim();
      let baseDir = './certs';
      if (existingCertFile) {
        const parts = existingCertFile.split('/');
        if (parts.length >= 3) {
          baseDir = parts.slice(0, -2).join('/') || './certs';
        }
      }
      const safeDir = safeCertDomainDir(mc.domain);
      form.managedCertDomain = mc.domain;
      form.tlsCertMode = 'file';
      form.tlsCertFile = `${baseDir}/${safeDir}/fullchain.pem`;
      form.tlsKeyFile = `${baseDir}/${safeDir}/privkey.pem`;
      form.tlsAllowInsecure = false;
      callbacks.onFlash(t('agents.modals.inboundEditor.certFilledMasterAutoPush', { domain: mc.domain }));
      return;
    }
    form.managedCertDomain = '';
    const cert = (formWorker.value?.certs || []).find((c) => c.domain === domain);
    if (!cert) return;
    const currentSni = form.tlsServerName.trim();
    const currentValidForCert =
      Boolean(currentSni) && currentSni.toLowerCase() !== 'bing.com' && certMatchesAnyName(cert, currentSni);
    if (!cert.domain.startsWith('*.')) {
      if (!currentValidForCert) {
        form.tlsServerName = cert.domain;
      }
    } else if (!currentValidForCert) {
      const apex = cert.domain.slice(2).toLowerCase();
      const hasExactApex = getCertCandidateDomains(cert).some((name) => name.toLowerCase() === apex);
      form.tlsServerName = hasExactApex ? apex : `node.${apex}`;
    }
    applyCertDomainToHostFields(form.tlsServerName);
    form.tlsCertMode = 'file';
    form.tlsCertFile = cert.certFile;
    form.tlsKeyFile = cert.keyFile;
    form.tlsAllowInsecure = false;
    callbacks.onFlash(
      cert.domain.startsWith('*.')
        ? t('agents.modals.inboundEditor.certFilledWildcard', { domain: cert.domain })
        : t('agents.modals.inboundEditor.certFilledExact', { domain: cert.domain }),
    );
  }

  async function issueWorkerCert() {
    if (!form.workerId) {
      callbacks.onFlash(t('agents.modals.inboundEditor.selectWorkerFirst'), true);
      return;
    }
    const targetDomain = (issueCertDomain.value || form.tlsServerName).trim();
    if (!targetDomain) {
      callbacks.onFlash(t('agents.modals.inboundEditor.issueCertDomainRequired'), true);
      return;
    }
    issuingCert.value = true;
    try {
      const res = await issueAgentWorkerCert<{ success: boolean; error?: string }>(form.workerId, {
        domain: targetDomain,
        keyType: issueCertKeyType.value,
        email: issueCertEmail.value.trim() || undefined,
      });
      if (!res.success) {
        callbacks.onFlash(res.error || t('agents.modals.inboundEditor.issueCertFailed'), true);
        return;
      }
      form.tlsServerName = targetDomain;
      form.tlsCertMode = 'file';
      form.tlsCertFile = `./certs/${targetDomain.toLowerCase()}/fullchain.pem`;
      form.tlsKeyFile = `./certs/${targetDomain.toLowerCase()}/privkey.pem`;
      const workerName = formWorker.value?.name || form.workerId;
      callbacks.onFlash(t('agents.modals.inboundEditor.issueCertSent', { worker: workerName, domain: targetDomain }));
      clearCertRefreshTimer();
      certRefreshTimer = setTimeout(() => {
        certRefreshTimer = null;
        callbacks.onRefreshWorkers();
      }, 5000);
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      issuingCert.value = false;
    }
  }

  async function generateRealityKeys() {
    generatingKeys.value = true;
    try {
      const res = await generateAgentRealityKeypair<{
        success: boolean;
        privateKey: string;
        publicKey: string;
        shortId: string;
      }>();
      if (res.success) {
        form.realityPrivateKey = res.privateKey;
        form.realityPublicKey = res.publicKey;
        if (!form.realityShortIds.trim() && res.shortId) {
          form.realityShortIds = res.shortId;
        }
        callbacks.onFlash(t('agents.modals.inboundEditor.realityKeysGenerated'));
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      generatingKeys.value = false;
    }
  }

  async function generateRandomShortId() {
    try {
      const res = await fetchAgentXrayUuid<{ success: boolean; shortId: string }>();
      if (res.success && res.shortId) {
        form.realityShortIds = res.shortId;
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    }
  }

  async function generateWireguardKeys() {
    generatingWgKeys.value = true;
    try {
      const res = await generateAgentWireguardKeypair<{ success: boolean; privateKey: string; publicKey: string }>();
      if (res.success) {
        form.wgSecretKey = res.privateKey;
        form.wgPublicKey = res.publicKey;
        callbacks.onFlash(t('agents.modals.inboundEditor.wgKeysGenerated'));
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      generatingWgKeys.value = false;
    }
  }

  async function generateVlessEncryptionKeys(auth: 'x25519' | 'mlkem768' = 'x25519') {
    generatingVlessEnc.value = true;
    try {
      const res = await generateAgentVlessEncryptionKeypair<{
        success: boolean;
        auth?: string;
        decryption: string;
        encryption: string;
      }>(auth);
      if (res.success && res.decryption && res.encryption) {
        form.decryption = res.decryption;
        form.encryption = res.encryption;
        callbacks.onFlash(t('agents.modals.inboundEditor.vlessEncKeysGenerated'));
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      generatingVlessEnc.value = false;
    }
  }

  async function addWireguardPeer() {
    const nextIndex = form.wgPeers.length + 2;
    try {
      const res = await generateAgentWireguardKeypair<{ success: boolean; privateKey: string; publicKey: string }>();
      if (res.success) {
        form.wgPeers = [
          ...form.wgPeers,
          {
            privateKey: res.privateKey,
            publicKey: res.publicKey,
            allowedIPs: [`10.0.0.${nextIndex}/32`],
            keepAlive: 25,
          },
        ];
        return;
      }
    } catch {
      // fallback to blank peer entry
    }
    form.wgPeers = [...form.wgPeers, { publicKey: '', allowedIPs: [`10.0.0.${nextIndex}/32`], keepAlive: 25 }];
  }

  async function scanSingleRealityTarget() {
    const target = form.realityDest.trim();
    if (!target) {
      callbacks.onFlash(t('agents.modals.inboundEditor.realityDestRequired'), true);
      return;
    }
    scanningReality.value = true;
    try {
      const snis = splitCommaList(form.realityServerNames);
      const res = await scanAgentRealityTargets<{
        success: boolean;
        result?: RealityScanResult;
        error?: string;
      }>({
        mode: 'single',
        target,
        sni: snis[0] || '',
        xver: Number(form.realityXver) || 0,
      });
      if (res.success && res.result) {
        realityScanResult.value = res.result;
      } else {
        callbacks.onFlash(res.error || t('agents.modals.inboundEditor.realityScanFailed'), true);
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      scanningReality.value = false;
    }
  }

  function applyPickedRealityTarget(result: RealityScanResult) {
    form.realityDest = result.target;
    if (result.serverNames && result.serverNames.length > 0) {
      form.realityServerNames = result.serverNames.slice(0, 3).join(',');
    } else if (result.host) {
      form.realityServerNames = result.host;
    }
    realityScanResult.value = result;
    callbacks.onFlash(
      t('agents.modals.inboundEditor.realityTargetPicked', {
        target: result.target,
        latency: result.latencyMs,
      }),
    );
  }

  async function applyInboundPreset(presetId: string) {
    const preset = coreCatalog.value.presets.find((p) => p.id === presetId);
    if (!preset) return;

    const isEdit = Boolean(props.editingInbound);
    runWhileHydrating(() => {
      form.core = normalizeCoreId(preset.core);
      form.protocol = preset.protocol as ProtocolName;
      form.network = (preset.network || 'tcp') as typeof form.network;
      form.security = (preset.security || 'none') as typeof form.security;
      if (!isEdit && preset.defaultPort > 0) {
        form.port = preset.defaultPort;
      }
      if (preset.defaults) {
        for (const [key, val] of Object.entries(preset.defaults)) {
          if (key in form) {
            if (key === 'tlsAllowInsecure' && preset.certMode === 'selfsigned' && form.tlsCertFile.trim()) {
              continue;
            }
            if (key === 'tlsServerName' && form.tlsServerName.trim()) {
              continue;
            }
            (form as Record<string, unknown>)[key] = val;
          }
        }
      }
    });

    if (preset.security === 'reality' && (!form.realityPrivateKey.trim() || !form.realityPublicKey.trim())) {
      await generateRealityKeys();
    }
    if (
      preset.network === 'xdrive' &&
      (!form.decryption.trim() ||
        form.decryption.trim().toLowerCase() === 'none' ||
        !form.encryption.trim() ||
        form.encryption.trim().toLowerCase() === 'none')
    ) {
      await generateVlessEncryptionKeys();
    }

    const flashKey = PRESET_FLASH_KEY_MAP[preset.id];
    if (flashKey) {
      callbacks.onFlash(t(flashKey));
    } else {
      callbacks.onFlash(t('agents.modals.inboundEditor.presetAppliedGeneric', { label: preset.label }));
    }
  }

  function handlePresetChange(value: string) {
    if (!value) return;
    void applyInboundPreset(value);
    selectedPreset.value = '';
  }

  function buildPayload(): Record<string, unknown> {
    return buildInboundPayload(form, currentCap.value);
  }

  const previewPayloadJson = computed(() => JSON.stringify(buildPayload(), null, 2));

  async function submitInbound() {
    if (!form.workerId) {
      callbacks.onFlash(t('agents.modals.inboundEditor.workerAgentRequired'), true);
      return;
    }
    if (form.rawStreamPatchText.trim()) {
      try {
        const parsed = JSON.parse(form.rawStreamPatchText.trim());
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          callbacks.onFlash(t('agents.modals.inboundEditor.rawStreamPatchInvalid'), true);
          return;
        }
      } catch {
        callbacks.onFlash(t('agents.modals.inboundEditor.rawStreamPatchInvalid'), true);
        return;
      }
    }
    savingInbound.value = true;
    try {
      const payload = buildPayload();
      const editId = props.editingInbound?.id;
      const res = await saveAgentInbound<{
        success: boolean;
        inbound?: InboundSpec;
        relay?: { targetWorkerName?: string; outboundTag?: string };
        error?: string;
      }>(editId, payload);

      if (res.success) {
        const relayMsg = res.relay
          ? t('agents.modals.inboundEditor.savedRelaySuffix', {
              target: res.relay.targetWorkerName || form.relayTargetWorkerId,
              tag: res.relay.outboundTag || '',
            })
          : '';
        const msg = t('agents.modals.inboundEditor.savedMessage', {
          verb: editId
            ? t('agents.modals.inboundEditor.savedUpdatedVerb')
            : t('agents.modals.inboundEditor.savedCreatedVerb'),
          relay: relayMsg,
        });
        callbacks.onClose();
        callbacks.onSaved(res.inbound?.id, msg);
      } else {
        callbacks.onFlash(res.error || t('agents.modals.inboundEditor.saveFailed'), true);
      }
    } catch (err) {
      callbacks.onFlash(err instanceof Error ? err.message : String(err), true);
    } finally {
      savingInbound.value = false;
    }
  }

  return {
    activeModalTab,
    selectedPreset,
    savingInbound,
    generatingKeys,
    generatingWgKeys,
    generatingVlessEnc,
    selectedTlsCertDomain,
    issueCertDomain,
    issueCertEmail,
    issueCertKeyType,
    issuingCert,
    showScannerModal,
    scanningReality,
    realityScanResult,
    showJsonPreview,
    form,
    masterCerts,
    availableCores,
    currentCoreDesc,
    availableProtocols,
    currentCap,
    currentTransportDesc,
    transportSchemaValues,
    allowedNetworkOptions,
    allowedSecurityOptions,
    presetOptions,
    modalTabs,
    workerOptions,
    formWorker,
    workerCoreStatusMap,
    formWorkerCertOptions,
    relayTargetOptions,
    previewPayloadJson,
    selectCore,
    selectProtocol,
    updateProtocolSchemaField,
    updateTransportSchemaField,
    toggleSniffDest,
    handleTlsCertSelect,
    issueWorkerCert,
    generateRealityKeys,
    generateRandomShortId,
    generateWireguardKeys,
    generateVlessEncryptionKeys,
    addWireguardPeer,
    scanSingleRealityTarget,
    applyPickedRealityTarget,
    handlePresetChange,
    submitInbound,
  };
}
