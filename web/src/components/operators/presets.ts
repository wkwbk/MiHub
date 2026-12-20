import type { OperatorRule } from '@/core/types.js';

export interface OperatorPreset {
  id: 'clean_standard' | 'relay_landing' | 'asia_focus' | 'dns_resolve_fast';
  labelKey: string;
  descKey: string;
  build: () => OperatorRule[];
}

const uid = () => Math.random().toString(36).substring(2, 11);

export const OPERATOR_PRESETS: OperatorPreset[] = [
  {
    id: 'clean_standard',
    labelKey: 'operators.presetCleanStandard',
    descKey: 'operators.presetCleanStandardDesc',
    build: () => [
      {
        id: uid(),
        type: 'filter',
        enabled: true,
        params: {
          useless: { enabled: true },
          include: { enabled: false, rules: [] },
          exclude: { enabled: true, rules: [{ pattern: '官网|群组|频道|到期|剩余流量|测试', flags: 'i' }] },
          protocols: { enabled: false, values: [] },
          regions: { enabled: false, values: [] },
        },
      },
      {
        id: uid(),
        type: 'dedup',
        enabled: true,
        params: {
          mode: 'serverPort',
          includeProtocol: true,
          prefer: { protocolOrder: ['vless', 'trojan', 'hysteria2'] },
        },
      },
      {
        id: uid(),
        type: 'rename',
        enabled: true,
        params: {
          regex: { enabled: false, rules: [] },
          template: {
            enabled: true,
            template: '{emoji} {regionZh} {index:2}',
            indexScope: 'region',
            indexPad: 2,
          },
        },
      },
      {
        id: uid(),
        type: 'sort',
        enabled: true,
        params: {
          keys: [
            {
              key: 'region',
              order: 'asc',
              customOrder: ['香港', '台湾', '日本', '新加坡', '美国', '韩国', '英国', '德国', '法国', '加拿大'],
            },
          ],
        },
      },
    ],
  },
  {
    id: 'relay_landing',
    labelKey: 'operators.presetRelayLanding',
    descKey: 'operators.presetRelayLandingDesc',
    build: () => [
      {
        id: uid(),
        type: 'set-property',
        enabled: true,
        params: {
          udp: 'true',
          tfo: 'keep',
          skipCertVerify: 'keep',
          dialerProxy: '🚀 节点选择',
          clearDialerProxy: false,
          interfaceName: '',
          ipVersion: '',
          match: { enabled: false, pattern: '', protocols: [], regions: [] },
        },
      },
    ],
  },
  {
    id: 'asia_focus',
    labelKey: 'operators.presetAsiaFocus',
    descKey: 'operators.presetAsiaFocusDesc',
    build: () => [
      {
        id: uid(),
        type: 'filter',
        enabled: true,
        params: {
          include: { enabled: false, rules: [] },
          exclude: { enabled: false, rules: [] },
          protocols: { enabled: false, values: [] },
          regions: { enabled: true, values: ['香港', '台湾', '日本', '新加坡', '韩国'] },
        },
      },
      {
        id: uid(),
        type: 'sort',
        enabled: true,
        params: {
          keys: [
            {
              key: 'region',
              order: 'asc',
              customOrder: ['香港', '台湾', '日本', '新加坡', '韩国'],
            },
          ],
        },
      },
    ],
  },
  {
    id: 'dns_resolve_fast',
    labelKey: 'operators.presetDnsResolveFast',
    descKey: 'operators.presetDnsResolveFastDesc',
    build: () => [
      {
        id: uid(),
        type: 'resolve-domain',
        enabled: true,
        params: {
          provider: 'auto',
          ipType: 'IPv4',
          removeUnresolved: false,
        },
      },
    ],
  },
];
