import { readdirSync, readFileSync, statSync } from 'node:fs';
import { extname, join, relative, resolve } from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { flushPromises, mount } from '@vue/test-utils';
import { nextTick } from 'vue';
import DatePicker from '@/components/ui/DatePicker.vue';
import { setLocale } from '@/i18n/index.js';

const openDatePicker = async (trigger) => {
  await trigger.trigger('click');
  await flushPromises();
  await nextTick();
  await new Promise((resolve) => setTimeout(resolve, 10));
};

const pressSegmentKey = async (segmentEl, key) => {
  segmentEl.dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
  segmentEl.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
  await flushPromises();
  await nextTick();
};

describe('DatePicker UI component', () => {
  let wrapper = null;

  beforeEach(() => {
    setLocale('zh-CN');
  });

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount();
      wrapper = null;
    }
    document.body.innerHTML = '';
  });

  it('renders placeholder when empty, opens calendar popover, and selects a date', async () => {
    wrapper = mount(DatePicker, {
      attachTo: document.body,
      props: {
        modelValue: '2026-11-23',
        placeholder: '选择日期',
      },
    });

    const trigger = wrapper.find('[role="button"]');
    expect(trigger.text()).toContain('2026-11-23');
    expect(trigger.attributes('aria-expanded')).toBe('false');

    await openDatePicker(trigger);

    expect(trigger.attributes('aria-expanded')).toBe('true');
    const dialog = document.body.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog.textContent).toContain('2026年11月');

    const dayBtn = document.body.querySelector('[data-date="2026-11-28"]');
    expect(dayBtn).not.toBeNull();
    dayBtn.click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['2026-11-28']);
    expect(wrapper.emitted('change')?.[0]).toEqual(['2026-11-28']);
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();
  });

  it('supports month and year navigation via prev/next controls', async () => {
    wrapper = mount(DatePicker, {
      attachTo: document.body,
      props: {
        modelValue: '2026-11-23',
      },
    });

    await openDatePicker(wrapper.find('[role="button"]'));

    const dialog = document.body.querySelector('[role="dialog"]');
    const nextYearBtn = dialog.querySelector('button[aria-label="下一年"]');
    expect(nextYearBtn).not.toBeNull();
    nextYearBtn.click();
    await flushPromises();
    await nextTick();
    expect(dialog.textContent).toContain('2027年11月');

    const prevMonthBtn = dialog.querySelector('button[aria-label="上个月"]');
    expect(prevMonthBtn).not.toBeNull();
    prevMonthBtn.click();
    await flushPromises();
    await nextTick();
    expect(dialog.textContent).toContain('2027年10月');

    const targetDay = document.body.querySelector('[data-date="2027-10-15"]');
    expect(targetDay).not.toBeNull();
    targetDay.click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['2027-10-15']);
  });

  it('supports presets, inline clear button, and Escape / outside click dismissal', async () => {
    wrapper = mount(DatePicker, {
      attachTo: document.body,
      props: {
        modelValue: '2026-11-23',
        presets: [{ label: '固定日期', value: '2026-12-31' }],
      },
    });

    // Inline clear button clears without opening popover
    const clearBtn = wrapper.find('button[aria-label="清除"]');
    expect(clearBtn.exists()).toBe(true);
    await clearBtn.trigger('click');
    await nextTick();
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual(['']);
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();

    // Open and click preset
    await openDatePicker(wrapper.find('[role="button"]'));
    const dialog = document.body.querySelector('[role="dialog"]');
    const presetBtn = Array.from(dialog.querySelectorAll('button')).find((b) => b.textContent?.trim() === '固定日期');
    expect(presetBtn).toBeTruthy();
    presetBtn.click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual(['2026-12-31']);
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();

    // Reopen and close with Escape
    await openDatePicker(wrapper.find('[role="button"]'));
    expect(document.body.querySelector('[role="dialog"]')).not.toBeNull();
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await flushPromises();
    await nextTick();
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();

    // Reopen and close on outside pointerdown
    await openDatePicker(wrapper.find('[role="button"]'));
    document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 }));
    await flushPromises();
    await nextTick();
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();
  });

  it('supports showTime mode with 24h TimeField segments, live v-model typing, Arrow stepping, Confirm, and Now', async () => {
    wrapper = mount(DatePicker, {
      attachTo: document.body,
      props: {
        modelValue: '2026-12-14T09:05',
        showTime: true,
        'onUpdate:modelValue': (val) => {
          wrapper.setProps({ modelValue: val });
        },
      },
    });

    const trigger = wrapper.find('[role="button"]');
    expect(trigger.text()).toContain('2026-12-14 09:05');

    await openDatePicker(trigger);
    const dialog = document.body.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog.textContent).toContain('时间');
    expect(dialog.textContent).toContain('此刻');
    expect(dialog.textContent).toContain('确定');

    // Selecting a date keeps current time and keeps dialog open
    const dayBtn = document.body.querySelector('[data-date="2026-12-20"]');
    expect(dayBtn).not.toBeNull();
    dayBtn.click();
    await flushPromises();
    await nextTick();

    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['2026-12-20T09:05']);
    expect(document.body.querySelector('[role="dialog"]')).not.toBeNull();

    const hourSeg = dialog.querySelector('[data-testid="datepicker-hour-segment"]');
    const minuteSeg = dialog.querySelector('[data-testid="datepicker-minute-segment"]');
    expect(hourSeg).not.toBeNull();
    expect(minuteSeg).not.toBeNull();

    // Type two-digit hour '18' via keydown without getting locked at '01'
    await pressSegmentKey(hourSeg, '1');
    await pressSegmentKey(hourSeg, '8');
    expect(hourSeg.textContent?.trim()).toBe('18');
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['2026-12-20T18:05']);

    // Type two-digit minute '45'
    await pressSegmentKey(minuteSeg, '4');
    await pressSegmentKey(minuteSeg, '5');
    expect(minuteSeg.textContent?.trim()).toBe('45');
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['2026-12-20T18:45']);

    // ArrowUp / ArrowDown stepping
    await pressSegmentKey(hourSeg, 'ArrowUp');
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['2026-12-20T19:45']);
    await pressSegmentKey(minuteSeg, 'ArrowDown');
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual(['2026-12-20T19:44']);

    // Click confirm button closes popover
    const confirmBtn = dialog.querySelector('[data-testid="datepicker-confirm-btn"]');
    expect(confirmBtn).not.toBeNull();
    confirmBtn.click();
    await flushPromises();
    await nextTick();
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();

    // Reopen and click Now ("此刻")
    await openDatePicker(trigger);
    const reopened = document.body.querySelector('[role="dialog"]');
    const nowBtn = Array.from(reopened.querySelectorAll('button')).find((b) => b.textContent?.trim() === '此刻');
    expect(nowBtn).toBeTruthy();
    nowBtn.click();
    await flushPromises();
    await nextTick();
    expect(wrapper.emitted('update:modelValue')?.at(-1)?.[0]).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/);
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();
  });

  it('switches DatePicker calendar heading and showTime labels cleanly when locale changes to en-US', async () => {
    setLocale('en-US');
    wrapper = mount(DatePicker, {
      attachTo: document.body,
      props: {
        modelValue: '',
        showTime: true,
      },
    });

    const trigger = wrapper.find('[role="button"]');
    expect(trigger.text()).toContain('Select date & time');

    await openDatePicker(trigger);
    const dialog = document.body.querySelector('[role="dialog"]');
    expect(dialog).not.toBeNull();
    expect(dialog.textContent).toMatch(/[A-Z][a-z]+ \d{4}/);
    expect(dialog.textContent).toContain('Time');
    expect(dialog.textContent).toContain('Now');
    expect(dialog.textContent).toContain('OK');
    expect(dialog.textContent).toContain('Clear');
  });

  it('enforces unified DatePicker usage with zero native date/datetime-local inputs across web/src', () => {
    const webRoot = resolve(__dirname, '../..');
    const srcDir = resolve(webRoot, 'src');
    const violations = [];
    const nativeDateRe = /<(?:input|Input)\b[^>]*\btype\s*=\s*["'](?:date|datetime-local)["']/gi;

    const walk = (dir) => {
      for (const entry of readdirSync(dir)) {
        const full = join(dir, entry);
        if (statSync(full).isDirectory()) {
          walk(full);
          continue;
        }
        const ext = extname(full);
        if (ext !== '.vue' && ext !== '.ts') continue;
        const content = readFileSync(full, 'utf8');
        const matches = content.match(nativeDateRe);
        if (matches && matches.length > 0) {
          violations.push(`${relative(webRoot, full).replaceAll('\\', '/')}: ${matches.join(', ')}`);
        }
      }
    };

    walk(srcDir);
    expect(violations).toEqual([]);
  });
});
