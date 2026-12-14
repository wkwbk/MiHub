import { shallowRef } from 'vue';
import { fetchAgentCoreCapabilities } from '@/lib/agent-api.js';
import generatedCatalog from './core-catalog.generated.json';
import type {
  CoreCatalogResponse,
  CoreDescriptor,
  CoreProtocolCapability,
  CoreRuntimeStatus,
  InboundPresetDescriptor,
  TransportDescriptor,
  WorkerInfo,
} from '../../types.js';

// Built-in fallback catalog generated directly from Go's internal/agent/cores registry
// (`go run ./scripts/gen-core-catalog.go`) and verified by Go CI drift-guard tests.
export const BUILTIN_CORE_CATALOG = generatedCatalog as unknown as {
  cores: CoreDescriptor[];
  presets: InboundPresetDescriptor[];
  transports: Record<string, TransportDescriptor>;
};

export const coreCatalog = shallowRef<{
  cores: CoreDescriptor[];
  presets: InboundPresetDescriptor[];
  transports: Record<string, TransportDescriptor>;
}>(BUILTIN_CORE_CATALOG);

let loadPromise: Promise<void> | null = null;

export function ensureCoreCapabilitiesLoaded(force = false): Promise<void> {
  if (loadPromise && !force) {
    return loadPromise;
  }
  const currentPromise = Promise.resolve(fetchAgentCoreCapabilities<CoreCatalogResponse>())
    .then((res) => {
      if (res && res.success && Array.isArray(res.cores) && res.cores.length > 0) {
        coreCatalog.value = {
          cores: res.cores,
          presets: Array.isArray(res.presets) ? res.presets : BUILTIN_CORE_CATALOG.presets,
          transports:
            res.transports && Object.keys(res.transports).length > 0 ? res.transports : BUILTIN_CORE_CATALOG.transports,
        };
      }
    })
    .catch(() => {
      // Reset cached promise on failure so subsequent opens/retries can recover.
      if (loadPromise === currentPromise) {
        loadPromise = null;
      }
    });
  loadPromise = currentPromise;
  return currentPromise;
}

export function getTransportDescriptor(network: string): TransportDescriptor | null {
  const id = (network || '').trim().toLowerCase();
  return coreCatalog.value.transports[id] || null;
}

export function normalizeCoreId(raw?: string): string {
  const s = (raw || '').trim().toLowerCase();
  if (s === 'singbox' || s === 'sing_box') return 'sing-box';
  if (s === 'xray-core' || s === 'xray_core') return 'xray';
  return s;
}

export function getCoreDescriptor(coreId: string): CoreDescriptor {
  const norm = normalizeCoreId(coreId);
  return coreCatalog.value.cores.find((c) => c.id === norm) || coreCatalog.value.cores[0];
}

export function resolveDefaultCoreForProtocol(protocol: string): string {
  const p = (protocol || '').trim().toLowerCase();
  for (const core of coreCatalog.value.cores) {
    if (core.protocols.some((cap) => cap.id === p)) {
      return core.id;
    }
  }
  return coreCatalog.value.cores[0]?.id || 'xray';
}

export function getProtocolCapability(coreId: string, protocol: string): CoreProtocolCapability {
  const core = getCoreDescriptor(coreId);
  const p = (protocol || '').trim().toLowerCase();
  return core.protocols.find((cap) => cap.id === p) || core.protocols[0];
}

export function getWorkerCoreStatus(worker: WorkerInfo | null, coreId: string): CoreRuntimeStatus | null {
  if (!worker) return null;
  const norm = normalizeCoreId(coreId);
  if (worker.cores && worker.cores[norm]) {
    return worker.cores[norm];
  }
  if (norm === 'xray') {
    return {
      installed: Boolean(worker.xrayInstalled),
      running: Boolean(worker.xrayRunning),
      version: worker.xrayVersion,
    };
  }
  if (norm === 'sing-box') {
    return {
      installed: Boolean(worker.singboxInstalled),
      running: Boolean(worker.singboxRunning),
      version: worker.singboxVersion,
    };
  }
  return null;
}

export function formatCoreDisplayName(coreId?: string, protocol?: string): string {
  const effective = normalizeCoreId(coreId) || resolveDefaultCoreForProtocol(protocol || '');
  const desc = coreCatalog.value.cores.find((c) => c.id === effective);
  return desc?.name || effective;
}
