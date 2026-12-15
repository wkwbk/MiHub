import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import { createI18n } from '@/i18n/index.js';
import HostTagsModal from '@/components/agents/modals/HostTagsModal.vue';
import * as agentApi from '@/lib/agent-api.js';

vi.mock('@/lib/agent-api.js', async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...actual,
    saveAgentWorkerTags: vi.fn(),
  };
});

const sampleWorkers = [
  { id: 'w-1', name: 'Node-A', region: 'US', tags: ['Relay'], publicHost: '1.1.1.1', online: true },
  { id: 'w-2', name: 'Node-B', region: 'JP', tags: [], publicHost: '2.2.2.2', online: true },
];

describe('HostTagsModal', () => {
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
    return mount(HostTagsModal, {
      attachTo: document.body,
      props,
      global: {
        plugins: [createI18n({ initialLocale: 'zh-CN' })],
      },
    });
  }

  it('adds, prevents case-insensitive duplicates, renames, reorders, toggles multi-tag assignments, and saves', async () => {
    const updatedWorkers = [
      { ...sampleWorkers[0], tags: ['Exit', 'Edge'] },
      { ...sampleWorkers[1], tags: ['Exit'] },
    ];
    vi.mocked(agentApi.saveAgentWorkerTags).mockResolvedValueOnce({
      success: true,
      tags: ['Exit', 'Edge'],
      workers: updatedWorkers,
    });

    wrapper = mountModal({
      show: true,
      tags: ['Relay'],
      workers: sampleWorkers,
    });
    await flushPromises();
    await nextTick();

    // Case-insensitive duplicate blocked
    const newInput = document.body.querySelector('[data-testid="host-tags-new-input"]');
    expect(newInput).toBeTruthy();
    newInput.value = 'relay';
    newInput.dispatchEvent(new Event('input'));
    await nextTick();
    document.body.querySelector('[data-testid="host-tags-add-btn"]').click();
    await nextTick();
    expect(document.body.querySelector('[data-testid="host-tags-error"]')).toBeTruthy();

    // Add a new tag "Exit"
    newInput.value = 'Exit';
    newInput.dispatchEvent(new Event('input'));
    await nextTick();
    document.body.querySelector('[data-testid="host-tags-add-btn"]').click();
    await nextTick();
    expect(document.body.querySelector('[data-testid="host-tags-error"]')).toBeFalsy();

    let rows = Array.from(document.body.querySelectorAll('[data-testid="host-tags-row"]'));
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain('Relay');
    expect(rows[1].textContent).toContain('Exit');

    // Rename "Relay" -> "Edge" (should update w-1 assignment)
    rows[0].querySelector('[data-testid="host-tags-rename-btn"]').click();
    await nextTick();
    const renameInput = document.body.querySelector('[data-testid="host-tags-rename-input"]');
    renameInput.value = 'Edge';
    renameInput.dispatchEvent(new Event('input'));
    await nextTick();
    document.body.querySelector('[data-testid="host-tags-rename-confirm"]').click();
    await nextTick();

    // Move "Exit" up before "Edge"
    rows = Array.from(document.body.querySelectorAll('[data-testid="host-tags-row"]'));
    expect(rows[0].textContent).toContain('Edge');
    rows[1].querySelector('[data-testid="host-tags-move-up"]').click();
    await nextTick();

    rows = Array.from(document.body.querySelectorAll('[data-testid="host-tags-row"]'));
    expect(rows[0].textContent).toContain('Exit');
    expect(rows[1].textContent).toContain('Edge');

    // Assign "Exit" to both w-1 (multi-tag!) and w-2
    document.body.querySelector('[data-testid="host-tag-assign-w-1-Exit"]').click();
    document.body.querySelector('[data-testid="host-tag-assign-w-2-Exit"]').click();
    await nextTick();

    // Save
    document.body.querySelector('[data-testid="host-tags-save-btn"]').click();
    await flushPromises();
    await nextTick();

    expect(agentApi.saveAgentWorkerTags).toHaveBeenCalledWith({
      tags: ['Exit', 'Edge'],
      assignments: {
        'w-1': ['Exit', 'Edge'],
        'w-2': ['Exit'],
      },
    });
    expect(wrapper.emitted('saved')?.[0]?.[0]).toEqual({
      tags: ['Exit', 'Edge'],
      workers: updatedWorkers,
    });
    expect(wrapper.emitted('update:show')?.[0]).toEqual([false]);
  });

  it('prunes deleted tag from workers while preserving other tags and renders Wifi status icons', async () => {
    const multiTagWorkers = [
      { id: 'w-1', name: 'Node-A', region: 'US', tags: ['Relay', 'Exit'], publicHost: '1.1.1.1', online: true },
      { id: 'w-2', name: 'Node-B', region: 'JP', tags: ['Relay'], publicHost: '2.2.2.2', online: false },
    ];
    vi.mocked(agentApi.saveAgentWorkerTags).mockResolvedValueOnce({
      success: true,
      tags: ['Exit'],
      workers: [
        { ...multiTagWorkers[0], tags: ['Exit'] },
        { ...multiTagWorkers[1], tags: [] },
      ],
    });

    wrapper = mountModal({
      show: true,
      tags: ['Relay', 'Exit'],
      workers: multiTagWorkers,
    });
    await flushPromises();
    await nextTick();

    const assignments = document.body.querySelector('[data-testid="host-tags-assignments"]');
    expect(assignments.querySelectorAll('[data-testid="host-status-online-icon"]')).toHaveLength(1);
    expect(assignments.querySelectorAll('[data-testid="host-status-offline-icon"]')).toHaveLength(1);
    expect(assignments.querySelectorAll('.rounded-full')).toHaveLength(0);

    const rows = Array.from(document.body.querySelectorAll('[data-testid="host-tags-row"]'));
    rows[0].querySelector('[data-testid="host-tags-delete-btn"]').click();
    await nextTick();

    const remainingRows = Array.from(document.body.querySelectorAll('[data-testid="host-tags-row"]'));
    expect(remainingRows).toHaveLength(1);
    expect(remainingRows[0].textContent).toContain('Exit');

    document.body.querySelector('[data-testid="host-tags-save-btn"]').click();
    await flushPromises();

    expect(agentApi.saveAgentWorkerTags).toHaveBeenCalledWith({
      tags: ['Exit'],
      assignments: {
        'w-1': ['Exit'],
        'w-2': [],
      },
    });
  });
});
