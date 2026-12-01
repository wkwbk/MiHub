<script setup lang="ts">
import { computed, ref } from 'vue';
import { Calendar, ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight, X } from '@lucide/vue';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { useI18n } from '@/i18n/index.js';
import { cn } from '@/lib/utils.js';

type DatePickerSize = 'xs' | 'sm' | 'md' | 'lg';

interface DatePreset {
  label: string;
  value?: string | (() => string);
  days?: number;
  months?: number;
  years?: number;
}

interface DayCell {
  day: number;
  value: string;
  inCurrentMonth: boolean;
  isToday: boolean;
  isSelected: boolean;
  disabled: boolean;
}

const { t } = useI18n();

const props = withDefaults(
  defineProps<{
    modelValue?: string | null;
    placeholder?: string;
    disabled?: boolean;
    clearable?: boolean;
    size?: DatePickerSize;
    min?: string;
    max?: string;
    presets?: DatePreset[];
    triggerClass?: string;
    popoverClass?: string;
    id?: string;
    ariaLabel?: string;
  }>(),
  {
    modelValue: '',
    placeholder: '',
    disabled: false,
    clearable: true,
    size: 'md',
    min: '',
    max: '',
    presets: () => [],
    triggerClass: '',
    popoverClass: '',
    id: undefined,
    ariaLabel: undefined,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  change: [value: string];
}>();

const isOpen = ref(false);
const viewMode = ref<'days' | 'months' | 'years'>('days');

const sizeClasses: Record<DatePickerSize, string> = {
  xs: 'h-7 px-2 text-xs rounded-md gap-1.5',
  sm: 'h-8 px-2.5 text-xs rounded-md gap-2',
  md: 'h-9 px-3 text-sm rounded-md gap-2',
  lg: 'h-10 px-3.5 text-sm rounded-md gap-2',
};

const currentSizeClass = computed(() => sizeClasses[props.size] || sizeClasses.md);

const DATE_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

const pad2 = (n: number) => String(n).padStart(2, '0');

const formatDateStr = (year: number, month: number, day: number) => `${year}-${pad2(month)}-${pad2(day)}`;

const parseDateStr = (value: string | null | undefined) => {
  if (!value || typeof value !== 'string') return null;
  const match = DATE_RE.exec(value.trim());
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(year, month - 1, day);
  if (date.getFullYear() !== year || date.getMonth() !== month - 1 || date.getDate() !== day) {
    return null;
  }
  return { year, month, day };
};

const getTodayParts = () => {
  const now = new Date();
  return {
    year: now.getFullYear(),
    month: now.getMonth() + 1,
    day: now.getDate(),
  };
};

const todayStr = computed(() => {
  const { year, month, day } = getTodayParts();
  return formatDateStr(year, month, day);
});

const parsedValue = computed(() => parseDateStr(props.modelValue));
const initialParts = parsedValue.value || getTodayParts();
const viewYear = ref(initialParts.year);
const viewMonth = ref(initialParts.month); // 1 - 12

const weekdayLabels = computed(() => t('datePicker.weekdaysShort').split(','));
const monthLabels = computed(() => t('datePicker.monthsShort').split(','));

const yearGridStart = computed(() => Math.floor(viewYear.value / 12) * 12);

const yearGrid = computed(() => {
  const start = yearGridStart.value;
  return Array.from({ length: 12 }, (_, idx) => start + idx);
});

const headerTitle = computed(() => {
  if (viewMode.value === 'years') {
    const start = yearGridStart.value;
    return `${start} - ${start + 11}`;
  }
  if (viewMode.value === 'months') {
    return t('datePicker.yearTitle', { year: viewYear.value });
  }
  return t('datePicker.yearMonthTitle', {
    year: viewYear.value,
    month: monthLabels.value[viewMonth.value - 1],
  });
});

const isDateDisabled = (dateStr: string) => {
  if (props.min && dateStr < props.min) return true;
  if (props.max && dateStr > props.max) return true;
  return false;
};

const calendarDays = computed<DayCell[]>(() => {
  const year = viewYear.value;
  const month = viewMonth.value;
  const firstDayOfMonth = new Date(year, month - 1, 1);
  // Monday = 0 ... Sunday = 6
  const startOffset = (firstDayOfMonth.getDay() + 6) % 7;
  const daysInMonth = new Date(year, month, 0).getDate();
  const prevMonthDate = new Date(year, month - 1, 0);
  const daysInPrevMonth = prevMonthDate.getDate();
  const prevYear = prevMonthDate.getFullYear();
  const prevMonth = prevMonthDate.getMonth() + 1;

  const nextMonthDate = new Date(year, month, 1);
  const nextYear = nextMonthDate.getFullYear();
  const nextMonth = nextMonthDate.getMonth() + 1;

  const cells: DayCell[] = [];

  for (let i = startOffset - 1; i >= 0; i--) {
    const day = daysInPrevMonth - i;
    const value = formatDateStr(prevYear, prevMonth, day);
    cells.push({
      day,
      value,
      inCurrentMonth: false,
      isToday: value === todayStr.value,
      isSelected: value === props.modelValue,
      disabled: isDateDisabled(value),
    });
  }

  for (let day = 1; day <= daysInMonth; day++) {
    const value = formatDateStr(year, month, day);
    cells.push({
      day,
      value,
      inCurrentMonth: true,
      isToday: value === todayStr.value,
      isSelected: value === props.modelValue,
      disabled: isDateDisabled(value),
    });
  }

  const remaining = 42 - cells.length;
  for (let day = 1; day <= remaining; day++) {
    const value = formatDateStr(nextYear, nextMonth, day);
    cells.push({
      day,
      value,
      inCurrentMonth: false,
      isToday: value === todayStr.value,
      isSelected: value === props.modelValue,
      disabled: isDateDisabled(value),
    });
  }

  return cells;
});

const displayPlaceholder = computed(() => props.placeholder || t('datePicker.placeholder'));
const hasValue = computed(() => Boolean(parsedValue.value));

const syncViewToValue = () => {
  const target = parsedValue.value || getTodayParts();
  viewYear.value = target.year;
  viewMonth.value = target.month;
  viewMode.value = 'days';
};

const handleOpenChange = (nextOpen: boolean) => {
  if (props.disabled) {
    isOpen.value = false;
    return;
  }
  if (nextOpen) {
    syncViewToValue();
    isOpen.value = true;
  } else {
    isOpen.value = false;
    viewMode.value = 'days';
  }
};

const emitValue = (value: string, shouldClose = true) => {
  emit('update:modelValue', value);
  emit('change', value);
  if (shouldClose) {
    handleOpenChange(false);
  }
};

const selectDay = (cell: DayCell) => {
  if (!cell || cell.disabled) return;
  emitValue(cell.value, true);
};

const selectToday = () => {
  if (isDateDisabled(todayStr.value)) return;
  emitValue(todayStr.value, true);
};

const clearValue = () => {
  if (props.disabled || !props.modelValue) return;
  emit('update:modelValue', '');
  emit('change', '');
  handleOpenChange(false);
};

const resolvePresetValue = (preset: DatePreset) => {
  if (!preset) return '';
  if (typeof preset.value === 'function') return preset.value();
  if (typeof preset.value === 'string') return preset.value;
  const now = new Date();
  if (typeof preset.days === 'number') {
    now.setDate(now.getDate() + preset.days);
  } else if (typeof preset.months === 'number') {
    now.setMonth(now.getMonth() + preset.months);
  } else if (typeof preset.years === 'number') {
    now.setFullYear(now.getFullYear() + preset.years);
  }
  return formatDateStr(now.getFullYear(), now.getMonth() + 1, now.getDate());
};

const selectPreset = (preset: DatePreset) => {
  const value = resolvePresetValue(preset);
  if (!value || isDateDisabled(value)) return;
  emitValue(value, true);
};

const shiftMonth = (delta: number) => {
  const next = new Date(viewYear.value, viewMonth.value - 1 + delta, 1);
  viewYear.value = next.getFullYear();
  viewMonth.value = next.getMonth() + 1;
};

const shiftYear = (delta: number) => {
  viewYear.value += delta;
};

const handlePrevPrimary = () => {
  if (viewMode.value === 'days') shiftMonth(-1);
  else if (viewMode.value === 'months') shiftYear(-1);
  else shiftYear(-12);
};

const handleNextPrimary = () => {
  if (viewMode.value === 'days') shiftMonth(1);
  else if (viewMode.value === 'months') shiftYear(1);
  else shiftYear(12);
};

const handleHeaderTitleClick = () => {
  if (viewMode.value === 'days') viewMode.value = 'months';
  else if (viewMode.value === 'months') viewMode.value = 'years';
};

const selectMonth = (monthIndex: number) => {
  viewMonth.value = monthIndex + 1;
  viewMode.value = 'days';
};

const selectYear = (year: number) => {
  viewYear.value = year;
  viewMode.value = 'months';
};

const handleTriggerKeydown = (event: KeyboardEvent) => {
  if (props.disabled) return;
  if (event.key === 'Enter' || event.key === ' ' || event.key === 'ArrowDown') {
    event.preventDefault();
    if (!isOpen.value) handleOpenChange(true);
  } else if (event.key === 'Tab' && isOpen.value) {
    handleOpenChange(false);
  }
};

const getDayCellClasses = (cell: DayCell) => {
  if (cell.disabled) {
    return 'cursor-not-allowed opacity-30 text-fg-subtle';
  }
  if (cell.isSelected) {
    return 'bg-accent text-accent-fg font-semibold shadow-xs';
  }
  if (cell.isToday) {
    return 'ring-1 ring-inset ring-line-strong text-fg font-semibold hover:bg-hover';
  }
  if (!cell.inCurrentMonth) {
    return 'text-fg-subtle/45 hover:bg-hover/60 hover:text-fg-muted';
  }
  return 'text-fg hover:bg-hover';
};
</script>

<template>
  <div class="relative w-full">
    <Popover :open="isOpen" @update:open="handleOpenChange">
      <PopoverTrigger :disabled="disabled" as-child>
        <div
          :id="id"
          :aria-disabled="disabled || undefined"
          :aria-expanded="isOpen"
          :aria-label="ariaLabel || displayPlaceholder"
          :class="
            cn(
              'flex w-full items-center justify-between border bg-inset text-left text-fg shadow-none transition-colors duration-200 focus-visible:outline-none select-none',
              currentSizeClass,
              isOpen ? 'border-line-strong' : 'border-line hover:border-line-strong focus-visible:border-line-strong',
              disabled ? 'cursor-not-allowed opacity-50' : 'cursor-pointer',
              triggerClass,
            )
          "
          :tabindex="disabled ? -1 : 0"
          role="button"
          @keydown="handleTriggerKeydown"
        >
          <span :class="hasValue ? 'font-mono text-fg tabular-nums' : 'text-fg-subtle'" class="min-w-0 flex-1 truncate">
            {{ hasValue ? (modelValue ?? '') : displayPlaceholder }}
          </span>

          <span class="flex items-center gap-1 shrink-0">
            <button
              v-if="clearable && hasValue && !disabled"
              :aria-label="t('datePicker.clear')"
              :title="t('datePicker.clear')"
              class="flex h-4 w-4 items-center justify-center rounded text-fg-subtle hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click.stop="clearValue"
              @pointerdown.stop
            >
              <X class="h-3 w-3" />
            </button>
            <Calendar
              :class="isOpen ? 'text-fg' : 'text-fg-muted'"
              class="h-3.5 w-3.5 shrink-0 transition-colors duration-200"
            />
          </span>
        </div>
      </PopoverTrigger>

      <PopoverContent
        align="start"
        :aria-label="ariaLabel || t('datePicker.dialogLabel')"
        :class="cn('w-[min(280px,calc(100vw-16px))] rounded-lg p-3 select-none', popoverClass)"
        :collision-padding="8"
        :side-offset="6"
        role="dialog"
      >
        <!-- Header -->
        <div class="mb-2.5 flex items-center justify-between gap-1">
          <div class="flex items-center gap-0.5">
            <button
              v-if="viewMode === 'days'"
              :aria-label="t('datePicker.prevYear')"
              class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="shiftYear(-1)"
            >
              <ChevronsLeft class="h-3.5 w-3.5" />
            </button>
            <button
              :aria-label="viewMode === 'days' ? t('datePicker.prevMonth') : t('datePicker.prevYear')"
              class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="handlePrevPrimary"
            >
              <ChevronLeft class="h-3.5 w-3.5" />
            </button>
          </div>

          <button
            :class="viewMode === 'years' ? 'cursor-default' : 'hover:bg-hover cursor-pointer'"
            class="rounded-md px-2 py-1 text-xs font-semibold text-fg transition-colors tabular-nums"
            type="button"
            @click="handleHeaderTitleClick"
          >
            {{ headerTitle }}
          </button>

          <div class="flex items-center gap-0.5">
            <button
              :aria-label="viewMode === 'days' ? t('datePicker.nextMonth') : t('datePicker.nextYear')"
              class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="handleNextPrimary"
            >
              <ChevronRight class="h-3.5 w-3.5" />
            </button>
            <button
              v-if="viewMode === 'days'"
              :aria-label="t('datePicker.nextYear')"
              class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg transition-colors"
              type="button"
              @click="shiftYear(1)"
            >
              <ChevronsRight class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <!-- Days View -->
        <template v-if="viewMode === 'days'">
          <div class="mb-1 grid grid-cols-7 text-center">
            <span v-for="dayName in weekdayLabels" :key="dayName" class="py-1 text-[11px] font-medium text-fg-subtle">
              {{ dayName }}
            </span>
          </div>

          <div class="grid grid-cols-7 gap-0.5">
            <button
              v-for="cell in calendarDays"
              :key="cell.value"
              :aria-current="cell.isToday ? 'date' : undefined"
              :aria-pressed="cell.isSelected"
              :class="getDayCellClasses(cell)"
              :data-date="cell.value"
              :disabled="cell.disabled"
              class="flex h-8 w-full items-center justify-center rounded-md text-xs tabular-nums transition-colors duration-100"
              type="button"
              @click="selectDay(cell)"
            >
              {{ cell.day }}
            </button>
          </div>
        </template>

        <!-- Months View -->
        <div v-else-if="viewMode === 'months'" class="grid grid-cols-3 gap-1.5 py-1">
          <button
            v-for="(label, idx) in monthLabels"
            :key="idx"
            :class="[
              parsedValue && parsedValue.year === viewYear && parsedValue.month === idx + 1
                ? 'bg-accent text-accent-fg font-semibold'
                : viewMonth === idx + 1
                  ? 'ring-1 ring-inset ring-line-strong text-fg font-medium hover:bg-hover'
                  : 'text-fg-muted hover:bg-hover hover:text-fg',
            ]"
            class="flex h-9 items-center justify-center rounded-md text-xs transition-colors"
            type="button"
            @click="selectMonth(idx)"
          >
            {{ label }}
          </button>
        </div>

        <!-- Years View -->
        <div v-else class="grid grid-cols-3 gap-1.5 py-1">
          <button
            v-for="year in yearGrid"
            :key="year"
            :class="[
              parsedValue && parsedValue.year === year
                ? 'bg-accent text-accent-fg font-semibold'
                : viewYear === year
                  ? 'ring-1 ring-inset ring-line-strong text-fg font-medium hover:bg-hover'
                  : 'text-fg-muted hover:bg-hover hover:text-fg',
            ]"
            class="flex h-9 items-center justify-center rounded-md text-xs tabular-nums transition-colors"
            type="button"
            @click="selectYear(year)"
          >
            {{ year }}
          </button>
        </div>

        <!-- Optional Quick Presets -->
        <div
          v-if="presets.length > 0 && viewMode === 'days'"
          class="mt-2.5 flex flex-wrap items-center gap-1.5 border-t border-line-subtle pt-2.5"
        >
          <button
            v-for="(preset, idx) in presets"
            :key="idx"
            class="rounded-md border border-line-subtle bg-hover/50 px-2 py-1 text-[11px] font-medium text-fg-muted hover:border-line hover:bg-active hover:text-fg transition-colors"
            type="button"
            @click="selectPreset(preset)"
          >
            {{ preset.label }}
          </button>
        </div>

        <!-- Footer -->
        <div class="mt-2.5 flex items-center justify-between border-t border-line-subtle pt-2">
          <button
            v-if="clearable"
            :disabled="!hasValue"
            class="rounded-md px-2 py-1 text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-35 transition-colors"
            type="button"
            @click="clearValue"
          >
            {{ t('datePicker.clear') }}
          </button>
          <span v-else />

          <button
            :disabled="isDateDisabled(todayStr)"
            class="rounded-md px-2 py-1 text-xs font-medium text-fg hover:bg-hover disabled:cursor-not-allowed disabled:opacity-35 transition-colors"
            type="button"
            @click="selectToday"
          >
            {{ t('datePicker.today') }}
          </button>
        </div>
      </PopoverContent>
    </Popover>
  </div>
</template>
