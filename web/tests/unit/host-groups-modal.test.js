import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from '@/i18n/index.js';
import HostGroupsModal from '@/components/agents/modals/HostGroupsModal.vue';
import * as agentApi from '@/lib/agent-api.js';

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    saveAgentWorkerGroups: vi.fn(),
  };
});

const sampleWorkers = [
  { id: 'w-1', name: 'Node-A', region: 'US', group: 'Relay', publicHost: '1.1.1.1', online: true },
  { id: 'w-2', name: 'Node-B', region: 'JP', group: '', publicHost: '2.2.2.2', online: true },
];

describe('HostGroupsModal', () => {
  let wrapper = null;

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
    vi.clearAllMocks();
  });

  function mountModal(props) {
    return mount(HostGroupsModal, {
      attachTo: document.body,
      props,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
  }

  it('adds, renames, reorders, deletes groups and saves updated assignments', async () => {
    const updatedWorkers = [
      { ...sampleWorkers[0], group: 'Edge' },
      { ...sampleWorkers[1], group: 'Exit' },
    ];
    vi.mocked(agentApi.saveAgentWorkerGroups).mockResolvedValueOnce({
      success: true,
      groups: ['Exit', 'Edge'],
      workers: updatedWorkers,
    });

    wrapper = mountModal({
      show: true,
      groups: ['Relay'],
      workers: sampleWorkers,
    });
    await flushPromises();
    await nextTick();

    // Add a new group "Exit"
    const newInput = document.body.querySelector('[data-testid="host-groups-new-input"]');
    expect(newInput).toBeTruthy();
    newInput.value = 'Exit';
    newInput.dispatchEvent(new Event('input'));
    await nextTick();
    document.body.querySelector('[data-testid="host-groups-add-btn"]').click();
    await nextTick();

    let rows = Array.from(document.body.querySelectorAll('[data-testid="host-groups-row"]'));
    expect(rows.map((r) => r.textContent)).toHaveLength(2);
    expect(rows[0].textContent).toContain('Relay');
    expect(rows[1].textContent).toContain('Exit');

    // Rename "Relay" -> "Edge" (should also update w-1 assignment)
    rows[0].querySelector('[data-testid="host-groups-rename-btn"]').click();
    await nextTick();
    const renameInput = document.body.querySelector('[data-testid="host-groups-rename-input"]');
    renameInput.value = 'Edge';
    renameInput.dispatchEvent(new Event('input'));
    await nextTick();
    document.body.querySelector('[data-testid="host-groups-rename-confirm"]').click();
    await nextTick();

    // Move "Exit" up before "Edge"
    rows = Array.from(document.body.querySelectorAll('[data-testid="host-groups-row"]'));
    expect(rows[0].textContent).toContain('Edge');
    rows[1].querySelector('[data-testid="host-groups-move-up"]').click();
    await nextTick();

    rows = Array.from(document.body.querySelectorAll('[data-testid="host-groups-row"]'));
    expect(rows[0].textContent).toContain('Exit');
    expect(rows[1].textContent).toContain('Edge');

    // Assign w-2 to "Exit" via Select
    const w2Trigger = document.body.querySelector('[data-testid="host-group-assign-w-2"]');
    w2Trigger.dispatchEvent(new PointerEvent('pointerdown', { button: 0, ctrlKey: false, bubbles: true }));
    await flushPromises();
    await nextTick();
    const options = Array.from(document.body.querySelectorAll('[role="option"]'));
    const exitOption = options.find((el) => el.textContent?.trim() === 'Exit');
    expect(exitOption).toBeTruthy();
    exitOption.click();
    await flushPromises();
    await nextTick();

    // Save
    document.body.querySelector('[data-testid="host-groups-save-btn"]').click();
    await flushPromises();
    await nextTick();

    expect(agentApi.saveAgentWorkerGroups).toHaveBeenCalledWith({
      groups: ['Exit', 'Edge'],
      assignments: {
        'w-1': 'Edge',
        'w-2': 'Exit',
      },
    });
    expect(wrapper.emitted('saved')?.[0]?.[0]).toEqual({
      groups: ['Exit', 'Edge'],
      workers: updatedWorkers,
    });
    expect(wrapper.emitted('update:show')?.[0]).toEqual([false]);
  });

  it('clears host assignment when a group is deleted', async () => {
    vi.mocked(agentApi.saveAgentWorkerGroups).mockResolvedValueOnce({
      success: true,
      groups: [],
      workers: [
        { ...sampleWorkers[0], group: '' },
        { ...sampleWorkers[1], group: '' },
      ],
    });

    wrapper = mountModal({
      show: true,
      groups: ['Relay'],
      workers: sampleWorkers,
    });
    await flushPromises();
    await nextTick();

    document.body.querySelector('[data-testid="host-groups-delete-btn"]').click();
    await nextTick();
    expect(document.body.querySelector('[data-testid="host-groups-empty"]')).toBeTruthy();

    document.body.querySelector('[data-testid="host-groups-save-btn"]').click();
    await flushPromises();

    expect(agentApi.saveAgentWorkerGroups).toHaveBeenCalledWith({
      groups: [],
      assignments: {
        'w-1': '',
        'w-2': '',
      },
    });
  });
});
