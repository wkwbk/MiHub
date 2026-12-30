import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { flushPromises } from '@vue/test-utils';
import InboundEditorModal from '@/components/agents/modals/InboundEditorModal.vue';
import { mountWithPlugins } from '../helpers/mount.js';
import {
  ButtonStub,
  DIALOG_STUBS,
  PASSIVE_SELECT_STUBS,
  PassThroughStub,
  SwitchStub,
  TABS_STUBS,
} from '../helpers/stubs.js';

const requestMock = vi.hoisted(() => vi.fn());

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

const SelectStub = PASSIVE_SELECT_STUBS.Select;
const SelectItemStub = PASSIVE_SELECT_STUBS.SelectItem;
const TabsStub = TABS_STUBS.Tabs;

const BASE_WORKERS = [
  {
    id: 'wk-1',
    name: 'Tokyo-01',
    publicHost: 'jp.example.com',
    os: 'linux',
    arch: 'amd64',
    version: '1.0.0',
    cores: { xray: { installed: true, running: true } },
    dryRun: false,
    configHash: 'a3f9c21deadbeef',
    appliedHash: 'a3f9c21deadbeef',
    inboundsCount: 1,
    online: true,
    lastSeen: '2026-01-01T00:00:00Z',
  },
];

function mountInboundModal(props) {
  return mountWithPlugins(InboundEditorModal, {
    pinia: false,
    props,
    stubs: {
      ...DIALOG_STUBS,
      ...TABS_STUBS,
      ...PASSIVE_SELECT_STUBS,
      SelectGroup: PassThroughStub,
      SelectLabel: PassThroughStub,
      Switch: SwitchStub,
      Button: ButtonStub,
      InboundFallbacksEditor: true,
      InboundSockoptSection: true,
      RealityScannerModal: true,
    },
  }).wrapper;
}

async function clickSave(wrapper) {
  const saveBtn = wrapper.findAll('button').find((b) => b.text().includes('保存并同步节点'));
  expect(saveBtn).toBeTruthy();
  await saveBtn.trigger('click');
  await flushPromises();
}

async function selectProtocol(wrapper, protocolId) {
  const protocolSelector = wrapper.get('[data-testid="protocol-selector"]');
  expect(protocolSelector.find(`[data-protocol="${protocolId}"]`).exists()).toBe(true);
  const select = protocolSelector.findComponent(SelectStub);
  expect(select.exists()).toBe(true);
  await select.vm.$emit('update:modelValue', protocolId);
  await nextTick();
}

describe('InboundEditorModal 多协议构建、预设、密钥生成与校验', () => {
  beforeEach(() => {
    requestMock.mockReset();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('未选择目标主机时阻止提交并触发错误 flash 提示', async () => {
    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: [],
      defaultWorkerId: '',
      inboundsCount: 0,
    });
    await flushPromises();

    await clickSave(wrapper);

    expect(requestMock.mock.calls.filter(([u]) => u !== '/api/agent/cores/capabilities')).toHaveLength(0);
    expect(wrapper.emitted('flash')?.[0]).toEqual(['请先选择一台服务器（Worker Agent）', true]);
  });

  it('套用 reality-vision 预设时生成密钥并提交完整 VLESS + REALITY 负载', async () => {
    requestMock.mockImplementation(async (url) => {
      if (url === '/api/agent/xray/reality-keypair') {
        return { success: true, privateKey: 'priv-key', publicKey: 'pub-key', shortId: 'abcd1234' };
      }
      return { success: true, inbound: { id: 'ib-new' }, syncedCount: 2 };
    });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    const presetSelect = wrapper.get('[data-testid="inbound-preset-select"]').findComponent(SelectStub);
    await presetSelect.vm.$emit('update:modelValue', 'reality-vision');
    await flushPromises();
    await nextTick();

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted).toMatchObject({
      workerId: 'wk-1',
      protocol: 'vless',
      port: 24443,
      streamSettings: {
        network: 'tcp',
        security: 'reality',
        realitySettings: {
          dest: 'www.microsoft.com:443',
          serverNames: ['www.microsoft.com'],
          privateKey: 'priv-key',
          publicKey: 'pub-key',
          shortIds: ['abcd1234'],
          fingerprint: 'chrome',
          spiderX: '/',
        },
      },
      sniffing: {
        enabled: true,
      },
    });
    expect(wrapper.emitted('update:show')?.[0]).toEqual([false]);
    expect(wrapper.emitted('saved')?.[0]?.[0]).toBe('ib-new');
  });

  it('Shadowsocks 协议强制关闭安全层并序列化加密方法与网络类型', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-ss' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 2,
    });
    await flushPromises();

    await selectProtocol(wrapper, 'shadowsocks');

    const passwordInput = wrapper.find('input[placeholder*="Base64 PSK"]');
    await passwordInput.setValue('ss-secret');

    await clickSave(wrapper);

    const submitted = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(submitted.core).toBe('xray');
    expect(submitted.protocol).toBe('shadowsocks');
    expect(submitted.method).toBe('2022-blake3-aes-128-gcm');
    expect(submitted.password).toBe('ss-secret');
    expect(submitted.ssNetwork).toBe('tcp,udp');
    expect(submitted.streamSettings).toEqual({ network: 'tcp', security: 'none' });
  });

  it('切换至 sing-box 内核后仅展示支持协议，Hysteria2 自动切换为 UDP + TLS h3 并序列化 hysteria2Settings', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-hy2' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await wrapper.get('[data-core="sing-box"]').trigger('click');
    await nextTick();

    // sing-box 内核下不显示 Xray 独有协议（如 dokodemo-door / wireguard）
    expect(wrapper.find('[data-protocol="dokodemo-door"]').exists()).toBe(false);
    expect(wrapper.find('[data-protocol="hysteria2"]').exists()).toBe(true);

    await selectProtocol(wrapper, 'hysteria2');

    const portHoppingInput = wrapper.find('input[placeholder*="20000-30000"]');
    await portHoppingInput.setValue('20000-20500');

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted.core).toBe('sing-box');
    expect(submitted.protocol).toBe('hysteria2');
    expect(submitted.streamSettings.network).toBe('udp');
    expect(submitted.streamSettings.security).toBe('tls');
    expect(submitted.streamSettings.tlsSettings.alpn).toEqual(['h3']);
    expect(submitted.streamSettings.tlsSettings.allowInsecure).toBe(true);
    expect(submitted.hysteria2Settings).toMatchObject({
      portHopping: '20000-20500',
    });
  });

  it('sing-box 下选择 VLESS 时自动裁剪掉 Xray 独有传输方式 (xhttp/kcp) 并提交 core=sing-box', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-sb-vless' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await wrapper.get('[data-core="sing-box"]').trigger('click');
    await nextTick();
    await selectProtocol(wrapper, 'vless');

    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'network');
    await nextTick();

    const networkValues = wrapper.findAllComponents(SelectItemStub).map((item) => item.props('value'));
    expect(networkValues).toContain('tcp');
    expect(networkValues).toContain('ws');
    expect(networkValues).toContain('grpc');
    expect(networkValues).toContain('httpupgrade');
    expect(networkValues).not.toContain('xhttp');
    expect(networkValues).not.toContain('kcp');

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted.core).toBe('sing-box');
    expect(submitted.protocol).toBe('vless');
    expect(submitted.streamSettings.network).toBe('tcp');
    expect(submitted.streamSettings.security).toBe('reality');
  });

  it('WireGuard 协议设置默认端口 51820、支持生成密钥与添加 Peer 并提交 wireguardSettings', async () => {
    requestMock.mockImplementation(async (url) => {
      if (url === '/api/agent/xray/wireguard-keypair') {
        return { success: true, privateKey: 'wg-priv', publicKey: 'wg-pub' };
      }
      return { success: true, inbound: { id: 'ib-wg' }, syncedCount: 1 };
    });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await selectProtocol(wrapper, 'wireguard');

    const genBtn = wrapper.findAll('button').find((b) => b.text().includes('生成密钥'));
    await genBtn.trigger('click');
    await flushPromises();

    const addPeerBtn = wrapper.findAll('button').find((b) => b.text().includes('添加 Peer'));
    await addPeerBtn.trigger('click');
    await flushPromises();

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted.core).toBe('xray');
    expect(submitted.protocol).toBe('wireguard');
    expect(submitted.port).toBe(51820);
    expect(submitted.streamSettings).toEqual({ network: 'udp', security: 'none' });
    expect(submitted.wireguardSettings).toMatchObject({
      secretKey: 'wg-priv',
      publicKey: 'wg-pub',
      mtu: 1420,
      subnetIp: '10.0.0.0',
      subnetCidr: 24,
    });
    expect(submitted.wireguardSettings.peers).toHaveLength(1);
    expect(submitted.wireguardSettings.peers[0]).toMatchObject({
      privateKey: 'wg-priv',
      publicKey: 'wg-pub',
      allowedIPs: ['10.0.0.2/32'],
      keepAlive: 25,
    });
  });

  it('克隆入站模式自动递增端口、追加 -copy 备注并剥离敏感密钥与中转目标', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-cloned' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      cloningInbound: {
        id: 'ib-src',
        workerId: 'wk-1',
        tag: 'old-tag',
        remark: 'JP-Main',
        protocol: 'vless',
        port: 24443,
        listen: '0.0.0.0',
        enabled: true,
        relayTargetWorkerId: 'wk-2',
        streamSettings: {
          network: 'tcp',
          security: 'reality',
          realitySettings: {
            dest: 'www.microsoft.com:443',
            serverNames: ['www.microsoft.com'],
            privateKey: 'secret-priv',
            publicKey: 'secret-pub',
            shortIds: ['11223344'],
          },
        },
      },
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 3,
    });
    await flushPromises();

    await clickSave(wrapper);

    expect(requestMock).toHaveBeenCalledTimes(1);
    const [url, options] = requestMock.mock.calls[0];
    expect(url).toBe('/api/agent/inbounds');
    expect(options.method).toBe('POST');
    const submitted = JSON.parse(options.body);
    expect(submitted.remark).toBe('JP-Main-copy');
    expect(submitted.tag).toBeUndefined();
    expect(submitted.port).toBe(24444);
    expect(submitted.relayTargetWorkerId).toBe('');
    expect(submitted.streamSettings.realitySettings.privateKey).toBe('');
    expect(submitted.streamSettings.realitySettings.publicKey).toBe('');
    expect(submitted.streamSettings.realitySettings.shortIds).toEqual([]);
  });

  it('Xray VLESS 选择 XDrive 时自动渲染引导卡片与 Schema 表单、禁用 REALITY 并序列化 xdriveSettings 与 rawStreamPatch', async () => {
    requestMock.mockImplementation(async (url) => {
      if (url === '/api/agent/xray/vless-encryption-keypair?auth=x25519') {
        return {
          success: true,
          auth: 'x25519',
          decryption: 'mlkem768x25519plus.native.600s.server-key-demo',
          encryption: 'mlkem768x25519plus.native.0rtt.client-key-demo',
        };
      }
      return { success: true, inbound: { id: 'ib-xdrive' }, syncedCount: 1 };
    });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    // 切到「传输与安全」页签，选择 xdrive
    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'network');
    await nextTick();

    // Xray VLESS 下允许 xdrive
    const networkSelect = wrapper.get('[data-testid="transport-network-select"]').findComponent(SelectStub);
    await networkSelect.vm.$emit('update:modelValue', 'xdrive');
    await nextTick();

    // 渲染 VLESS 加密提醒横幅和动态 Schema 表单
    expect(wrapper.find('[data-testid="xdrive-vless-enc-banner"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="dynamic-schema-fields"]').exists()).toBe(true);

    // 点击一键生成 VLESS 加密密钥对
    await wrapper.get('[data-testid="xdrive-generate-vless-enc-btn"]').trigger('click');
    await flushPromises();

    // XDrive 自动禁用 REALITY 安全层，仅保留 none / tls
    const securitySelect = wrapper.findAllComponents(SelectStub).at(-1);
    const secItems = securitySelect.findAllComponents(SelectItemStub).map((item) => item.props('value'));
    expect(secItems).toEqual(['none', 'tls']);

    // 填写动态 Schema 渲染出的 XDrive S3 字段
    await wrapper.get('[data-schema-field="remoteFolder"]').setValue('xdrive/');
    await wrapper.get('[data-schema-field="secrets"]').setValue('ak-1,sk-2');
    await wrapper.get('[data-schema-field="s3Endpoint"]').setValue('https://demo.r2.cloudflarestorage.com');
    await wrapper.get('[data-schema-field="s3Bucket"]').setValue('my-bucket');

    // 切到「高级」填写 Raw Stream JSON Patch (finalmask)
    await tabs.vm.$emit('update:modelValue', 'advanced');
    await nextTick();
    expect(wrapper.find('[data-testid="generate-vless-enc-btn"]').exists()).toBe(true);
    const patchTextarea = wrapper.find('textarea[placeholder*="finalmask"]');
    expect(patchTextarea.exists()).toBe(true);
    await patchTextarea.setValue('{"finalmask":{"udp":[{"type":"noise"}]}}');

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted.core).toBe('xray');
    expect(submitted.protocol).toBe('vless');
    expect(submitted.decryption).toBe('mlkem768x25519plus.native.600s.server-key-demo');
    expect(submitted.encryption).toBe('mlkem768x25519plus.native.0rtt.client-key-demo');
    expect(submitted.streamSettings.network).toBe('xdrive');
    expect(submitted.streamSettings.security).toBe('none');
    expect(submitted.streamSettings.xdriveSettings).toEqual({
      service: 's3',
      remoteFolder: 'xdrive/',
      secrets: ['ak-1', 'sk-2'],
      s3: {
        endpoint: 'https://demo.r2.cloudflarestorage.com',
        region: 'auto',
        bucket: 'my-bucket',
        pathStyle: true,
      },
    });
    expect(submitted.streamSettings.rawStreamPatch).toEqual({
      finalmask: { udp: [{ type: 'noise' }] },
    });
  });

  it('sing-box 下选择 ShadowTLS 自动渲染协议引导与 Schema 表单并序列化 protocolSettings', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-stls' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await wrapper.get('[data-core="sing-box"]').trigger('click');
    await nextTick();
    await selectProtocol(wrapper, 'shadowtls');

    expect(wrapper.find('[data-testid="dynamic-schema-fields"]').exists()).toBe(true);

    await wrapper.get('[data-schema-field="handshakeServer"]').setValue('www.apple.com');
    await wrapper.get('[data-schema-field="detour"]').setValue('shadowsocks-24447');

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted.core).toBe('sing-box');
    expect(submitted.protocol).toBe('shadowtls');
    expect(submitted.protocolSettings).toMatchObject({
      version: '3',
      handshakeServer: 'www.apple.com',
      handshakePort: 443,
      strictMode: true,
      detour: 'shadowsocks-24447',
    });
  });

  it('Xray 下选择原生 hysteria 同时渲染 Hysteria2 混淆参数与 udpIdleTimeout 并提交 core=xray', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-xr-hy' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await selectProtocol(wrapper, 'hysteria');

    await wrapper.get('input[placeholder*="20000-30000"]').setValue('30000-30500');
    await wrapper.get('[data-schema-field="udpIdleTimeout"]').setValue('90');

    await clickSave(wrapper);

    const submitted = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(submitted.core).toBe('xray');
    expect(submitted.protocol).toBe('hysteria');
    expect(submitted.hysteria2Settings).toMatchObject({ portHopping: '30000-30500' });
    expect(submitted.protocolSettings).toMatchObject({ udpIdleTimeout: 90 });
  });

  it('sing-box 下选择 NaiveProxy 与 Direct 端口转发可将空字符串网络选项映射为哨兵值并还原提交', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-sb-empty-opt' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await wrapper.get('[data-core="sing-box"]').trigger('click');
    await nextTick();

    // 1. NaiveProxy: 默认 network=tcp，切换至 TCP+UDP ('') 时映射哨兵值并显露 quicCongestionControl
    await selectProtocol(wrapper, 'naive');
    let dynamicFields = wrapper.get('[data-testid="dynamic-schema-fields"]');
    expect(dynamicFields.findAllComponents(SelectItemStub).every((item) => item.props('value') !== '')).toBe(true);
    expect(wrapper.find('[data-schema-field="quicCongestionControl"]').exists()).toBe(false);

    let networkSelect = dynamicFields
      .findAllComponents(SelectStub)
      .find((s) => s.find('[data-schema-field="network"]').exists());
    expect(networkSelect).toBeTruthy();
    await networkSelect.vm.$emit('update:modelValue', '__empty__');
    await nextTick();

    expect(wrapper.find('[data-schema-field="quicCongestionControl"]').exists()).toBe(true);

    await clickSave(wrapper);

    const naiveSubmitted = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(naiveSubmitted.core).toBe('sing-box');
    expect(naiveSubmitted.protocol).toBe('naive');
    expect(naiveSubmitted.port).toBe(443);
    expect(naiveSubmitted.protocolSettings).toMatchObject({
      network: '',
      quicCongestionControl: 'bbr',
    });

    // 2. Direct 端口转发: 默认 network=''，回填地址与端口后在切换并选回空值时仍正常序列化
    requestMock.mockClear();
    const wrapper2 = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await wrapper2.get('[data-core="sing-box"]').trigger('click');
    await nextTick();
    await selectProtocol(wrapper2, 'direct');

    dynamicFields = wrapper2.get('[data-testid="dynamic-schema-fields"]');
    expect(dynamicFields.findAllComponents(SelectItemStub).every((item) => item.props('value') !== '')).toBe(true);

    networkSelect = dynamicFields
      .findAllComponents(SelectStub)
      .find((s) => s.find('[data-schema-field="network"]').exists());
    expect(networkSelect.props('modelValue')).toBe('__empty__');

    await wrapper2.get('[data-schema-field="overrideAddress"]').setValue('1.1.1.1');
    await wrapper2.get('[data-schema-field="overridePort"]').setValue('8443');
    await networkSelect.vm.$emit('update:modelValue', 'udp');
    await nextTick();
    await networkSelect.vm.$emit('update:modelValue', '__empty__');
    await nextTick();

    await clickSave(wrapper2);

    const directSubmitted = JSON.parse(requestMock.mock.calls[0][1].body);
    expect(directSubmitted.core).toBe('sing-box');
    expect(directSubmitted.protocol).toBe('direct');
    expect(directSubmitted.port).toBe(12345);
    expect(directSubmitted.protocolSettings).toMatchObject({
      overrideAddress: '1.1.1.1',
      overridePort: 8443,
      network: '',
    });
  });

  it('支持通过胶囊标签输入 (TagInput) 录入入站标签与切换独立 JSON 预览分页', async () => {
    requestMock.mockResolvedValue({ success: true, inbound: { id: 'ib-ux' }, syncedCount: 1 });

    const wrapper = mountInboundModal({
      show: true,
      editingInbound: null,
      workers: BASE_WORKERS,
      defaultWorkerId: 'wk-1',
      inboundsCount: 0,
    });
    await flushPromises();

    await selectProtocol(wrapper, 'hysteria');

    // 1. TagInput 逗号与回车创建标签胶囊并序列化至提交负载 tags 数组
    const tagInputBox = wrapper.get('[data-testid="inbound-tags-input"] input[role="combobox"]');
    await tagInputBox.setValue('high-speed, streaming');
    await tagInputBox.trigger('keydown', { key: 'Enter' });
    await nextTick();
    expect(wrapper.findAll('[data-testid="tag-input-chip"]').map((el) => el.text())).toEqual([
      expect.stringContaining('high-speed'),
      expect.stringContaining('streaming'),
    ]);

    // 2. 切换至独立的「JSON 预览」页签，在 bezel-well 代码卡片中展示实时 JSON（无嵌套垂直滚动条）
    const tabs = wrapper.findComponent(TabsStub);
    await tabs.vm.$emit('update:modelValue', 'preview');
    await nextTick();
    expect(wrapper.find('.bezel-well pre').text()).toContain('"protocol": "hysteria"');
    expect(wrapper.text()).toContain('复制 JSON');

    await clickSave(wrapper);

    const postCall = requestMock.mock.calls.find(([url]) => url === '/api/agent/inbounds');
    expect(postCall).toBeTruthy();
    const submitted = JSON.parse(postCall[1].body);
    expect(submitted.tags).toEqual(['high-speed', 'streaming']);
  });
});
