import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { createPinia, setActivePinia } from 'pinia';
import { createI18n, setLocale } from '@/i18n/index.js';
import ManualNodeCard from '@/components/nodes/ManualNodeCard.vue';
import ManualNodeEditModal from '@/components/modals/ManualNodeEditModal.vue';
import ManualNodeBatchRenameModal from '@/components/modals/ManualNodeBatchRenameModal.vue';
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

  it('treats all ManualNodeCard entries as standard editable manual nodes without agent:* special-casing', async () => {
    const wrapper = mount(ManualNodeCard, {
      props: {
        node: {
          id: 'manual-1',
          name: 'Tokyo Edge',
          url: 'vless://11111111-1111-1111-1111-111111111111@jp.example.com:443#Tokyo',
          enabled: true,
          tags: ['VLESS'],
        },
      },
      global: {
        plugins: [createPinia(), createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    wrappers.push(wrapper);

    expect(wrapper.find('[data-testid="manual-node-agent-badge"]').exists()).toBe(false);
    expect(wrapper.find('button[aria-label="编辑"]').exists()).toBe(true);
    expect(wrapper.find('button[aria-label="删除"]').exists()).toBe(true);
  });

  it('keeps ManualNodeEditModal editable without legacy agent-managed readonly lock', async () => {
    const wrapper = mount(ManualNodeEditModal, {
      props: {
        show: true,
        isNew: false,
        editingNode: {
          id: 'manual-1',
          name: 'Editable Node',
          url: 'vless://11111111-1111-1111-1111-111111111111@jp.example.com:443#Editable',
          enabled: true,
          tags: ['JP'],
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

    expect(wrapper.find('[data-testid="manual-node-agent-readonly-banner"]').exists()).toBe(false);
    expect(wrapper.find('#node-name').attributes('disabled')).toBeUndefined();
    expect(wrapper.find('#node-url').attributes('disabled')).toBeUndefined();
  });

  it('deduplicates and batch-renames manual nodes purely by score without agent:* exceptions', async () => {
    const sharedUrl = 'vless://11111111-1111-1111-1111-111111111111@jp.example.com:443#Dup';
    const richNode = {
      id: 'manual-rich-1',
      name: 'Manual Dup With Long Name And Tags',
      url: sharedUrl,
      enabled: true,
      tags: ['HK', 'CDN'],
      notes: 'manual note',
      colorTag: 'red',
    };
    const bareNode = { id: 'manual-bare-2', name: 'Dup', url: sharedUrl, enabled: true, tags: [] };
    const plan = buildDedupPlan([richNode, bareNode]);
    expect(plan.removeNodes.map((n) => n.id)).toEqual(['manual-bare-2']);

    const wrapper = mount(ManualNodeBatchRenameModal, {
      props: {
        show: true,
        manualNodes: [richNode, bareNode],
        filteredNodes: [richNode, bareNode],
        selectedNodeIds: new Set(['manual-rich-1', 'manual-bare-2']),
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
    expect(updates.map((u) => u.id)).toEqual(['manual-rich-1', 'manual-bare-2']);
  });

  it('renders soft legacy compat badge in ProfileForm and dual-mode badges on ProfileCard', async () => {
    const profile = {
      id: 'prof-agent',
      name: 'Alice VIP',
      enabled: true,
      isPublic: false,
      downloadCount: 3,
      subscriptions: [],
      manualNodes: [],
      subProfiles: [],
      selfHostedSource: { enabled: true, mode: 'all' },
      selfHostedNodeCount: 4,
      memberCount: 2,
      legacyBoundMemberId: 'usr-1',
    };

    const cardWrapper = mount(ProfileCard, {
      props: { profile },
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
    wrappers.push(cardWrapper);

    expect(cardWrapper.find('[data-testid="profile-member-count-badge"]').text()).toContain('成员 2');
    expect(cardWrapper.find('[data-testid="profile-self-hosted-badge"]').text()).toContain('自建 4');

    const formWrapper = mount(ProfileForm, {
      props: {
        localProfile: { ...profile },
        activeSection: 'basic',
        uiText: {},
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

    expect(formWrapper.find('[data-testid="profile-agent-user-binding"]').exists()).toBe(false);
    expect(formWrapper.find('[data-testid="profile-legacy-member-compat-badge"]').text()).toContain('usr-1');
  });
});
