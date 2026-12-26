import { afterEach, describe, expect, it, vi } from 'vitest';
import { defineComponent, nextTick, reactive } from 'vue';
import { flushPromises, mount } from '@vue/test-utils';
import { createI18n } from '@/i18n/index.js';
import InboundEditorModal from '@/components/agents/modals/InboundEditorModal.vue';
import DynamicSchemaFields from '@/components/agents/modals/inbound-editor/DynamicSchemaFields.vue';
import InboundBasicTab from '@/components/agents/modals/inbound-editor/InboundBasicTab.vue';
import { BUILTIN_CORE_CATALOG } from '@/components/agents/modals/inbound-editor/coreCapabilities.js';
import { createDefaultInboundFormState } from '@/components/agents/modals/inbound-editor/useInboundEditorForm.js';

const requestMock = vi.hoisted(() => vi.fn(async () => ({ success: true })));

vi.mock('@/lib/http.js', () => ({
  request: (...args) => requestMock(...args),
}));

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const activateTab = async (tabButton) => {
  await tabButton.trigger('mousedown', { button: 0, ctrlKey: false });
  await tabButton.trigger('click');
  await flushPromises();
  await nextTick();
};

const openSelect = async (trigger) => {
  await trigger.trigger('pointerdown', { button: 0, ctrlKey: false });
  await flushPromises();
  await nextTick();
};

function buildDefaultFieldValues(fields) {
  const out = {};
  for (const field of fields || []) {
    if (field.default !== undefined) {
      out[field.key] = field.default;
    }
  }
  return out;
}

describe('Real reka-ui Select regression for DynamicSchemaFields and InboundBasicTab', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('mounts and opens every schema select across all BUILTIN_CORE_CATALOG protocols and transports without error', async () => {
    const schemaEntries = [];
    for (const core of BUILTIN_CORE_CATALOG.cores) {
      for (const proto of core.protocols) {
        if (proto.fields?.length) {
          schemaEntries.push({ name: `${core.id}:${proto.id}`, fields: proto.fields });
        }
      }
    }
    for (const [transportId, transport] of Object.entries(BUILTIN_CORE_CATALOG.transports)) {
      if (transport.fields?.length) {
        schemaEntries.push({ name: `transport:${transportId}`, fields: transport.fields });
      }
    }

    expect(schemaEntries.length).toBeGreaterThan(0);

    for (const entry of schemaEntries) {
      wrapper = mount(DynamicSchemaFields, {
        attachTo: document.body,
        props: {
          fields: entry.fields,
          values: buildDefaultFieldValues(entry.fields),
        },
      });
      await flushPromises();
      await nextTick();

      const triggers = wrapper.findAll('button[role="combobox"]');
      for (const trigger of triggers) {
        await openSelect(trigger);
        expect(document.body.querySelector('[role="listbox"]'), entry.name).not.toBeNull();
        expect(document.body.querySelectorAll('[role="option"]').length, entry.name).toBeGreaterThan(0);

        document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
        await flushPromises();
        await nextTick();
      }

      wrapper.unmount();
      wrapper = null;
      document.body.innerHTML = '';
    }
  });

  it('handles sing-box direct empty-string network default and round-trip selection', async () => {
    const singboxCore = BUILTIN_CORE_CATALOG.cores.find((c) => c.id === 'sing-box');
    const directCap = singboxCore.protocols.find((p) => p.id === 'direct');
    const emittedUpdates = [];

    const Host = defineComponent({
      components: { DynamicSchemaFields },
      setup() {
        const values = reactive({ network: '', overridePort: 443 });
        const onUpdateValue = (key, val) => {
          values[key] = val;
          emittedUpdates.push([key, val]);
        };
        return { fields: directCap.fields, values, onUpdateValue };
      },
      template: `
        <DynamicSchemaFields :fields="fields" :values="values" @update-value="onUpdateValue"/>`,
    });

    wrapper = mount(Host, { attachTo: document.body });
    await flushPromises();
    await nextTick();

    const networkTrigger = wrapper.get('button[data-schema-field="network"]');
    expect(networkTrigger.text()).toContain('TCP + UDP（默认）');

    await openSelect(networkTrigger);
    let options = Array.from(document.body.querySelectorAll('[role="option"]'));
    expect(options.map((el) => el.textContent?.trim())).toEqual(['TCP + UDP（默认）', '仅 TCP', '仅 UDP']);

    const tcpOption = options.find((el) => el.textContent?.includes('仅 TCP'));
    expect(tcpOption).toBeTruthy();
    tcpOption.click();
    await flushPromises();
    await nextTick();

    expect(emittedUpdates.at(-1)).toEqual(['network', 'tcp']);
    expect(networkTrigger.text()).toContain('仅 TCP');

    await openSelect(networkTrigger);
    options = Array.from(document.body.querySelectorAll('[role="option"]'));
    const defaultOption = options.find((el) => el.textContent?.includes('TCP + UDP（默认）'));
    expect(defaultOption).toBeTruthy();
    defaultOption.click();
    await flushPromises();
    await nextTick();

    expect(emittedUpdates.at(-1)).toEqual(['network', '']);
    expect(networkTrigger.text()).toContain('TCP + UDP（默认）');
  });

  it('handles sing-box naive network switching to empty string and reveals quicCongestionControl', async () => {
    const singboxCore = BUILTIN_CORE_CATALOG.cores.find((c) => c.id === 'sing-box');
    const naiveCap = singboxCore.protocols.find((p) => p.id === 'naive');
    const emittedUpdates = [];

    const Host = defineComponent({
      components: { DynamicSchemaFields },
      setup() {
        const values = reactive({ network: 'tcp', quicCongestionControl: 'bbr' });
        const onUpdateValue = (key, val) => {
          values[key] = val;
          emittedUpdates.push([key, val]);
        };
        return { fields: naiveCap.fields, values, onUpdateValue };
      },
      template: `
        <DynamicSchemaFields :fields="fields" :values="values" @update-value="onUpdateValue"/>`,
    });

    wrapper = mount(Host, { attachTo: document.body });
    await flushPromises();
    await nextTick();

    const networkTrigger = wrapper.get('button[data-schema-field="network"]');
    expect(networkTrigger.text()).toContain('仅 TCP（HTTP/2，最稳）');
    expect(wrapper.find('[data-schema-field="quicCongestionControl"]').exists()).toBe(false);

    await openSelect(networkTrigger);
    const options = Array.from(document.body.querySelectorAll('[role="option"]'));
    const dualOption = options.find((el) => el.textContent?.includes('TCP + UDP（HTTP/2 + QUIC HTTP/3）'));
    expect(dualOption).toBeTruthy();
    dualOption.click();
    await flushPromises();
    await nextTick();

    expect(emittedUpdates.at(-1)).toEqual(['network', '']);
    expect(networkTrigger.text()).toContain('TCP + UDP（HTTP/2 + QUIC HTTP/3）');

    const ccTrigger = wrapper.find('button[data-schema-field="quicCongestionControl"]');
    expect(ccTrigger.exists()).toBe(true);
    expect(ccTrigger.text()).toContain('BBR（推荐）');
  });

  it('renders InboundBasicTab sing-box protocol dropdown with category groups and emits select-protocol', async () => {
    const singboxCore = BUILTIN_CORE_CATALOG.cores.find((c) => c.id === 'sing-box');
    const form = reactive({
      ...createDefaultInboundFormState(),
      workerId: 'wk-1',
      core: 'sing-box',
      protocol: 'hysteria2',
    });

    wrapper = mount(InboundBasicTab, {
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
      props: {
        form,
        workerOptions: [{ value: 'wk-1', label: 'Tokyo-01 (jp.example.com)' }],
        availableCores: BUILTIN_CORE_CATALOG.cores,
        availableProtocols: singboxCore.protocols,
        currentCap: singboxCore.protocols[0],
        workerCoreStatusMap: {
          xray: { installed: true, running: true },
          'sing-box': { installed: true, running: false },
        },
        generatingWgKeys: false,
      },
    });
    await flushPromises();
    await nextTick();

    const coreSelector = wrapper.get('[data-testid="core-selector"]');
    expect(coreSelector.classes()).toContain('min-w-0');
    const coreButtons = coreSelector.findAll('button[data-core]');
    expect(coreButtons.length).toBeGreaterThan(0);
    for (const btn of coreButtons) {
      expect(btn.classes()).toEqual(expect.arrayContaining(['w-full', 'min-w-0', 'overflow-hidden']));
    }

    const protocolSelector = wrapper.get('[data-testid="protocol-selector"]');
    const protocolTrigger = protocolSelector.get('button[role="combobox"]');
    expect(protocolTrigger.text()).toContain('Hysteria2');

    await openSelect(protocolTrigger);

    const listbox = document.body.querySelector('[role="listbox"]');
    expect(listbox).not.toBeNull();
    const listboxText = listbox.textContent || '';
    expect(listboxText).toContain('QUIC 高速协议');
    expect(listboxText).toContain('代理协议');
    expect(listboxText).toContain('本地代理');
    expect(listboxText).toContain('隧道与转发');

    let options = Array.from(document.body.querySelectorAll('[role="option"]'));
    const naiveOption = options.find((el) => el.textContent?.includes('NaiveProxy'));
    expect(naiveOption).toBeTruthy();
    naiveOption.click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('select-protocol')?.[0]).toEqual(['naive']);

    form.protocol = 'naive';
    await nextTick();
    expect(protocolTrigger.text()).toContain('NaiveProxy');

    await openSelect(protocolTrigger);
    options = Array.from(document.body.querySelectorAll('[role="option"]'));
    const directOption = options.find((el) => el.textContent?.includes('Direct 端口转发'));
    expect(directOption).toBeTruthy();
    directOption.click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('select-protocol')?.[1]).toEqual(['direct']);
  });

  it('sweeps full InboundEditorModal across all xray and sing-box protocols/tabs with real reka-ui Select and resets shared field keys', async () => {
    const workers = [
      {
        id: 'wk-1',
        name: 'Tokyo-01',
        publicHost: 'jp.example.com',
        os: 'linux',
        arch: 'amd64',
        version: '1.0.0',
        cores: {
          xray: { installed: true, running: true },
          'sing-box': { installed: true, running: false },
        },
        dryRun: false,
        configHash: 'a3f9c21deadbeef',
        appliedHash: 'a3f9c21deadbeef',
        inboundsCount: 0,
        online: true,
        lastSeen: '2026-01-01T00:00:00Z',
      },
    ];

    wrapper = mount(InboundEditorModal, {
      attachTo: document.body,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          RealityScannerModal: true,
        },
      },
      props: {
        show: true,
        editingInbound: null,
        workers,
        defaultWorkerId: 'wk-1',
        inboundsCount: 0,
      },
    });
    await flushPromises();
    await nextTick();

    const selectModalProtocol = async (protocolId, expectedLabel) => {
      const protocolTrigger = wrapper.get('[data-testid="protocol-selector"] button[role="combobox"]');
      await openSelect(protocolTrigger);
      const option = document.body.querySelector(`[role="option"][data-protocol="${protocolId}"]`);
      expect(option, `missing option for ${protocolId}`).not.toBeNull();
      option.click();
      await flushPromises();
      await nextTick();
      expect(protocolTrigger.text()).toContain(expectedLabel);
    };

    const ensureBasicTab = async () => {
      const basicTab = wrapper.findAll('button[role="tab"]')[0];
      if (basicTab.attributes('data-state') !== 'active') {
        await activateTab(basicTab);
      }
    };

    const sweptCounts = {};
    for (const core of BUILTIN_CORE_CATALOG.cores) {
      await ensureBasicTab();
      await wrapper.get(`[data-core="${core.id}"]`).trigger('click');
      await flushPromises();
      await nextTick();

      sweptCounts[core.id] = 0;
      for (const proto of core.protocols) {
        await ensureBasicTab();

        await selectModalProtocol(proto.id, proto.label);

        const tabCount = wrapper.findAll('button[role="tab"]').length;
        for (let idx = 0; idx < tabCount; idx += 1) {
          const tab = wrapper.findAll('button[role="tab"]')[idx];
          await activateTab(tab);
          expect(tab.attributes('data-state')).toBe('active');
        }

        sweptCounts[core.id] += 1;
      }
    }

    expect(sweptCounts).toEqual({ xray: 10, 'sing-box': 16 });

    // Ensure shared field.key selects (network, version) do not retain stale labels across sing-box protocol switches
    await ensureBasicTab();
    await wrapper.get('[data-core="sing-box"]').trigger('click');
    await flushPromises();
    await nextTick();

    await selectModalProtocol('naive', 'NaiveProxy');
    expect(wrapper.get('button[data-schema-field="network"]').text()).toContain('仅 TCP（HTTP/2，最稳）');

    await selectModalProtocol('direct', 'Direct 端口转发');
    expect(wrapper.get('button[data-schema-field="network"]').text()).toContain('TCP + UDP（默认）');

    await selectModalProtocol('shadowtls', 'ShadowTLS v3');
    expect(wrapper.get('button[data-schema-field="version"]').text()).toContain('v3（推荐，支持多用户与严格模式）');

    await selectModalProtocol('snell', 'Snell (v5/v6)');
    expect(wrapper.get('button[data-schema-field="version"]').text()).toContain('Snell v5');
  }, 40000);
});
