import { AGENT_PATHS, API_ENDPOINTS } from '@/constants/api-endpoints.js';
import type {
  AgentConfig,
  BalancerSpec,
  CloudflareDnsRecord,
  CloudflareZone,
  ConfigPreviewData,
  CoreCatalogResponse,
  DnsProviderInfo,
  GlobalOutboundSpec,
  HealthInfo,
  HostOverrideSpec,
  InboundSpec,
  ManagedCertInfo,
  MetricsSample,
  NetDiagHistoryPoint,
  NetDiagReport,
  ObservatoryConfig,
  OutboundSpec,
  OutboundTestResult,
  ProbeCoreRelease,
  ProbeCoresStatus,
  ProbeResult,
  RealityScanResult,
  RouteTestRequest,
  RouteTestResponse,
  RoutingProfileSpec,
  UserSpec,
  WorkerDDNSConfig,
  WorkerInfo,
  WorkerLogsMeta,
} from '@/components/agents/types.js';
import { request } from './http.js';

export interface AgentSuccessResponse {
  success: boolean;
  error?: string;
  message?: string;
}

function getWithOptionalSignal<T>(url: string, signal?: AbortSignal): Promise<T> {
  return signal ? request<T>(url, { signal }) : request<T>(url);
}

function postJSON<T>(url: string, payload?: unknown): Promise<T> {
  return payload === undefined
    ? request<T>(url, { method: 'POST' })
    : request<T>(url, {
        method: 'POST',
        body: JSON.stringify(payload),
      });
}

function putJSON<T>(url: string, payload: unknown): Promise<T> {
  return request<T>(url, {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
}

function saveResource<T>(createUrl: string, updateUrl: string | null, payload: unknown): Promise<T> {
  if (updateUrl) {
    return putJSON<T>(updateUrl, payload);
  }
  return postJSON<T>(createUrl, payload);
}

// Config & Health
export function fetchAgentConfig<T = AgentConfig>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_CONFIG);
}

export function fetchAgentHealth<T = HealthInfo>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_HEALTH);
}

export function fetchAgentCoreCapabilities<T = CoreCatalogResponse>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_CORES_CAPABILITIES, signal);
}

// Workers
export function fetchAgentWorkers<T = AgentSuccessResponse & { workers?: WorkerInfo[]; tags?: string[] }>(
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_WORKERS, signal);
}

export function createAgentDialWorker<T = AgentSuccessResponse & { worker?: WorkerInfo }>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_WORKERS, payload);
}

export function updateAgentWorker<T = AgentSuccessResponse & { worker?: WorkerInfo }>(
  id: string,
  payload: unknown,
): Promise<T> {
  return putJSON<T>(AGENT_PATHS.worker(id), payload);
}

export function saveAgentWorkerTags<T = AgentSuccessResponse & { tags?: string[]; workers?: WorkerInfo[] }>(payload: {
  tags: string[];
  assignments?: Record<string, string[]>;
}): Promise<T> {
  return putJSON<T>(API_ENDPOINTS.AGENT_WORKER_TAGS, payload);
}

export function reconnectAgentWorker<T = AgentSuccessResponse>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerReconnect(id));
}

export function updateAgentWorkerDdns<T = AgentSuccessResponse & { ddns?: WorkerDDNSConfig }>(
  id: string,
  payload: WorkerDDNSConfig,
): Promise<T> {
  return putJSON<T>(AGENT_PATHS.workerDdns(id), payload);
}

export function syncAgentWorkerDdns<T = AgentSuccessResponse & { ddns?: WorkerDDNSConfig }>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerDdnsSync(id));
}

export function deleteAgentWorker<
  T = AgentSuccessResponse & {
    workerId?: string;
    workerName?: string;
    revoked?: boolean;
    deletedInboundIds?: string[];
    deletedInboundsCount?: number;
  },
>(id: string, options?: { revoke?: boolean }): Promise<T> {
  const base = AGENT_PATHS.worker(id);
  const url = options?.revoke ? `${base}?revoke=1` : base;
  return request<T>(url, { method: 'DELETE' });
}

export function sendAgentWorkerCommand<T = AgentSuccessResponse>(id: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerCommand(id), payload);
}

export function fetchAgentWorkerLogs<
  T = AgentSuccessResponse &
    WorkerLogsMeta & {
      workerId?: string;
      lines?: string[];
      lineCount?: number;
      onDemandRequested?: boolean;
    },
>(id: string, options?: { refresh?: boolean }): Promise<T> {
  const base = AGENT_PATHS.workerLogs(id);
  return request<T>(options?.refresh ? `${base}?refresh=1` : base);
}

export function fetchAgentWorkerOutbounds<
  T = AgentSuccessResponse & { outbounds?: OutboundSpec[]; configVersion?: number },
>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.workerOutbounds(id));
}

export function updateAgentWorkerOutbound<
  T = AgentSuccessResponse & { outbounds?: OutboundSpec[]; configVersion?: number },
>(workerId: string, outboundId: string, payload: unknown): Promise<T> {
  return putJSON<T>(AGENT_PATHS.workerOutbound(workerId, outboundId), payload);
}

export function fetchAgentWorkerNetdiag<
  T = AgentSuccessResponse & { workerId?: string; netDiag?: NetDiagReport | null; history?: NetDiagHistoryPoint[] },
>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.workerNetdiag(id));
}

export function fetchAgentWorkerMetricsHistory<T = AgentSuccessResponse & { samples?: MetricsSample[] }>(
  id: string,
  window: '2m' | '15m' | '1h' = '2m',
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(
    `${AGENT_PATHS.workerMetricsHistory(id)}?window=${encodeURIComponent(window)}`,
    signal,
  );
}

export function fetchAgentWorkerConfigPreview<T = AgentSuccessResponse & ConfigPreviewData>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.workerConfigPreview(id));
}

export function issueAgentWorkerCert<T = AgentSuccessResponse & { command?: unknown; queuedCount?: number }>(
  id: string,
  payload: unknown,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerCertsIssue(id), payload);
}

// Inbounds
export function fetchAgentInbounds<T = AgentSuccessResponse & { inbounds?: InboundSpec[] }>(
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_INBOUNDS, signal);
}

export function saveAgentInbound<T = AgentSuccessResponse & { inbound?: InboundSpec }>(
  editId: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_INBOUNDS, editId ? AGENT_PATHS.inbound(editId) : null, payload);
}

export function toggleAgentInbound<T = AgentSuccessResponse & { inbound?: InboundSpec }>(
  id: string,
  enabled: boolean,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.inboundToggle(id), { enabled });
}

export function resetAgentInboundTraffic<T = AgentSuccessResponse>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.inboundResetTraffic(id), {});
}

export function deleteAgentInbound<T = AgentSuccessResponse>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.inbound(id), { method: 'DELETE' });
}

export function batchAgentInbounds<
  T = AgentSuccessResponse & { action?: string; updatedInbounds?: InboundSpec[]; deletedIds?: string[]; errors?: string[] },
>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_INBOUNDS_BATCH, payload);
}

export function deployAgentInboundTemplate<
  T = AgentSuccessResponse & { createdInbounds?: InboundSpec[]; skipped?: string[] },
>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_INBOUNDS_DEPLOY_TEMPLATE, payload);
}

// Users
export function fetchAgentUsers<T = AgentSuccessResponse & { users?: UserSpec[] }>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_USERS, signal);
}

export function saveAgentUser<T = AgentSuccessResponse & { user?: UserSpec }>(
  editId: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_USERS, editId ? AGENT_PATHS.user(editId) : null, payload);
}

export function toggleAgentUser<T = AgentSuccessResponse & { user?: UserSpec }>(
  id: string,
  enabled: boolean,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.userToggle(id), { enabled });
}

export function resetAgentUserTraffic<T = AgentSuccessResponse>(id: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.userResetTraffic(id), payload);
}

export function kickAgentUser<T = AgentSuccessResponse>(id: string, payload: { disable?: boolean } = {}): Promise<T> {
  return postJSON<T>(AGENT_PATHS.userKick(id), payload);
}

export function deleteAgentUser<T = AgentSuccessResponse>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.user(id), { method: 'DELETE' });
}

export function batchAgentUsers<
  T = AgentSuccessResponse & {
    action?: string;
    updatedUsers?: UserSpec[];
    deletedIds?: string[];
    affectedInbounds?: number;
  },
>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_USERS_BATCH, payload);
}

// Host Overrides
export function fetchAgentHosts<T = AgentSuccessResponse & { hosts?: HostOverrideSpec[] }>(
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_HOSTS, signal);
}

export function saveAgentHost<T = AgentSuccessResponse & { host?: HostOverrideSpec }>(
  editId: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_HOSTS, editId ? AGENT_PATHS.host(editId) : null, payload);
}

export function toggleAgentHost<T = AgentSuccessResponse & { host?: HostOverrideSpec }>(
  id: string,
  enabled: boolean,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.hostToggle(id), { enabled });
}

export function deleteAgentHost<T = AgentSuccessResponse>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.host(id), { method: 'DELETE' });
}

// Global Outbounds
export function fetchAgentOutbounds<T = AgentSuccessResponse & { outbounds?: GlobalOutboundSpec[] }>(
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_OUTBOUNDS, signal);
}

export function saveAgentOutbound<T = AgentSuccessResponse & { outbound?: GlobalOutboundSpec }>(
  editId: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_OUTBOUNDS, editId ? AGENT_PATHS.outbound(editId) : null, payload);
}

export function toggleAgentOutbound<T = AgentSuccessResponse & { outbound?: GlobalOutboundSpec }>(
  id: string,
  enabled: boolean,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.outboundToggle(id), { enabled });
}

export function deleteAgentOutbound<T = AgentSuccessResponse>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.outbound(id), { method: 'DELETE' });
}

export function testAgentOutbounds<T = AgentSuccessResponse & { results?: OutboundTestResult[] }>(
  payload: unknown,
): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_OUTBOUNDS_TEST, payload);
}

// Routing Profiles & Test
export function fetchAgentRoutingProfiles<T = AgentSuccessResponse & { profiles?: RoutingProfileSpec[] }>(
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_ROUTING_PROFILES, signal);
}

export function saveAgentRoutingProfile<T = AgentSuccessResponse & { profile?: RoutingProfileSpec }>(
  editId: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(
    API_ENDPOINTS.AGENT_ROUTING_PROFILES,
    editId ? AGENT_PATHS.routingProfile(editId) : null,
    payload,
  );
}

export function toggleAgentRoutingProfile<T = AgentSuccessResponse & { profile?: RoutingProfileSpec }>(
  id: string,
  enabled: boolean,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.routingProfileToggle(id), { enabled });
}

export function deleteAgentRoutingProfile<T = AgentSuccessResponse>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.routingProfile(id), { method: 'DELETE' });
}

export function testAgentRouting<T = AgentSuccessResponse & RouteTestResponse>(payload: RouteTestRequest): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_ROUTING_TEST, payload);
}

// Balancers & Observatory
export function fetchAgentBalancers<T = AgentSuccessResponse & { balancers?: BalancerSpec[] }>(
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_BALANCERS, signal);
}

export function saveAgentBalancer<T = AgentSuccessResponse & { balancer?: BalancerSpec }>(
  editId: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_BALANCERS, editId ? AGENT_PATHS.balancer(editId) : null, payload);
}

export function toggleAgentBalancer<T = AgentSuccessResponse & { balancer?: BalancerSpec }>(
  id: string,
  enabled: boolean,
): Promise<T> {
  return postJSON<T>(AGENT_PATHS.balancerToggle(id), { enabled });
}

export function deleteAgentBalancer<T = AgentSuccessResponse>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.balancer(id), { method: 'DELETE' });
}

export function fetchAgentObservatory<T = AgentSuccessResponse & { observatory?: ObservatoryConfig }>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_OBSERVATORY);
}

export function saveAgentObservatory<T = AgentSuccessResponse & { observatory?: ObservatoryConfig }>(
  payload: ObservatoryConfig,
): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_OBSERVATORY, payload);
}

// Cloudflare & Managed Certs
function withProviderQuery(path: string, providerId?: string): string {
  const pid = providerId?.trim();
  if (!pid) return path;
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}providerId=${encodeURIComponent(pid)}`;
}

export function fetchAgentDnsProviders<T = AgentSuccessResponse & { providers?: DnsProviderInfo[] }>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_DNS_PROVIDERS);
}

export function saveAgentDnsProvider<T = AgentSuccessResponse & { provider?: DnsProviderInfo }>(
  id: string | undefined | null,
  payload: unknown,
): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_DNS_PROVIDERS, id ? AGENT_PATHS.dnsProvider(id) : null, payload);
}

export function deleteAgentDnsProvider<
  T = AgentSuccessResponse & { id?: string; detachedCerts?: number; detachedDdnsWorkers?: number },
>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.dnsProvider(id), { method: 'DELETE' });
}

export function testAgentDnsProvider<
  T = AgentSuccessResponse & {
    id?: string;
    name?: string;
    type?: string;
    status?: string;
    zoneCount?: number;
    zones?: string[];
  },
>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.dnsProviderTest(id), {});
}

export function fetchAgentCloudflareZones<
  T = AgentSuccessResponse & { providerType?: string; zones?: CloudflareZone[] },
>(providerId?: string): Promise<T> {
  return request<T>(withProviderQuery(API_ENDPOINTS.AGENT_DNS_ZONES, providerId));
}

export function fetchAgentCloudflareDns<
  T = AgentSuccessResponse & { providerType?: string; records?: CloudflareDnsRecord[] },
>(zoneId: string, providerId?: string): Promise<T> {
  return request<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDns(zoneId), providerId));
}

export function saveAgentCloudflareDns<T = AgentSuccessResponse & { record?: CloudflareDnsRecord }>(
  zoneId: string,
  recordId: string | undefined | null,
  payload: unknown,
  providerId?: string,
): Promise<T> {
  return saveResource<T>(
    withProviderQuery(AGENT_PATHS.cloudflareZoneDns(zoneId), providerId),
    recordId ? withProviderQuery(AGENT_PATHS.cloudflareZoneDnsRecord(zoneId, recordId), providerId) : null,
    payload,
  );
}

export type CloudflareBatchDnsAction = 'delete' | 'proxy_on' | 'proxy_off' | 'set_ttl';

export interface CloudflareBatchDnsPayload {
  action: CloudflareBatchDnsAction;
  ids: string[];
  ttl?: number;
}

export function deleteAgentCloudflareDns<T = AgentSuccessResponse>(
  zoneId: string,
  recordId: string,
  providerId?: string,
): Promise<T> {
  return request<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsRecord(zoneId, recordId), providerId), {
    method: 'DELETE',
  });
}

export function batchAgentCloudflareDns<T = AgentSuccessResponse & { processed?: number }>(
  zoneId: string,
  payload: CloudflareBatchDnsPayload,
  providerId?: string,
): Promise<T> {
  return postJSON<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsBatch(zoneId), providerId), payload);
}

export interface CloudflareUpsertDnsPayload {
  type: string;
  name: string;
  content: string;
  ttl?: number;
  proxied?: boolean;
  comment?: string;
  workerId?: string;
  syncWorkerPublicHost?: boolean;
  enableDdns?: boolean;
}

export function upsertAgentCloudflareDns<
  T = AgentSuccessResponse & {
    action?: string;
    record?: CloudflareDnsRecord;
    workerUpdated?: boolean;
    publicHost?: string;
  },
>(zoneId: string, payload: CloudflareUpsertDnsPayload, providerId?: string): Promise<T> {
  return postJSON<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsUpsert(zoneId), providerId), payload);
}

export interface CloudflareImportDnsPayload {
  content: string;
  filename?: string;
  proxied?: boolean;
}

export function exportAgentCloudflareDns<T = AgentSuccessResponse & { content?: string }>(
  zoneId: string,
  providerId?: string,
): Promise<T> {
  return request<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsExport(zoneId), providerId));
}

export function importAgentCloudflareDns<
  T = AgentSuccessResponse & { recsAdded?: number; totalRecordsParsed?: number },
>(zoneId: string, payload: CloudflareImportDnsPayload, providerId?: string): Promise<T> {
  return postJSON<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsImport(zoneId), providerId), payload);
}

export function fetchAgentCerts<T = AgentSuccessResponse & { certs?: ManagedCertInfo[] }>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_CERTS);
}

export function issueAgentCert<
  T = AgentSuccessResponse & { cert?: ManagedCertInfo; queuedCount?: number; pushError?: string },
>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_CERTS, payload);
}

export function uploadAgentCert<
  T = AgentSuccessResponse & { cert?: ManagedCertInfo; queuedCount?: number; pushError?: string },
>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_CERTS_UPLOAD, payload);
}

export function pushAgentCert<
  T = AgentSuccessResponse & { domain?: string; targetWorkerIds?: string[]; queuedCount?: number },
>(domain: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.certPush(domain), payload);
}

export function renewAgentCert<
  T = AgentSuccessResponse & { cert?: ManagedCertInfo; queuedCount?: number; pushError?: string },
>(domain: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.certRenew(domain), {});
}

export function patchAgentCert<T = AgentSuccessResponse & { cert?: ManagedCertInfo }>(
  domain: string,
  payload: { autoRenew?: boolean; autoSyncNewWorkers?: boolean },
): Promise<T> {
  return request<T>(AGENT_PATHS.cert(domain), {
    method: 'PATCH',
    body: JSON.stringify(payload),
  });
}

export function deleteAgentCert<T = AgentSuccessResponse>(domain: string): Promise<T> {
  return request<T>(AGENT_PATHS.cert(domain), { method: 'DELETE' });
}

// Probe & Xray Tools
export function probeAgentTargets<T = AgentSuccessResponse & { results?: ProbeResult[] }>(
  payload: unknown,
): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_PROBE, payload);
}

export function fetchProbeCores<T = ProbeCoresStatus>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_PROBE_CORES);
}

export function fetchProbeCoreReleases<T = AgentSuccessResponse & { releases?: ProbeCoreRelease[] }>(
  engine: string,
  opts?: { prerelease?: boolean; refresh?: boolean },
): Promise<T> {
  const params = new URLSearchParams({ engine });
  if (opts?.prerelease) params.set('prerelease', 'true');
  if (opts?.refresh) params.set('refresh', 'true');
  return request<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/releases?${params.toString()}`);
}

export function installProbeCore<T = ProbeCoresStatus>(payload: unknown): Promise<T> {
  return postJSON<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/install`, payload);
}

export function activateProbeCore<T = ProbeCoresStatus>(payload: unknown): Promise<T> {
  return postJSON<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/activate`, payload);
}

export function uninstallProbeCore<T = ProbeCoresStatus>(payload: unknown): Promise<T> {
  return postJSON<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/uninstall`, payload);
}

export function fetchAgentXrayUuid<T = AgentSuccessResponse & { uuid?: string; shortId?: string }>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_XRAY_UUID);
}

export function generateAgentRealityKeypair<
  T = AgentSuccessResponse & { privateKey?: string; publicKey?: string; shortId?: string },
>(): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_XRAY_REALITY_KEYPAIR);
}

export function scanAgentRealityTargets<T = AgentSuccessResponse & { results?: RealityScanResult[] }>(
  payload: unknown,
): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_XRAY_REALITY_SCAN, payload);
}

export function generateAgentWireguardKeypair<
  T = AgentSuccessResponse & { privateKey?: string; publicKey?: string },
>(): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_XRAY_WIREGUARD_KEYPAIR);
}

export function generateAgentVlessEncryptionKeypair<
  T = AgentSuccessResponse & { decryption?: string; encryption?: string },
>(auth?: 'x25519' | 'mlkem768'): Promise<T> {
  const qs = auth ? `?auth=${encodeURIComponent(auth)}` : '';
  return postJSON<T>(`${API_ENDPOINTS.AGENT_XRAY_VLESS_ENCRYPTION_KEYPAIR}${qs}`);
}
