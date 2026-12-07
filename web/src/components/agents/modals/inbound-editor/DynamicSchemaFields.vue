<script setup lang="ts">
import { computed } from 'vue';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Textarea } from '@/components/ui/textarea/index.js';
import type { FieldSchema } from '../../types.js';

const props = defineProps<{
  fields: FieldSchema[];
  values: Record<string, unknown>;
}>();

const emit = defineEmits<{
  'update-value': [key: string, value: unknown];
}>();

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
  const mapped =
    val === null || val === undefined || String(val) === EMPTY_SELECT_SENTINEL ? '' : String(val);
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
  <div class="space-y-3" data-testid="dynamic-schema-fields">
    <div
      v-for="field in visibleFields"
      :key="field.key"
      class="grid grid-cols-1 sm:grid-cols-[140px_1fr] items-start gap-x-4 gap-y-1.5"
    >
      <span class="text-fg-muted sm:text-right sm:pt-1.5">
        {{ field.label }}
        <span v-if="field.required" class="text-status-danger ml-0.5">*</span>
      </span>

      <div class="space-y-1 min-w-0">
        <!-- Select -->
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

        <!-- Switch -->
        <div v-else-if="field.type === 'switch'" class="flex items-center gap-2 pt-1">
          <Switch
            :model-value="boolVal(field.key, Boolean(field.default))"
            :aria-label="field.label"
            @update:model-value="(val) => emit('update-value', field.key, Boolean(val))"
          />
          <span v-if="field.help" class="text-[11px] text-fg-muted">{{ field.help }}</span>
        </div>

        <!-- Textarea / JSON -->
        <Textarea
          v-else-if="field.type === 'textarea' || field.type === 'json'"
          :data-schema-field="field.key"
          :model-value="stringVal(field.key)"
          :placeholder="field.placeholder"
          rows="3"
          class="py-1.5 text-xs"
          :class="[
            field.monospace || field.type === 'json' ? 'font-mono' : '',
            jsonInvalid(field) ? 'border-status-danger' : '',
          ]"
          @update:model-value="(val) => emit('update-value', field.key, String(val ?? ''))"
        />

        <!-- Number -->
        <input
          v-else-if="field.type === 'number'"
          :data-schema-field="field.key"
          :value="stringVal(field.key)"
          type="number"
          :placeholder="field.placeholder"
          class="w-full sm:w-40 h-8 px-3 rounded-md border border-line bg-inset text-xs font-mono text-fg focus:border-line-strong focus:outline-none"
          @input="(e) => emit('update-value', field.key, Number((e.target as HTMLInputElement).value) || 0)"
        />

        <!-- Text / Password -->
        <input
          v-else
          :data-schema-field="field.key"
          :value="stringVal(field.key)"
          :type="field.type === 'password' ? 'text' : 'text'"
          :placeholder="field.placeholder"
          class="w-full h-8 px-3 rounded-md border border-line bg-inset text-xs text-fg placeholder:text-fg-subtle focus:border-line-strong focus:outline-none"
          :class="field.monospace ? 'font-mono' : ''"
          @input="(e) => emit('update-value', field.key, (e.target as HTMLInputElement).value)"
        />

        <p v-if="field.type === 'json' && jsonInvalid(field)" class="text-[11px] text-status-danger">
          JSON 格式无效（需为合法 JSON 对象，例如 {"xmux":{}}）
        </p>
        <p v-else-if="field.help && field.type !== 'switch'" class="text-[11px] text-fg-muted leading-relaxed">
          {{ field.help }}
        </p>
      </div>
    </div>
  </div>
</template>
