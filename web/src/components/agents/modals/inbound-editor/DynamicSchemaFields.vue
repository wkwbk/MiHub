<script lang="ts" setup>
import { computed } from 'vue';
import { useI18n } from '@/i18n/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import type { FieldSchema } from '../../types.js';
import InboundFormField from './InboundFormField.vue';

const props = withDefaults(
  defineProps<{
    fields: FieldSchema[];
    values: Record<string, unknown>;
    bare?: boolean;
  }>(),
  {
    bare: false,
  },
);

const emit = defineEmits<{
  'update-value': [key: string, value: unknown];
}>();

const { t } = useI18n();
const EMPTY_SELECT_SENTINEL = '__empty__';

function toSelectOptionValue(val: unknown): string {
  if (val === null || val === undefined || String(val) === '') {
    return EMPTY_SELECT_SENTINEL;
  }
  return String(val);
}

function isFieldVisible(field: FieldSchema): boolean {
  if (!field.visibleWhen) return true;
  const current = String(props.values[field.visibleWhen.key] ?? '');
  return field.visibleWhen.values.includes(current);
}

const visibleFields = computed(() => props.fields.filter(isFieldVisible));

function isFullRowField(field: FieldSchema): boolean {
  return field.type === 'textarea' || field.type === 'json' || field.type === 'switch';
}

const fieldSpanMap = computed<Record<string, string>>(() => {
  const list = visibleFields.value;
  const out: Record<string, string> = {};
  if (props.bare) {
    for (const field of list) {
      out[field.key] = isFullRowField(field) ? 'sm:col-span-12' : 'sm:col-span-6';
    }
    return out;
  }

  let run: FieldSchema[] = [];
  const flushRun = () => {
    if (run.length === 0) return;
    if (run.length % 2 === 1) {
      for (let i = 0; i < run.length - 1; i += 1) {
        out[run[i].key] = 'sm:col-span-6';
      }
      out[run[run.length - 1].key] = 'sm:col-span-12';
    } else {
      for (const item of run) {
        out[item.key] = 'sm:col-span-6';
      }
    }
    run = [];
  };

  for (const field of list) {
    if (isFullRowField(field)) {
      flushRun();
      out[field.key] = 'sm:col-span-12';
    } else {
      run.push(field);
    }
  }
  flushRun();
  return out;
});

function stringVal(key: string): string {
  const v = props.values[key];
  return v === undefined || v === null ? '' : String(v);
}

function selectModelValue(field: FieldSchema): string {
  const raw = stringVal(field.key);
  if (raw === '' && (field.options || []).some((opt) => (opt.value ?? '') === '')) {
    return EMPTY_SELECT_SENTINEL;
  }
  return raw;
}

function handleSelectUpdate(field: FieldSchema, val: unknown): void {
  const mapped = val === null || val === undefined || String(val) === EMPTY_SELECT_SENTINEL ? '' : String(val);
  emit('update-value', field.key, mapped);
}

function boolVal(key: string, fallback = false): boolean {
  const v = props.values[key];
  return typeof v === 'boolean' ? v : fallback;
}

function jsonInvalid(field: FieldSchema): boolean {
  if (field.type !== 'json') return false;
  const raw = stringVal(field.key).trim();
  if (!raw) return false;
  try {
    const parsed = JSON.parse(raw);
    return typeof parsed !== 'object' || parsed === null || Array.isArray(parsed);
  } catch {
    return true;
  }
}
</script>

<template>
  <div
    :class="bare ? 'contents' : 'grid grid-cols-1 sm:grid-cols-12 gap-x-3.5 gap-y-3'"
    data-testid="dynamic-schema-fields"
  >
    <template v-for="field in visibleFields" :key="field.key">
      <!-- Switch Card -->
      <div v-if="field.type === 'switch'" :class="fieldSpanMap[field.key] || 'sm:col-span-12'" class="min-w-0">
        <label class="setting-switch-card cursor-pointer select-none">
          <div class="min-w-0">
            <div class="text-xs font-medium text-fg">
              {{ field.label }}
              <span v-if="field.required" class="ml-0.5 text-status-danger">*</span>
            </div>
            <p v-if="field.help" class="mt-0.5 text-[11px] leading-relaxed text-fg-muted">
              {{ field.help }}
            </p>
          </div>
          <Switch
            :aria-label="field.label"
            :model-value="boolVal(field.key, Boolean(field.default))"
            class="shrink-0"
            @update:model-value="(val) => emit('update-value', field.key, Boolean(val))"
          />
        </label>
      </div>

      <!-- Standard Top-Label Field -->
      <InboundFormField
        v-else
        :class="fieldSpanMap[field.key] || 'sm:col-span-6'"
        :error="
          field.type === 'json' && jsonInvalid(field)
            ? t('agents.modals.inboundEditor.jsonInvalidObjectHint')
            : undefined
        "
        :help="field.help"
        :label="field.label"
        :required="field.required"
      >
        <Select
          v-if="field.type === 'select'"
          :model-value="selectModelValue(field)"
          @update:model-value="(val) => handleSelectUpdate(field, val)"
        >
          <SelectTrigger :data-schema-field="field.key" size="sm">
            <SelectValue :placeholder="field.placeholder" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem
              v-for="opt in field.options || []"
              :key="toSelectOptionValue(opt.value)"
              :value="toSelectOptionValue(opt.value)"
            >
              {{ opt.label }}
            </SelectItem>
          </SelectContent>
        </Select>

        <Textarea
          v-else-if="field.type === 'textarea' || field.type === 'json'"
          :class="[
            field.monospace || field.type === 'json' ? 'font-mono' : '',
            jsonInvalid(field) ? 'border-status-danger' : '',
          ]"
          :data-schema-field="field.key"
          :model-value="stringVal(field.key)"
          :placeholder="field.placeholder"
          class="py-1.5 text-xs"
          rows="3"
          @update:model-value="(val) => emit('update-value', field.key, String(val ?? ''))"
        />

        <Input
          v-else-if="field.type === 'number'"
          :data-schema-field="field.key"
          :model-value="stringVal(field.key)"
          :placeholder="field.placeholder"
          class="font-mono"
          size="sm"
          type="number"
          @update:model-value="(val) => emit('update-value', field.key, Number(val) || 0)"
        />

        <Input
          v-else
          :class="field.monospace ? 'font-mono' : ''"
          :data-schema-field="field.key"
          :model-value="stringVal(field.key)"
          :placeholder="field.placeholder"
          size="sm"
          type="text"
          @update:model-value="(val) => emit('update-value', field.key, String(val ?? ''))"
        />
      </InboundFormField>
    </template>
  </div>
</template>
