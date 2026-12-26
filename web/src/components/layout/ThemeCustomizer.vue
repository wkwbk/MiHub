<script lang="ts" setup>
import { computed, inject, reactive, ref, watch } from 'vue';
import { piniaSymbol, type Pinia } from 'pinia';
import { Check, Monitor, Moon, Palette, RotateCcw, Sun } from '@lucide/vue';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { ScrollArea } from '@/components/ui/scroll-area/index.js';
import { Badge } from '@/components/ui/badge/index.js';
import { useI18n } from '@/i18n/index.js';
import { useThemeStore } from '@/stores/useThemeStore.js';
import {
  ACCENT_COLOR_PRESETS,
  BASE_COLOR_PRESETS,
  CORNER_SHAPE_PRESETS,
  CUSTOM_COLOR_FIELDS,
  CUSTOM_THEME_PRESETS,
  RADIUS_SCALE_OPTIONS,
  normalizeHexColor,
  type CornerShapeId,
  type CustomThemeColors,
  type CustomThemePreset,
  type ThemePreferenceMode,
} from '@/constants/theme-presets.js';

const { t } = useI18n();
const open = ref(false);

const pinia = inject<Pinia | null>(piniaSymbol, null);
const themeStore = pinia ? useThemeStore(pinia) : null;

const themeMode = computed(() => themeStore?.themeMode ?? 'light');
const baseColor = computed(() => themeStore?.baseColor ?? 'neutral');
const accentColor = computed(() => themeStore?.accentColor ?? 'default');
const radiusScale = computed(() => themeStore?.radiusScale ?? 0.5);
const cornerShape = computed(() => themeStore?.cornerShape ?? 'round');
const customColors = computed<CustomThemeColors>(
  () =>
    themeStore?.customColors ?? {
      canvas: '#0D1B15',
      card: '#162A20',
      cardHover: '#1F3B2D',
      textMuted: '#A2BEB0',
      textPrimary: '#E2F1EA',
      accent: '#10B981',
    },
);

const supportsCornerShape = computed(
  () => typeof CSS !== 'undefined' && typeof CSS.supports === 'function' && CSS.supports('corner-shape', 'squircle'),
);

const triggerBtnClass = computed(() => [
  'nav-action-btn',
  open.value ? 'nav-action-btn-active' : 'nav-action-btn-neutral',
]);

const modeOptions: ReadonlyArray<{
  id: ThemePreferenceMode;
  labelKey: string;
  icon: typeof Sun;
}> = [
  { id: 'light', labelKey: 'themePanel.modes.light', icon: Sun },
  { id: 'dark', labelKey: 'themePanel.modes.dark', icon: Moon },
  { id: 'system', labelKey: 'themePanel.modes.system', icon: Monitor },
  { id: 'custom', labelKey: 'themePanel.modes.custom', icon: Palette },
];

const cornerGlyphPaths: Record<CornerShapeId, string> = {
  round: 'M2.5 13.5V7.5A5 5 0 0 1 7.5 2.5H13.5',
  smooth: 'M2.5 13.5V8.5C2.5 3.6 3.6 2.5 8.5 2.5H13.5',
  squircle: 'M2.5 13.5V9.5C2.5 3 3 2.5 9.5 2.5H13.5',
};

const hexDrafts = reactive<CustomThemeColors>({ ...customColors.value });

watch(
  customColors,
  (next) => {
    for (const field of CUSTOM_COLOR_FIELDS) {
      hexDrafts[field.key] = next[field.key];
    }
  },
  { deep: true, immediate: true },
);

function handleHexInput(key: keyof CustomThemeColors, rawValue: string): void {
  hexDrafts[key] = rawValue;
  const normalized = normalizeHexColor(rawValue);
  if (normalized) {
    themeStore?.setCustomColor(key, normalized);
  }
}

function handleHexBlur(key: keyof CustomThemeColors): void {
  const normalized = normalizeHexColor(hexDrafts[key]);
  if (normalized) {
    themeStore?.setCustomColor(key, normalized);
    hexDrafts[key] = normalized;
  } else {
    hexDrafts[key] = customColors.value[key];
  }
}

function handleColorPickerInput(key: keyof CustomThemeColors, event: Event): void {
  const target = event.target as HTMLInputElement | null;
  if (!target) return;
  hexDrafts[key] = target.value.toUpperCase();
  themeStore?.setCustomColor(key, target.value);
}

function isCustomPresetActive(preset: CustomThemePreset): boolean {
  const current = customColors.value;
  return CUSTOM_COLOR_FIELDS.every(
    (field) => current[field.key].toUpperCase() === preset.colors[field.key].toUpperCase(),
  );
}

function tileClass(active: boolean): string {
  return active
    ? 'border-line-strong bg-active text-fg font-medium shadow-xs'
    : 'border-line bg-inset/60 text-fg-muted hover:bg-hover hover:text-fg';
}
</script>

<template>
  <Popover v-model:open="open" modal>
    <PopoverTrigger as-child>
      <button
        :aria-expanded="open"
        :aria-label="t('themePanel.trigger')"
        :class="triggerBtnClass"
        :title="t('themePanel.trigger')"
        data-testid="theme-customizer-trigger"
        type="button"
      >
        <Palette class="h-4 w-4" />
      </button>
    </PopoverTrigger>

    <PopoverContent
      :side-offset="8"
      align="end"
      class="w-96 max-w-[calc(100vw-1.5rem)] p-0 overflow-hidden"
      data-testid="theme-customizer-popover"
    >
      <div class="px-4 py-2.5 border-b border-line flex items-center justify-between gap-2">
        <span class="text-xs font-semibold text-fg flex items-center gap-1.5">
          <Palette class="h-3.5 w-3.5 text-fg-muted" />
          {{ t('themePanel.title') }}
        </span>
        <button
          class="h-7 inline-flex items-center gap-1 px-2 rounded-md text-[11px] font-medium text-fg-muted hover:text-fg hover:bg-hover transition-colors cursor-pointer"
          data-testid="theme-customizer-reset-all"
          type="button"
          @click="themeStore?.resetAppearance($event)"
        >
          <RotateCcw class="h-3 w-3" />
          {{ t('themePanel.resetAll') }}
        </button>
      </div>

      <ScrollArea class="max-h-[75vh]" content-class="p-4 space-y-4">
        <!-- 主题模式 / Theme Mode -->
        <section class="space-y-2">
          <div class="text-xs font-medium text-fg-muted">{{ t('themePanel.mode') }}</div>
          <div class="grid grid-cols-4 gap-1.5">
            <button
              v-for="mode in modeOptions"
              :key="mode.id"
              :class="tileClass(themeMode === mode.id)"
              :data-testid="`theme-mode-${mode.id}`"
              class="h-8 px-2 rounded-md border flex items-center justify-center gap-1.5 text-xs transition-colors cursor-pointer min-w-0"
              type="button"
              @click="themeStore?.setThemeMode(mode.id, $event)"
            >
              <component :is="mode.icon" class="h-3.5 w-3.5 shrink-0" />
              <span class="truncate">{{ t(mode.labelKey) }}</span>
            </button>
          </div>
        </section>

        <!-- 非自定义模式：底色风格 + 强调色 / Base & Accent (non-custom modes) -->
        <template v-if="themeMode !== 'custom'">
          <section class="space-y-2" data-testid="theme-base-section">
            <div class="text-xs font-medium text-fg-muted">{{ t('themePanel.baseColor') }}</div>
            <div class="grid grid-cols-3 gap-2">
              <button
                v-for="preset in BASE_COLOR_PRESETS"
                :key="preset.id"
                :class="tileClass(baseColor === preset.id)"
                :data-testid="`theme-base-${preset.id}`"
                class="h-8 px-2.5 rounded-md border flex items-center gap-2 text-xs transition-colors cursor-pointer min-w-0"
                type="button"
                @click="themeStore?.setBaseColor(preset.id, $event)"
              >
                <span
                  :style="{ backgroundColor: preset.swatch }"
                  class="size-4 shrink-0 rounded-full flex items-center justify-center ring-1 ring-inset ring-black/10 dark:ring-white/15"
                  data-corner-shape-preserve="round"
                >
                  <Check v-if="baseColor === preset.id" :stroke-width="3" class="size-3 text-white" />
                </span>
                <span class="truncate">{{ preset.label }}</span>
              </button>
            </div>
          </section>

          <section class="space-y-2" data-testid="theme-accent-section">
            <div class="text-xs font-medium text-fg-muted">{{ t('themePanel.accentColor') }}</div>
            <div class="grid grid-cols-4 gap-1.5">
              <button
                v-for="preset in ACCENT_COLOR_PRESETS"
                :key="preset.id"
                :class="tileClass(accentColor === preset.id)"
                :data-testid="`theme-accent-${preset.id}`"
                class="h-8 px-2 rounded-md border flex items-center gap-1.5 text-xs transition-colors cursor-pointer min-w-0"
                type="button"
                @click="themeStore?.setAccentColor(preset.id)"
              >
                <span
                  :class="preset.id === 'default' ? 'bg-fg' : ''"
                  :style="preset.id === 'default' ? undefined : { backgroundColor: preset.swatch }"
                  class="size-3.5 shrink-0 rounded-full flex items-center justify-center ring-1 ring-inset ring-black/10 dark:ring-white/15"
                  data-corner-shape-preserve="round"
                >
                  <Check
                    v-if="accentColor === preset.id"
                    :class="preset.id === 'default' ? 'text-canvas' : 'text-white'"
                    :stroke-width="3"
                    class="size-2.5"
                  />
                </span>
                <span class="truncate">{{ preset.labelKey ? t(preset.labelKey) : preset.label }}</span>
              </button>
            </div>
          </section>
        </template>

        <!-- DIY 自定义色彩 / Custom Colors -->
        <section
          v-else
          class="border-l border-dashed border-line-strong pl-3 space-y-3 pt-0.5"
          data-testid="theme-diy-section"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-fg">{{ t('themePanel.diyTitle') }}</span>
            <button
              class="text-xs font-medium text-status-danger hover:underline cursor-pointer"
              data-testid="theme-diy-reset"
              type="button"
              @click="themeStore?.resetCustomColors($event)"
            >
              {{ t('themePanel.diyReset') }}
            </button>
          </div>

          <div class="space-y-1.5">
            <div class="text-[11px] text-fg-muted">{{ t('themePanel.recommendedPresets') }}</div>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="preset in CUSTOM_THEME_PRESETS"
                :key="preset.id"
                :class="tileClass(isCustomPresetActive(preset))"
                :data-testid="`theme-diy-preset-${preset.id}`"
                class="h-7 px-2.5 rounded-md border text-xs flex items-center gap-1.5 transition-colors cursor-pointer"
                type="button"
                @click="themeStore?.applyCustomPreset(preset.id, $event)"
              >
                <span
                  :style="{ backgroundColor: preset.swatch }"
                  class="h-2.5 w-2.5 rounded-full shrink-0"
                  data-corner-shape-preserve="round"
                ></span>
                <span>{{ t(preset.labelKey) }}</span>
              </button>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-x-2.5 gap-y-2.5">
            <div v-for="field in CUSTOM_COLOR_FIELDS" :key="field.key" class="space-y-1 min-w-0">
              <label :for="`diy-color-${field.key}`" class="block text-[11px] text-fg-muted truncate">
                {{ t(field.labelKey) }}
              </label>
              <div
                class="flex items-center gap-2 h-8 px-1.5 rounded-md border border-line bg-inset/60 transition-colors hover:border-line-strong focus-within:border-line-strong focus-within:bg-inset"
              >
                <label
                  :style="{ backgroundColor: customColors[field.key] }"
                  class="relative size-5 shrink-0 rounded-sm ring-1 ring-inset ring-black/15 dark:ring-white/20 overflow-hidden cursor-pointer"
                >
                  <input
                    :aria-label="t(field.labelKey)"
                    :value="customColors[field.key]"
                    class="absolute inset-0 opacity-0 w-full h-full cursor-pointer"
                    type="color"
                    @input="handleColorPickerInput(field.key, $event)"
                  />
                </label>
                <input
                  :id="`diy-color-${field.key}`"
                  :data-testid="`theme-diy-input-${field.key}`"
                  :value="hexDrafts[field.key]"
                  class="w-full min-w-0 h-full bg-transparent text-xs font-mono uppercase tracking-wide text-fg rounded-none border-0 p-0 focus:outline-none"
                  maxlength="7"
                  spellcheck="false"
                  type="text"
                  @blur="handleHexBlur(field.key)"
                  @input="handleHexInput(field.key, ($event.target as HTMLInputElement).value)"
                />
              </div>
            </div>
          </div>
        </section>

        <!-- 圆角 / Radius -->
        <section class="space-y-2">
          <div class="text-xs font-medium text-fg-muted">{{ t('themePanel.radius') }}</div>
          <div class="grid grid-cols-5 gap-1.5">
            <button
              v-for="scale in RADIUS_SCALE_OPTIONS"
              :key="scale"
              :class="tileClass(radiusScale === scale)"
              :data-testid="`theme-radius-${scale}`"
              class="h-8 rounded-md border text-xs font-mono transition-colors cursor-pointer"
              type="button"
              @click="themeStore?.setRadiusScale(scale)"
            >
              {{ scale }}
            </button>
          </div>
        </section>

        <!-- 曲率 / Curvature (corner-shape experiment) -->
        <section class="space-y-2">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="text-xs font-medium text-fg-muted">{{ t('themePanel.curvature') }}</span>
            <Badge v-if="!supportsCornerShape" data-testid="theme-curvature-unsupported" size="2xs" variant="warning">
              {{ t('themePanel.curvatureUnsupported') }}
            </Badge>
          </div>

          <div class="grid grid-cols-3 gap-1.5">
            <button
              v-for="shape in CORNER_SHAPE_PRESETS"
              :key="shape.id"
              :class="tileClass(cornerShape === shape.id)"
              :data-testid="`theme-curvature-${shape.id}`"
              class="h-8 px-2 rounded-md border flex items-center gap-1.5 text-[11px] transition-colors cursor-pointer min-w-0"
              type="button"
              @click="themeStore?.setCornerShape(shape.id)"
            >
              <svg aria-hidden="true" class="h-3.5 w-3.5 shrink-0" fill="none" viewBox="0 0 16 16">
                <path
                  :d="cornerGlyphPaths[shape.id]"
                  stroke="currentColor"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  stroke-width="1.6"
                />
              </svg>
              <span class="truncate">{{ t(shape.labelKey) }}</span>
            </button>
          </div>
        </section>
      </ScrollArea>
    </PopoverContent>
  </Popover>
</template>
