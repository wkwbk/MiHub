import { AGENT_PATHS, API_ENDPOINTS } from '@/constants/api-endpoints.js';
import { notifyAppDataStale } from '@/utils/data-stale-bus.js';
import { request } from './http.js';

async function withNodeSyncNotify<T>(promise: Promise<T>): Promise<T> {
  const res = await promise;
  if (res && typeof res === 'object') {
    const payload = res as {
      syncedCount?: unknown;
      removedCount?: unknown;
      removedNodesCount?: unknown;
      syncedToMiHub?: unknown;
    };
    const synced = Number(payload.syncedCount) > 0;
    const removed = Number(payload.removedCount) > 0 || Number(payload.removedNodesCount) > 0;
    if (synced || removed || payload.syncedToMiHub === true) {
      notifyAppDataStale();
    }
  }
  return res;
}

function getWithOptionalSignal<T>(url: string, signal?: AbortSignal): Promise<T> {
  return signal ? request<T>(url, { signal }) : request<T>(url);
}

function postJSON<T>(url: string, payload?: unknown): Promise<T> {
  const req =
    payload === undefined
      ? request<T>(url, { method: 'POST' })
      : request<T>(url, {
          method: 'POST',
          body: JSON.stringify(payload),
        });
  return withNodeSyncNotify(req);
}

function putJSON<T>(url: string, payload: unknown): Promise<T> {
  return withNodeSyncNotify(
    request<T>(url, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  );
}

function saveResource<T>(createUrl: string, updateUrl: string | null, payload: unknown): Promise<T> {
  if (updateUrl) {
    return putJSON<T>(updateUrl, payload);
  }
  return postJSON<T>(createUrl, payload);
}

// Config & Health
export function fetchAgentConfig<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_CONFIG);
}

export function fetchAgentHealth<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_HEALTH);
}

export function fetchAgentCoreCapabilities<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_CORES_CAPABILITIES, signal);
}

// Workers
export function fetchAgentWorkers<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_WORKERS, signal);
}

export function createAgentDialWorker<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_WORKERS, payload);
}

export function updateAgentWorker<T = unknown>(id: string, payload: unknown): Promise<T> {
  return putJSON<T>(AGENT_PATHS.worker(id), payload);
}

export function saveAgentWorkerGroups<T = unknown>(payload: {
  groups: string[];
  assignments?: Record<string, string>;
}): Promise<T> {
  return putJSON<T>(API_ENDPOINTS.AGENT_WORKER_GROUPS, payload);
}

export function reconnectAgentWorker<T = unknown>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerReconnect(id));
}

export function updateAgentWorkerDdns<T = unknown>(id: string, payload: unknown): Promise<T> {
  return putJSON<T>(AGENT_PATHS.workerDdns(id), payload);
}

export function syncAgentWorkerDdns<T = unknown>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerDdnsSync(id));
}

export function deleteAgentWorker<T = unknown>(id: string, options?: { revoke?: boolean }): Promise<T> {
  const base = AGENT_PATHS.worker(id);
  const url = options?.revoke ? `${base}?revoke=1` : base;
  return withNodeSyncNotify(request<T>(url, { method: 'DELETE' }));
}

export function sendAgentWorkerCommand<T = unknown>(id: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerCommand(id), payload);
}

export function fetchAgentWorkerLogs<T = unknown>(id: string, options?: { refresh?: boolean }): Promise<T> {
  const base = AGENT_PATHS.workerLogs(id);
  return request<T>(options?.refresh ? `${base}?refresh=1` : base);
}

export function fetchAgentWorkerOutbounds<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.workerOutbounds(id));
}

export function updateAgentWorkerOutbound<T = unknown>(
  workerId: string,
  outboundId: string,
  payload: unknown,
): Promise<T> {
  return putJSON<T>(AGENT_PATHS.workerOutbound(workerId, outboundId), payload);
}

export function fetchAgentWorkerNetdiag<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.workerNetdiag(id));
}

export function fetchAgentWorkerMetricsHistory<T = unknown>(
  id: string,
  window: '2m' | '15m' | '1h' = '2m',
  signal?: AbortSignal,
): Promise<T> {
  return getWithOptionalSignal<T>(
    `${AGENT_PATHS.workerMetricsHistory(id)}?window=${encodeURIComponent(window)}`,
    signal,
  );
}

export function fetchAgentWorkerConfigPreview<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.workerConfigPreview(id));
}

export function issueAgentWorkerCert<T = unknown>(id: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerCertsIssue(id), payload);
}

// Inbounds
export function fetchAgentInbounds<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_INBOUNDS, signal);
}

export function saveAgentInbound<T = unknown>(editId: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_INBOUNDS, editId ? AGENT_PATHS.inbound(editId) : null, payload);
}

export function toggleAgentInbound<T = unknown>(id: string, enabled: boolean): Promise<T> {
  return postJSON<T>(AGENT_PATHS.inboundToggle(id), { enabled });
}

export function resetAgentInboundTraffic<T = unknown>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.inboundResetTraffic(id), {});
}

export function deleteAgentInbound<T = unknown>(id: string): Promise<T> {
  return withNodeSyncNotify(request<T>(AGENT_PATHS.inbound(id), { method: 'DELETE' }));
}

export function batchAgentInbounds<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_INBOUNDS_BATCH, payload);
}

export function deployAgentInboundTemplate<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_INBOUNDS_DEPLOY_TEMPLATE, payload);
}

// Users
export function fetchAgentUsers<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_USERS, signal);
}

export function saveAgentUser<T = unknown>(editId: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_USERS, editId ? AGENT_PATHS.user(editId) : null, payload);
}

export function toggleAgentUser<T = unknown>(id: string, enabled: boolean): Promise<T> {
  return postJSON<T>(AGENT_PATHS.userToggle(id), { enabled });
}

export function resetAgentUserTraffic<T = unknown>(id: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.userResetTraffic(id), payload);
}

export function kickAgentUser<T = unknown>(id: string, payload: { disable?: boolean } = {}): Promise<T> {
  return postJSON<T>(AGENT_PATHS.userKick(id), payload);
}

export function deleteAgentUser<T = unknown>(id: string): Promise<T> {
  return withNodeSyncNotify(request<T>(AGENT_PATHS.user(id), { method: 'DELETE' }));
}

export function batchAgentUsers<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_USERS_BATCH, payload);
}

// Host Overrides
export function fetchAgentHosts<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_HOSTS, signal);
}

export function saveAgentHost<T = unknown>(editId: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_HOSTS, editId ? AGENT_PATHS.host(editId) : null, payload);
}

export function toggleAgentHost<T = unknown>(id: string, enabled: boolean): Promise<T> {
  return postJSON<T>(AGENT_PATHS.hostToggle(id), { enabled });
}

export function deleteAgentHost<T = unknown>(id: string): Promise<T> {
  return withNodeSyncNotify(request<T>(AGENT_PATHS.host(id), { method: 'DELETE' }));
}

// Global Outbounds
export function fetchAgentOutbounds<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_OUTBOUNDS, signal);
}

export function saveAgentOutbound<T = unknown>(editId: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_OUTBOUNDS, editId ? AGENT_PATHS.outbound(editId) : null, payload);
}

export function toggleAgentOutbound<T = unknown>(id: string, enabled: boolean): Promise<T> {
  return postJSON<T>(AGENT_PATHS.outboundToggle(id), { enabled });
}

export function deleteAgentOutbound<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.outbound(id), { method: 'DELETE' });
}

export function testAgentOutbounds<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_OUTBOUNDS_TEST, payload);
}

// Routing Profiles & Test
export function fetchAgentRoutingProfiles<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_ROUTING_PROFILES, signal);
}

export function saveAgentRoutingProfile<T = unknown>(editId: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(
    API_ENDPOINTS.AGENT_ROUTING_PROFILES,
    editId ? AGENT_PATHS.routingProfile(editId) : null,
    payload,
  );
}

export function toggleAgentRoutingProfile<T = unknown>(id: string, enabled: boolean): Promise<T> {
  return postJSON<T>(AGENT_PATHS.routingProfileToggle(id), { enabled });
}

export function deleteAgentRoutingProfile<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.routingProfile(id), { method: 'DELETE' });
}

export function testAgentRouting<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_ROUTING_TEST, payload);
}

// Balancers & Observatory
export function fetchAgentBalancers<T = unknown>(signal?: AbortSignal): Promise<T> {
  return getWithOptionalSignal<T>(API_ENDPOINTS.AGENT_BALANCERS, signal);
}

export function saveAgentBalancer<T = unknown>(editId: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_BALANCERS, editId ? AGENT_PATHS.balancer(editId) : null, payload);
}

export function toggleAgentBalancer<T = unknown>(id: string, enabled: boolean): Promise<T> {
  return postJSON<T>(AGENT_PATHS.balancerToggle(id), { enabled });
}

export function deleteAgentBalancer<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.balancer(id), { method: 'DELETE' });
}

export function fetchAgentObservatory<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_OBSERVATORY);
}

export function saveAgentObservatory<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_OBSERVATORY, payload);
}

// Cloudflare & Managed Certs
function withProviderQuery(path: string, providerId?: string): string {
  const pid = providerId?.trim();
  if (!pid) return path;
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}providerId=${encodeURIComponent(pid)}`;
}

export function fetchAgentDnsProviders<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_DNS_PROVIDERS);
}

export function saveAgentDnsProvider<T = unknown>(id: string | undefined | null, payload: unknown): Promise<T> {
  return saveResource<T>(API_ENDPOINTS.AGENT_DNS_PROVIDERS, id ? AGENT_PATHS.dnsProvider(id) : null, payload);
}

export function deleteAgentDnsProvider<T = unknown>(id: string): Promise<T> {
  return request<T>(AGENT_PATHS.dnsProvider(id), { method: 'DELETE' });
}

export function testAgentDnsProvider<T = unknown>(id: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.dnsProviderTest(id), {});
}

export function fetchAgentCloudflareConfig<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_CLOUDFLARE_CONFIG);
}

export function fetchAgentCloudflareZones<T = unknown>(providerId?: string): Promise<T> {
  return request<T>(withProviderQuery(API_ENDPOINTS.AGENT_CLOUDFLARE_ZONES, providerId));
}

export function fetchAgentCloudflareDns<T = unknown>(zoneId: string, providerId?: string): Promise<T> {
  return request<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDns(zoneId), providerId));
}

export function saveAgentCloudflareDns<T = unknown>(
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

export function deleteAgentCloudflareDns<T = unknown>(
  zoneId: string,
  recordId: string,
  providerId?: string,
): Promise<T> {
  return request<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsRecord(zoneId, recordId), providerId), {
    method: 'DELETE',
  });
}

export function batchAgentCloudflareDns<T = unknown>(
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

export function upsertAgentCloudflareDns<T = unknown>(
  zoneId: string,
  payload: CloudflareUpsertDnsPayload,
  providerId?: string,
): Promise<T> {
  return postJSON<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsUpsert(zoneId), providerId), payload);
}

export interface CloudflareImportDnsPayload {
  content: string;
  filename?: string;
  proxied?: boolean;
}

export function exportAgentCloudflareDns<T = unknown>(zoneId: string, providerId?: string): Promise<T> {
  return request<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsExport(zoneId), providerId));
}

export function importAgentCloudflareDns<T = unknown>(
  zoneId: string,
  payload: CloudflareImportDnsPayload,
  providerId?: string,
): Promise<T> {
  return postJSON<T>(withProviderQuery(AGENT_PATHS.cloudflareZoneDnsImport(zoneId), providerId), payload);
}

export function fetchAgentCerts<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_CERTS);
}

export function issueAgentCert<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_CERTS, payload);
}

export function uploadAgentCert<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_CERTS_UPLOAD, payload);
}

export function pushAgentCert<T = unknown>(domain: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.certPush(domain), payload);
}

export function renewAgentCert<T = unknown>(domain: string): Promise<T> {
  return postJSON<T>(AGENT_PATHS.certRenew(domain), {});
}

export function patchAgentCert<T = unknown>(
  domain: string,
  payload: { autoRenew?: boolean; autoSyncNewWorkers?: boolean },
): Promise<T> {
  return request<T>(AGENT_PATHS.cert(domain), {
    method: 'PATCH',
    body: JSON.stringify(payload),
  });
}

export function deleteAgentCert<T = unknown>(domain: string): Promise<T> {
  return request<T>(AGENT_PATHS.cert(domain), { method: 'DELETE' });
}

export function issueWorkerCert<T = unknown>(workerId: string, payload: unknown): Promise<T> {
  return postJSON<T>(AGENT_PATHS.workerCertsIssue(workerId), payload);
}

// Probe & Xray Tools
export function probeAgentTargets<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_PROBE, payload);
}

export function fetchProbeCores<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_PROBE_CORES);
}

export function fetchProbeCoreReleases<T = unknown>(
  engine: string,
  opts?: { prerelease?: boolean; refresh?: boolean },
): Promise<T> {
  const params = new URLSearchParams({ engine });
  if (opts?.prerelease) params.set('prerelease', 'true');
  if (opts?.refresh) params.set('refresh', 'true');
  return request<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/releases?${params.toString()}`);
}

export function installProbeCore<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/install`, payload);
}

export function activateProbeCore<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/activate`, payload);
}

export function uninstallProbeCore<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(`${API_ENDPOINTS.AGENT_PROBE_CORES}/uninstall`, payload);
}

export function fetchAgentXrayUuid<T = unknown>(): Promise<T> {
  return request<T>(API_ENDPOINTS.AGENT_XRAY_UUID);
}

export function generateAgentRealityKeypair<T = unknown>(): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_XRAY_REALITY_KEYPAIR);
}

export function scanAgentRealityTargets<T = unknown>(payload: unknown): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_XRAY_REALITY_SCAN, payload);
}

export function generateAgentWireguardKeypair<T = unknown>(): Promise<T> {
  return postJSON<T>(API_ENDPOINTS.AGENT_XRAY_WIREGUARD_KEYPAIR);
}

export function generateAgentVlessEncryptionKeypair<T = unknown>(auth?: 'x25519' | 'mlkem768'): Promise<T> {
  const qs = auth ? `?auth=${encodeURIComponent(auth)}` : '';
  return postJSON<T>(`${API_ENDPOINTS.AGENT_XRAY_VLESS_ENCRYPTION_KEYPAIR}${qs}`);
}
