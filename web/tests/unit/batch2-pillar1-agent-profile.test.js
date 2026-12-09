import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n, setLocale } from '@/i18n/index.js';
import ManualNodeCard from '@/components/nodes/ManualNodeCard.vue';
import ManualNodeEditModal from '@/components/modals/ManualNodeEditModal.vue';
import ManualNodeBatchRenameModal from '@/components/modals/ManualNodeBatchRenameModal.vue';
import UserListTab from '@/components/agents/UserListTab.vue';
import ProfileCard from '@/components/profiles/ProfileCard.vue';
import ProfileForm from '@/components/modals/ProfileModal/ProfileForm.vue';
import { buildDedupPlan } from '@/composables/manual-nodes/dedup.js';

const wrappers = [];

const PassThroughStub = {
  template: '<div><slot /></div>',
};

const ButtonStub = {
  props: ['disabled', 'type', 'variant'],
  emits: ['click'],
  template:
    '<button :type="type || \'button\'" :disabled="disabled" @click="$emit(\'click\', $event)"><slot /></button>',
};

const SwitchStub = {
  props: ['modelValue', 'ariaLabel', 'id'],
  emits: ['update:modelValue'],
  template:
    '<input :id="id" :aria-label="ariaLabel" type="checkbox" :checked="Boolean(modelValue)" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
};

const SelectStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template: '<div class="select-stub"><slot /></div>',
};

const SelectItemStub = {
  props: ['value'],
  template: '<div class="select-item-stub" :data-value="value"><slot /></div>',
};

const MoreActionsMenuStub = {
  template: '<div class="more-actions-stub"><slot name="menu" :close="() => {}" /></div>',
};

describe('Batch 2 Pillar 1 Agent user profile binding & managed node protection', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    setLocale('zh-CN');
  });

  afterEach(() => {
    while (wrappers.length > 0) {
      wrappers.pop()?.unmount();
    }
  });

  it('protects Agent-managed nodes on ManualNodeCard and emits open-agent instead of edit/delete', async () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'agent:ib1:u1',
          name: 'Tokyo Edge · alice',
          url: 'vless://11111111-1111-1111-1111-111111111111@jp.example.com:443#Tokyo',
          enabled: true,
          source: 'agent',
          tags: ['Agent', 'VLESS'],
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    wrappers.push(wrapper);

    expect(wrapper.find('[data-testid="manual-node-agent-badge"]').text()).toContain('Agent 托管');
    const openBtn = wrapper.find('[data-testid="manual-node-open-agent-btn"]');
    expect(openBtn.exists()).toBe(true);
    expect(wrapper.find('button[aria-label="编辑"]').exists()).toBe(false);
    expect(wrapper.find('button[aria-label="删除"]').exists()).toBe(false);

    await openBtn.trigger('click');
    expect(wrapper.emitted('open-agent')).toHaveLength(1);
  });

  it('shows read-only banner and disables save/inputs in ManualNodeEditModal for agent-managed nodes', async () => {
    const wrapper = mount(ManualNodeEditModal, {
      props: {
        show: true,
        isNew: false,
        editingNode: {
          id: 'agent:ib1:u1',
          name: 'Managed Node',
          url: 'vless://11111111-1111-1111-1111-111111111111@jp.example.com:443#Managed',
          enabled: true,
          source: 'agent',
          tags: ['Agent'],
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Button: ButtonStub,
        },
      },
    });
    wrappers.push(wrapper);

    const banner = wrapper.find('[data-testid="manual-node-agent-readonly-banner"]');
    expect(banner.exists()).toBe(true);
    expect(banner.text()).toContain('Agent Hub');
    expect(wrapper.find('#node-name').attributes('disabled')).toBeDefined();
    expect(wrapper.find('#node-url').attributes('disabled')).toBeDefined();

    const confirmBtn = wrapper.findAll('button').find((b) => b.text().includes('确认'));
    expect(confirmBtn).toBeTruthy();
    expect(confirmBtn?.attributes('disabled')).toBeDefined();

    await banner.find('button').trigger('click');
    expect(wrapper.emitted('open-agent')).toHaveLength(1);
  });

  it('excludes agent-managed nodes from buildDedupPlan removal and ManualNodeBatchRenameModal', async () => {
    const sharedUrl = 'vless://11111111-1111-1111-1111-111111111111@jp.example.com:443#Dup';
    const agentNode = { id: 'agent:ib1:u1', name: 'Agent Node', url: sharedUrl, enabled: true, source: 'agent', tags: [] };
    const manualNode = {
      id: 'manual-dup-1',
      name: 'Manual Dup With Long Name And Tags',
      url: sharedUrl,
      enabled: true,
      tags: ['HK', 'CDN'],
      notes: 'manual note',
      colorTag: 'red',
    };
    const plan = buildDedupPlan([manualNode, agentNode]);
    expect(plan.removeNodes.map((n) => n.id)).toEqual(['manual-dup-1']);

    const wrapper = mount(ManualNodeBatchRenameModal, {
      props: {
        show: true,
        manualNodes: [agentNode, manualNode],
        filteredNodes: [agentNode, manualNode],
        selectedNodeIds: new Set(['agent:ib1:u1', 'manual-dup-1']),
        initialScope: 'selected',
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
          Button: ButtonStub,
        },
      },
    });
    wrappers.push(wrapper);

    await wrapper.find('[data-testid="batch-rename-prefix-input"]').setValue('PRE-');
    await flushPromises();
    await wrapper.find('[data-testid="batch-rename-apply-btn"]').trigger('click');

    const emitted = wrapper.emitted('confirm');
    expect(emitted).toBeTruthy();
    const updates = emitted[0][0];
    expect(updates.map((u) => u.id)).toEqual(['manual-dup-1']);
  });

  it('displays dedicated subscription action and bound profile badge in UserListTab', async () => {
    const user = {
      id: 'usr-1',
      email: 'alice@example.com',
      enable: true,
      expiryTime: 0,
      totalGB: 0,
      up: 0,
      down: 0,
      subSync: true,
      inboundIds: ['ib-1'],
      links: [],
    };
    const wrapper = mount(UserListTab, {
      props: {
        users: [user],
        inbounds: [],
        workers: [],
        boundProfileMap: {
          'usr-1': { id: 'prof-1', name: 'Alice Sub', linkId: 'alice-sub' },
        },
      },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
          Switch: SwitchStub,
          MoreActionsMenu: MoreActionsMenuStub,
          Dialog: PassThroughStub,
          DialogContent: PassThroughStub,
          DialogHeader: PassThroughStub,
          DialogTitle: PassThroughStub,
          DialogFooter: PassThroughStub,
        },
      },
    });
    wrappers.push(wrapper);

    expect(wrapper.find('[data-testid="user-bound-profile-badge"]').text()).toContain('Alice Sub');
    await wrapper.find('[data-testid="user-dedicated-sub-btn"]').trigger('click');
    expect(wrapper.emitted('open-subscription')?.[0]?.[0]).toMatchObject({ id: 'usr-1' });
  });

  it('renders Agent user binding selector in ProfileForm and badges on ProfileCard', async () => {
    const profile = {
      id: 'prof-agent',
      name: 'Alice VIP',
      enabled: true,
      isPublic: false,
      downloadCount: 3,
      subscriptions: [],
      manualNodes: [],
      subProfiles: [],
      agentUserId: 'usr-1',
      agentAutoSync: true,
      agentUserEmail: 'alice@example.com',
      agentUserEnabled: true,
      agentUserNodeCount: 4,
    };

    const cardWrapper = mount(ProfileCard, {
      props: { profile },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    wrappers.push(cardWrapper);

    expect(cardWrapper.find('[data-testid="profile-agent-user-badge"]').text()).toContain('alice@example.com');
    expect(cardWrapper.find('[data-testid="profile-agent-nodes-badge"]').text()).toContain('4');

    const formWrapper = mount(ProfileForm, {
      props: {
        localProfile: { ...profile },
        activeSection: 'basic',
        uiText: {},
        agentUsers: [
          {
            id: 'usr-1',
            email: 'alice@example.com',
            enable: true,
            expiryTime: 0,
            totalGB: 0,
            up: 0,
            down: 0,
            subSync: true,
            inboundIds: [],
            createdAt: '',
          },
        ],
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
        stubs: {
          Select: SelectStub,
          SelectTrigger: PassThroughStub,
          SelectValue: PassThroughStub,
          SelectContent: PassThroughStub,
          SelectItem: SelectItemStub,
          Switch: SwitchStub,
          Checkbox: SwitchStub,
          ConfirmPopover: PassThroughStub,
          TagInput: PassThroughStub,
          TransformSchemeEditor: PassThroughStub,
          OperatorChain: PassThroughStub,
        },
      },
    });
    wrappers.push(formWrapper);

    expect(formWrapper.find('[data-testid="profile-agent-user-binding"]').exists()).toBe(true);
    const selectComp = formWrapper.findComponent(SelectStub);
    await selectComp.vm.$emit('update:modelValue', '__none__');
    const emitted = formWrapper.emitted('update:localProfile');
    expect(emitted).toBeTruthy();
    expect(emitted[emitted.length - 1][0].agentUserId).toBe('');
  });
});
