<script lang="ts" setup>
import { computed, ref, shallowRef, watch } from 'vue';
import { CalendarDate, Time, getLocalTimeZone, today } from '@internationalized/date';
import { Calendar, ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight, Clock, X } from '@lucide/vue';
import {
  CalendarCell,
  CalendarCellTrigger,
  CalendarGrid,
  CalendarGridBody,
  CalendarGridHead,
  CalendarGridRow,
  CalendarHeadCell,
  CalendarHeader,
  CalendarHeading,
  CalendarNext,
  CalendarPrev,
  CalendarRoot,
  type DateValue,
  TimeFieldInput,
  TimeFieldRoot,
  type TimeValue,
} from 'reka-ui';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { useI18n } from '@/i18n/index.js';
import { cn } from '@/lib/cn.js';

type DatePickerSize = 'xs' | 'sm' | 'md' | 'lg';

interface DatePreset {
  label: string;
  value?: string | (() => string);
  days?: number;
  months?: number;
  years?: number;
}

const { t, locale } = useI18n();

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
    showTime?: boolean;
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
    showTime: false,
  },
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
  change: [value: string];
}>();

const isOpen = ref(false);

const sizeClasses: Record<DatePickerSize, string> = {
  xs: 'h-7 px-2 text-xs rounded-md gap-1.5',
  sm: 'h-8 px-2.5 text-xs rounded-md gap-2',
  md: 'h-9 px-3 text-sm rounded-md gap-2',
  lg: 'h-10 px-3.5 text-sm rounded-md gap-2',
};

const currentSizeClass = computed(() => sizeClasses[props.size] || sizeClasses.md);

const DATE_RE = /^(\d{4})-(\d{2})-(\d{2})(?:[T\s](\d{2}):(\d{2}))?$/;
const pad2 = (n: number) => String(n).padStart(2, '0');

const getTodayDate = () => today(getLocalTimeZone());
const getNowTime = () => {
  const now = new Date();
  return new Time(now.getHours(), now.getMinutes());
};

const parseModelValue = (value: string | null | undefined) => {
  if (!value || typeof value !== 'string') return null;
  const match = DATE_RE.exec(value.trim());
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const check = new Date(year, month - 1, day);
  if (check.getFullYear() !== year || check.getMonth() !== month - 1 || check.getDate() !== day) {
    return null;
  }
  const hasTime = match[4] !== undefined && match[5] !== undefined;
  const hour = hasTime ? Number(match[4]) : 0;
  const minute = hasTime ? Number(match[5]) : 0;
  if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return null;
  return {
    date: new CalendarDate(year, month, day),
    time: new Time(hour, minute),
    hasTime,
  };
};

const parseMinMax = (value?: string): CalendarDate | undefined => {
  if (!value) return undefined;
  return parseModelValue(value.slice(0, 10))?.date;
};

const parsedValue = computed(() => parseModelValue(props.modelValue));
const selectedDate = computed<DateValue | undefined>(() => parsedValue.value?.date);
const minDate = computed(() => parseMinMax(props.min));
const maxDate = computed(() => parseMinMax(props.max));

const calendarPlaceholder = shallowRef<DateValue>(parsedValue.value?.date ?? getTodayDate());
const timeValue = shallowRef<Time>(parsedValue.value?.hasTime ? parsedValue.value.time : getNowTime());

watch(parsedValue, (next) => {
  if (next?.date) {
    calendarPlaceholder.value = next.date;
  }
  if (next?.hasTime && (next.time.hour !== timeValue.value.hour || next.time.minute !== timeValue.value.minute)) {
    timeValue.value = next.time;
  }
});

const displayPlaceholder = computed(
  () => props.placeholder || (props.showTime ? t('datePicker.placeholderDateTime') : t('datePicker.placeholder')),
);
const hasValue = computed(() => Boolean(parsedValue.value));
const displayValue = computed(() => {
  if (!parsedValue.value) return '';
  const dateStr = parsedValue.value.date.toString();
  if (props.showTime) {
    return `${dateStr} ${pad2(parsedValue.value.time.hour)}:${pad2(parsedValue.value.time.minute)}`;
  }
  return dateStr;
});

const isDateOutOfBounds = (date: DateValue) => {
  if (minDate.value && date.compare(minDate.value) < 0) return true;
  if (maxDate.value && date.compare(maxDate.value) > 0) return true;
  return false;
};

const formatOutput = (date: DateValue, time: TimeValue = timeValue.value) => {
  const dateStr = date.toString();
  if (!props.showTime) return dateStr;
  return `${dateStr}T${pad2(time.hour)}:${pad2(time.minute)}`;
};

const handleOpenChange = (nextOpen: boolean) => {
  if (props.disabled) {
    isOpen.value = false;
    return;
  }
  if (nextOpen) {
    calendarPlaceholder.value = parsedValue.value?.date ?? getTodayDate();
    timeValue.value = parsedValue.value?.hasTime ? parsedValue.value.time : getNowTime();
    isOpen.value = true;
  } else {
    isOpen.value = false;
  }
};

const emitValue = (value: string, shouldClose = true) => {
  emit('update:modelValue', value);
  emit('change', value);
  if (shouldClose) {
    handleOpenChange(false);
  }
};

const handleDateSelect = (next: DateValue | DateValue[] | undefined) => {
  if (!next || Array.isArray(next) || isDateOutOfBounds(next)) return;
  emitValue(formatOutput(next, timeValue.value), !props.showTime);
};

const handleTimeUpdate = (next: TimeValue | undefined) => {
  if (!next) return;
  const nextTime = new Time(next.hour, next.minute);
  timeValue.value = nextTime;
  const baseDate = selectedDate.value ?? getTodayDate();
  if (!isDateOutOfBounds(baseDate)) {
    emitValue(formatOutput(baseDate, nextTime), false);
  }
};

const selectToday = () => {
  const todayDate = getTodayDate();
  if (isDateOutOfBounds(todayDate)) return;
  if (props.showTime) {
    const nowTime = getNowTime();
    timeValue.value = nowTime;
    emitValue(formatOutput(todayDate, nowTime), true);
    return;
  }
  emitValue(todayDate.toString(), true);
};

const confirmAndClose = () => {
  const todayDate = getTodayDate();
  if (props.showTime && !selectedDate.value && !isDateOutOfBounds(todayDate)) {
    emitValue(formatOutput(todayDate, timeValue.value), true);
    return;
  }
  handleOpenChange(false);
};

const clearValue = () => {
  if (props.disabled || !props.modelValue) return;
  emit('update:modelValue', '');
  emit('change', '');
  handleOpenChange(false);
};

const selectPreset = (preset: DatePreset) => {
  if (!preset) return;
  const resolved = typeof preset.value === 'function' ? preset.value() : preset.value;
  if (typeof resolved === 'string' && resolved) {
    const parsed = parseModelValue(resolved);
    if (!parsed || isDateOutOfBounds(parsed.date)) return;
    const output = props.showTime
      ? formatOutput(parsed.date, parsed.hasTime ? parsed.time : timeValue.value)
      : parsed.date.toString();
    emitValue(output, true);
    return;
  }

  let targetDate = getTodayDate();
  if (typeof preset.days === 'number') targetDate = targetDate.add({ days: preset.days });
  else if (typeof preset.months === 'number') targetDate = targetDate.add({ months: preset.months });
  else if (typeof preset.years === 'number') targetDate = targetDate.add({ years: preset.years });
  if (isDateOutOfBounds(targetDate)) return;
  emitValue(formatOutput(targetDate, timeValue.value), true);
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
            {{ hasValue ? displayValue : displayPlaceholder }}
          </span>

          <span class="flex items-center gap-1 shrink-0">
            <button
              v-if="clearable && hasValue && !disabled"
              :aria-label="t('datePicker.clear')"
              :title="t('datePicker.clear')"
              class="flex h-4 w-4 items-center justify-center rounded-sm text-fg-subtle hover:bg-hover hover:text-fg transition-colors"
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
        :aria-label="ariaLabel || t('datePicker.dialogLabel')"
        :class="cn('w-[min(280px,calc(100vw-16px))] rounded-lg p-3 select-none', popoverClass)"
        :collision-padding="8"
        :side-offset="6"
        align="start"
        role="dialog"
      >
        <CalendarRoot
          v-slot="{ grid, weekDays }"
          v-model:placeholder="calendarPlaceholder"
          :disabled="disabled"
          :locale="locale"
          :max-value="maxDate"
          :min-value="minDate"
          :model-value="selectedDate"
          :week-starts-on="1"
          fixed-weeks
          prevent-deselect
          weekday-format="short"
          @update:model-value="handleDateSelect"
        >
          <CalendarHeader class="mb-2.5 flex items-center justify-between gap-1">
            <div class="flex items-center gap-0.5">
              <CalendarPrev
                :aria-label="t('datePicker.prevYear')"
                :prev-page="(d) => d.subtract({ years: 1 })"
                class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-30 transition-colors"
              >
                <ChevronsLeft class="h-3.5 w-3.5" />
              </CalendarPrev>
              <CalendarPrev
                :aria-label="t('datePicker.prevMonth')"
                class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-30 transition-colors"
              >
                <ChevronLeft class="h-3.5 w-3.5" />
              </CalendarPrev>
            </div>

            <CalendarHeading class="px-2 py-1 text-xs font-semibold text-fg tabular-nums" />

            <div class="flex items-center gap-0.5">
              <CalendarNext
                :aria-label="t('datePicker.nextMonth')"
                class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-30 transition-colors"
              >
                <ChevronRight class="h-3.5 w-3.5" />
              </CalendarNext>
              <CalendarNext
                :aria-label="t('datePicker.nextYear')"
                :next-page="(d) => d.add({ years: 1 })"
                class="flex h-7 w-7 items-center justify-center rounded-md text-fg-muted hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-30 transition-colors"
              >
                <ChevronsRight class="h-3.5 w-3.5" />
              </CalendarNext>
            </div>
          </CalendarHeader>

          <CalendarGrid v-for="month in grid" :key="month.value.toString()" class="w-full border-collapse">
            <CalendarGridHead>
              <CalendarGridRow class="mb-1 grid grid-cols-7 text-center">
                <CalendarHeadCell
                  v-for="dayName in weekDays"
                  :key="dayName"
                  class="py-1 text-[11px] font-medium text-fg-subtle"
                >
                  {{ dayName }}
                </CalendarHeadCell>
              </CalendarGridRow>
            </CalendarGridHead>

            <CalendarGridBody class="grid gap-0.5">
              <CalendarGridRow
                v-for="(weekDates, rowIdx) in month.rows"
                :key="`row-${rowIdx}`"
                class="grid grid-cols-7 gap-0.5"
              >
                <CalendarCell v-for="weekDate in weekDates" :key="weekDate.toString()" :date="weekDate">
                  <CalendarCellTrigger
                    :data-date="weekDate.toString()"
                    :day="weekDate"
                    :month="month.value"
                    as="button"
                    class="flex h-8 w-full cursor-pointer items-center justify-center rounded-md text-xs text-fg tabular-nums transition-colors duration-100 hover:bg-hover data-[outside-view]:text-fg-subtle/45 data-[outside-view]:hover:bg-hover/60 data-[outside-view]:hover:text-fg-muted data-[today]:ring-1 data-[today]:ring-inset data-[today]:ring-line-strong data-[today]:font-semibold data-[selected]:bg-accent data-[selected]:text-accent-fg data-[selected]:font-semibold data-[selected]:shadow-xs data-[selected]:hover:bg-accent data-[disabled]:cursor-not-allowed data-[disabled]:opacity-30 data-[disabled]:hover:bg-transparent"
                    type="button"
                  />
                </CalendarCell>
              </CalendarGridRow>
            </CalendarGridBody>
          </CalendarGrid>
        </CalendarRoot>

        <!-- Optional 24h Time Selector powered by reka-ui TimeField -->
        <div v-if="showTime" class="mt-2.5 flex items-center justify-between gap-2 border-t border-line-subtle pt-2.5">
          <span class="inline-flex items-center gap-1.5 text-xs font-medium text-fg-muted shrink-0">
            <Clock class="h-3.5 w-3.5 text-fg-subtle" />
            {{ t('datePicker.timeLabel') }}
          </span>

          <TimeFieldRoot
            v-slot="{ segments }"
            :aria-label="t('datePicker.timeLabel')"
            :disabled="disabled"
            :hour-cycle="24"
            :locale="locale"
            :model-value="timeValue"
            class="inline-flex h-7 items-center rounded-md border border-line bg-inset px-2 font-mono text-xs text-fg tabular-nums focus-within:border-line-strong select-text"
            data-testid="datepicker-time-field"
            granularity="minute"
            @update:model-value="handleTimeUpdate"
          >
            <template v-for="(item, idx) in segments" :key="`${item.part}-${idx}`">
              <TimeFieldInput
                v-if="item.part === 'literal'"
                :part="item.part"
                class="px-0.5 text-fg-subtle select-none"
              >
                {{ item.value }}
              </TimeFieldInput>
              <TimeFieldInput
                v-else
                :data-testid="`datepicker-${item.part}-segment`"
                :part="item.part"
                class="min-w-[1.5rem] rounded-sm px-1 py-0.5 text-center text-fg outline-none focus:bg-accent focus:text-accent-fg data-[placeholder]:text-fg-subtle"
              >
                {{ item.value }}
              </TimeFieldInput>
            </template>
          </TimeFieldRoot>
        </div>

        <!-- Optional Quick Presets -->
        <div
          v-if="presets.length > 0"
          class="mt-2.5 flex flex-wrap items-center gap-1.5 border-t border-line-subtle pt-2.5"
        >
          <button
            v-for="(preset, idx) in presets"
            :key="idx"
            class="h-7 inline-flex items-center justify-center rounded-md border border-line-subtle bg-hover/50 px-2 text-[11px] font-medium text-fg-muted hover:border-line hover:bg-active hover:text-fg transition-colors"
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
            class="h-7 inline-flex items-center justify-center rounded-md px-2 text-xs font-medium text-fg-muted hover:bg-hover hover:text-fg disabled:cursor-not-allowed disabled:opacity-35 transition-colors"
            type="button"
            @click="clearValue"
          >
            {{ t('datePicker.clear') }}
          </button>
          <span v-else />

          <div class="flex items-center gap-1.5">
            <button
              :disabled="isDateOutOfBounds(getTodayDate())"
              class="h-7 inline-flex items-center justify-center rounded-md px-2 text-xs font-medium text-fg hover:bg-hover disabled:cursor-not-allowed disabled:opacity-35 transition-colors"
              type="button"
              @click="selectToday"
            >
              {{ showTime ? t('datePicker.now') : t('datePicker.today') }}
            </button>
            <button
              v-if="showTime"
              class="h-7 inline-flex items-center justify-center rounded-md bg-accent px-2.5 text-xs font-medium text-accent-fg hover:opacity-90 transition-opacity"
              data-testid="datepicker-confirm-btn"
              type="button"
              @click="confirmAndClose"
            >
              {{ t('datePicker.confirm') }}
            </button>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  </div>
</template>
