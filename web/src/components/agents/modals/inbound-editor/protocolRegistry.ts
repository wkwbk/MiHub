import { splitCommaList } from '../../constants.js';
import type { CoreProtocolCapability, InboundSpec } from '../../types.js';
import type { InboundEditorFormState } from './useInboundEditorForm.js';

export interface ProtocolFormAdapter {
  hydrate(form: InboundEditorFormState, ib: InboundSpec, isClone: boolean): void;
  serialize(
    form: InboundEditorFormState,
    cap: CoreProtocolCapability,
  ): Record<string, unknown>;
}

/**
 * Modular protocol adapter registry.
 * Adding a new protocol only requires adding a small entry here (and a section block if it has custom fields).
 */
export const PROTOCOL_FORM_ADAPTERS: Record<string, ProtocolFormAdapter> = {
  vless: {
    hydrate(form, ib) {
      form.decryption = ib.decryption || 'none';
      form.encryption = ib.encryption || 'none';
      form.testseedText = (ib.testseed || []).join(',');
      form.fallbacks = (ib.fallbacks || []).map((fb) => ({ ...fb }));
    },
    serialize(form, cap) {
      const out: Record<string, unknown> = {
        decryption: form.decryption.trim() || 'none',
        encryption: form.encryption.trim() || 'none',
      };
      if (cap.supportsTestseed) {
        const parsedTestseed = splitCommaList(form.testseedText)
          .map((n) => parseInt(n, 10))
          .filter((n) => Number.isFinite(n) && n > 0);
        if (parsedTestseed.length === 4) {
          out.testseed = parsedTestseed;
        }
      }
      if (cap.supportsFallbacks && form.fallbacks.length > 0) {
        const valid = form.fallbacks.filter((fb) => fb.dest && fb.dest.trim());
        if (valid.length > 0) {
          out.fallbacks = valid;
        }
      }
      return out;
    },
  },

  trojan: {
    hydrate(form, ib) {
      form.fallbacks = (ib.fallbacks || []).map((fb) => ({ ...fb }));
    },
    serialize(form, cap) {
      if (cap.supportsFallbacks && form.fallbacks.length > 0) {
        const valid = form.fallbacks.filter((fb) => fb.dest && fb.dest.trim());
        if (valid.length > 0) {
          return { fallbacks: valid };
        }
      }
      return {};
    },
  },

  shadowsocks: {
    hydrate(form, ib, isClone) {
      form.method = ib.method || '2022-blake3-aes-128-gcm';
      form.password = isClone ? '' : ib.password || '';
      form.ssNetwork = ib.ssNetwork || 'tcp,udp';
      form.ivCheck = Boolean(ib.ivCheck);
    },
    serialize(form) {
      return {
        method: form.method,
        password: form.password.trim(),
        ssNetwork: form.ssNetwork,
        ivCheck: form.ivCheck,
      };
    },
  },

  hysteria2: {
    hydrate(form, ib) {
      form.hy2UpMbps = ib.hysteria2Settings?.upMbps || 0;
      form.hy2DownMbps = ib.hysteria2Settings?.downMbps || 0;
      form.hy2ObfsType = ib.hysteria2Settings?.obfsType || '';
      form.hy2ObfsPassword = ib.hysteria2Settings?.obfsPassword || '';
      form.hy2IgnoreClientBandwidth = Boolean(ib.hysteria2Settings?.ignoreClientBandwidth);
      form.hy2PortHopping = ib.hysteria2Settings?.portHopping || '';
    },
    serialize(form) {
      return {
        hysteria2Settings: {
          upMbps: Number(form.hy2UpMbps) || 0,
          downMbps: Number(form.hy2DownMbps) || 0,
          obfsType: form.hy2ObfsType || '',
          obfsPassword: form.hy2ObfsType === 'salamander' ? form.hy2ObfsPassword.trim() : '',
          ignoreClientBandwidth: form.hy2IgnoreClientBandwidth,
          portHopping: form.hy2PortHopping.trim(),
        },
      };
    },
  },

  tuic: {
    hydrate(form, ib) {
      form.tuicCongestionControl = ib.tuicSettings?.congestionControl || 'bbr';
      form.tuicZeroRttHandshake = Boolean(ib.tuicSettings?.zeroRttHandshake);
    },
    serialize(form) {
      return {
        tuicSettings: {
          congestionControl: form.tuicCongestionControl || 'bbr',
          zeroRttHandshake: form.tuicZeroRttHandshake,
        },
      };
    },
  },

  wireguard: {
    hydrate(form, ib, isClone) {
      form.wgSecretKey = isClone ? '' : ib.wireguardSettings?.secretKey || '';
      form.wgPublicKey = isClone ? '' : ib.wireguardSettings?.publicKey || '';
      form.wgMtu = ib.wireguardSettings?.mtu || 1420;
      form.wgSubnetIp = ib.wireguardSettings?.subnetIp || '10.0.0.0';
      form.wgSubnetCidr = ib.wireguardSettings?.subnetCidr || 24;
      form.wgDns = ib.wireguardSettings?.dns || '1.1.1.1, 1.0.0.1';
      form.wgNoKernelTun = Boolean(ib.wireguardSettings?.noKernelTun);
      form.wgPeers = isClone
        ? []
        : (ib.wireguardSettings?.peers || []).map((p) => ({
            ...p,
            allowedIPs: [...(p.allowedIPs || [])],
          }));
    },
    serialize(form) {
      return {
        wireguardSettings: {
          secretKey: form.wgSecretKey.trim(),
          publicKey: form.wgPublicKey.trim(),
          mtu: Number(form.wgMtu) || 1420,
          subnetIp: form.wgSubnetIp.trim() || '10.0.0.0',
          subnetCidr: Number(form.wgSubnetCidr) || 24,
          dns: form.wgDns.trim(),
          noKernelTun: form.wgNoKernelTun,
          peers: form.wgPeers,
        },
      };
    },
  },

  mixed: {
    hydrate(form, ib) {
      form.mixedAuth = ib.mixedSettings?.auth || 'noauth';
      form.mixedUdp = Boolean(ib.mixedSettings?.udp);
      form.mixedIp = ib.mixedSettings?.ip || '127.0.0.1';
      form.mixedAccounts = (ib.mixedSettings?.accounts || []).map((a) => ({ ...a }));
    },
    serialize(form) {
      return {
        mixedSettings: {
          auth: form.mixedAuth || 'noauth',
          udp: form.mixedUdp,
          ip: form.mixedIp.trim() || '127.0.0.1',
          accounts: form.mixedAccounts.filter((a) => a.user.trim()),
        },
      };
    },
  },

  http: {
    hydrate(form, ib) {
      form.httpAllowTransparent = Boolean(ib.httpSettings?.allowTransparent);
      form.httpAccounts = (ib.httpSettings?.accounts || []).map((a) => ({ ...a }));
    },
    serialize(form) {
      return {
        httpSettings: {
          allowTransparent: form.httpAllowTransparent,
          accounts: form.httpAccounts.filter((a) => a.user.trim()),
        },
      };
    },
  },

  'dokodemo-door': {
    hydrate(form, ib) {
      form.tunnelAddress = ib.tunnelSettings?.address || '';
      form.tunnelPort = ib.tunnelSettings?.port || 443;
      form.tunnelNetwork = ib.tunnelSettings?.network || 'tcp,udp';
      form.tunnelFollowRedirect = Boolean(ib.tunnelSettings?.followRedirect);
    },
    serialize(form) {
      return {
        tunnelSettings: {
          address: form.tunnelAddress.trim(),
          port: Number(form.tunnelPort) || 0,
          network: form.tunnelNetwork || 'tcp,udp',
          followRedirect: form.tunnelFollowRedirect,
        },
      };
    },
  },
};

// Xray native `hysteria` (Hysteria2) shares the exact same bandwidth/obfs/portHopping structure as `hysteria2`.
PROTOCOL_FORM_ADAPTERS.hysteria = PROTOCOL_FORM_ADAPTERS.hysteria2;

export function hydrateProtocolFields(form: InboundEditorFormState, ib: InboundSpec, isClone: boolean): void {
  const adapter = PROTOCOL_FORM_ADAPTERS[ib.protocol];
  if (adapter) {
    adapter.hydrate(form, ib, isClone);
  }
}

export function serializeProtocolFields(
  form: InboundEditorFormState,
  cap: CoreProtocolCapability,
): Record<string, unknown> {
  const adapter = PROTOCOL_FORM_ADAPTERS[form.protocol];
  return adapter ? adapter.serialize(form, cap) : {};
}
