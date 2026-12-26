<script lang="ts" setup>
import { computed, ref } from 'vue';
import { storeToRefs } from 'pinia';
import { ChevronDown, MoreHorizontal, Moon, Plus, Sun } from '@lucide/vue';
import { useThemeStore } from '@/stores/useThemeStore.js';
import {
  ACCENT_COLOR_PRESETS,
  BASE_COLOR_PRESETS,
  CORNER_SHAPE_PRESETS,
  RADIUS_SCALE_OPTIONS,
  type CornerShapeId,
  type RadiusScale,
} from '@/constants/theme-presets.js';
import { Badge } from '@/components/ui/badge/index.js';
import { Button } from '@/components/ui/button/index.js';
import { Checkbox } from '@/components/ui/checkbox/index.js';
import { Dialog, DialogBody, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog/index.js';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu/index.js';
import { FilterChip } from '@/components/ui/filter-chip/index.js';
import { Input } from '@/components/ui/input/index.js';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover/index.js';
import { SearchInput } from '@/components/ui/search-input/index.js';
import { SegmentedControl } from '@/components/ui/segmented-control/index.js';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select/index.js';
import { Switch } from '@/components/ui/switch/index.js';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs/index.js';
import TagInput from '@/components/ui/TagInput.vue';
import { Textarea } from '@/components/ui/textarea/index.js';
import NodeClientBadges from '@/components/nodes/NodeClientBadges.vue';
import type { ClientCompatibilityItem } from '@/core/types.js';

const themeStore = useThemeStore();
const { theme, baseColor, accentColor, radiusScale, cornerShape } = storeToRefs(themeStore);

const radiusOptions = RADIUS_SCALE_OPTIONS.map((v) => ({ value: String(v), label: String(v) }));
const cornerShapeOptions = CORNER_SHAPE_PRESETS.map((p) => ({ value: p.id, label: p.id }));

const searchText = ref('HY2');
const selectValue = ref('balanced');
const segValue = ref('all');
const segMdValue = ref('cards');
const tabDefault = ref('overview');
const tabModal = ref('basic');
const tabUnderline = ref('nodes');
const activeChip = ref('hy2');
const checkboxValue = ref(true);
const switchValue = ref(true);
const tags = ref(['Biznet', 'OCI']);
const dialogOpen = ref(false);

const sampleClients = computed<ClientCompatibilityItem[]>(() => [
  { id: 'xray', label: 'Xray', supported: false, reasonKey: 'clientCompat.unsupported' },
  { id: 'singbox', label: 'Sing-box', supported: true },
  { id: 'mihomo', label: 'Mihomo', supported: true },
  { id: 'surge', label: 'Surge', supported: true },
  { id: 'loon', label: 'Loon', supported: true },
]);

const segOptions = [
  { value: 'all', label: '全部', count: 80 },
  { value: 'online', label: '在线', count: 64 },
  { value: 'offline', label: '离线', count: 16 },
];

const segMdOptions = [
  { value: 'cards', label: '卡片' },
  { value: 'list', label: '列表' },
];

const badgeVariants = ['default', 'muted', 'solid', 'success', 'warning', 'danger', 'info', 'dashed', 'ghost'] as const;

function handleRadiusChange(val: string): void {
  const num = Number(val) as RadiusScale;
  if (RADIUS_SCALE_OPTIONS.includes(num)) {
    themeStore.setRadiusScale(num);
  }
}

function handleCornerShapeChange(val: string): void {
  themeStore.setCornerShape(val as CornerShapeId);
}
</script>

<template>
  <div class="app-page-container app-page-top pb-16 space-y-6" data-testid="dev-design-system-view">
    <!-- Sticky Appearance Toolbar -->
    <div class="sticky top-2 z-30 bezel-card">
      <div class="bezel-card-inner p-3 flex flex-wrap items-center gap-3">
        <div class="mr-auto">
          <h1 class="text-sm font-semibold text-fg">Design System Gallery (DEV)</h1>
          <p class="text-xs text-fg-muted">
            radiusScale={{ radiusScale }} · cornerShape={{ cornerShape }}
          </p>
        </div>

        <Button
          size="sm"
          variant="secondary"
          @click="themeStore.toggleTheme({ instant: true })"
        >
          <Sun v-if="theme === 'dark'" class="h-3.5 w-3.5" />
          <Moon v-else class="h-3.5 w-3.5" />
          {{ theme === 'dark' ? 'Light' : 'Dark' }}
        </Button>

        <SegmentedControl
          :model-value="String(radiusScale)"
          :options="radiusOptions"
          aria-label="Radius scale"
          size="sm"
          @update:model-value="handleRadiusChange"
        />

        <SegmentedControl
          :model-value="cornerShape"
          :options="cornerShapeOptions"
          aria-label="Corner shape"
          size="sm"
          @update:model-value="handleCornerShapeChange"
        />

        <div class="flex items-center gap-1">
          <button
            v-for="preset in BASE_COLOR_PRESETS"
            :key="preset.id"
            :aria-label="preset.label"
            :class="baseColor === preset.id ? 'ring-2 ring-line-strong ring-offset-1 ring-offset-canvas' : ''"
            :style="{ backgroundColor: preset.swatch }"
            :title="preset.label"
            class="h-4 w-4 rounded-full cursor-pointer"
            data-corner="round"
            type="button"
            @click="themeStore.setBaseColor(preset.id, { instant: true })"
          />
          <span class="mx-1 h-3.5 w-px bg-line"></span>
          <button
            v-for="preset in ACCENT_COLOR_PRESETS"
            :key="preset.id"
            :aria-label="preset.label"
            :class="[
              accentColor === preset.id ? 'ring-2 ring-line-strong ring-offset-1 ring-offset-canvas' : '',
              preset.id === 'default' ? 'bg-fg' : '',
            ]"
            :style="preset.id === 'default' ? undefined : { backgroundColor: preset.swatch }"
            :title="preset.label"
            class="h-4 w-4 rounded-full cursor-pointer"
            data-corner="round"
            type="button"
            @click="themeStore.setAccentColor(preset.id)"
          />
        </div>
      </div>
    </div>

    <!-- 1. Height Alignment Matrix -->
    <section class="bezel-card">
      <div class="bezel-card-tray-top">
        <span class="font-medium text-fg">1. 高度与圆角对齐矩阵</span>
        <span class="font-mono text-fg-subtle">xs=h-7 · sm=h-8 · md/default=h-9 · lg=h-10</span>
      </div>
      <div class="bezel-card-inner p-4 space-y-4">
        <div class="flex flex-wrap items-center gap-2">
          <Button size="xs" variant="secondary">xs (h-7)</Button>
          <FilterChip :active="true">FilterChip (h-7)</FilterChip>
          <Input class="w-40" model-value="Input xs (h-7)" size="xs" />
          <Select v-model="selectValue">
            <SelectTrigger class="w-32" size="xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="balanced">Balanced</SelectItem>
              <SelectItem value="fast">Fast</SelectItem>
            </SelectContent>
          </Select>
          <Button size="icon-xs" variant="secondary" aria-label="Add">
            <Plus class="h-3.5 w-3.5" />
          </Button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="secondary">sm (h-8)</Button>
          <Button size="sm">Primary (h-8)</Button>
          <SearchInput v-model="searchText" class="w-48" count-text="12/80" placeholder="SearchInput (h-8)" />
          <Input class="w-40" model-value="Input sm (h-8)" size="sm" />
          <Select v-model="selectValue">
            <SelectTrigger class="w-36" size="sm">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="balanced">Balanced</SelectItem>
              <SelectItem value="fast">Fast</SelectItem>
            </SelectContent>
          </Select>
          <Button size="icon-sm" variant="secondary" aria-label="More">
            <MoreHorizontal class="h-4 w-4" />
          </Button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <Button>default (h-9)</Button>
          <Button variant="outline">Outline (h-9)</Button>
          <Input class="w-48" model-value="Input default (h-9)" />
          <Select v-model="selectValue">
            <SelectTrigger class="w-36" size="default">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="balanced">Balanced</SelectItem>
              <SelectItem value="fast">Fast</SelectItem>
            </SelectContent>
          </Select>
          <Button size="icon" variant="secondary" aria-label="More">
            <MoreHorizontal class="h-4 w-4" />
          </Button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <Button size="lg">lg (h-10)</Button>
          <Input class="w-48" model-value="Input lg (h-10)" size="lg" />
          <Select v-model="selectValue">
            <SelectTrigger class="w-36" size="lg">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="balanced">Balanced</SelectItem>
              <SelectItem value="fast">Fast</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>
    </section>

    <!-- 2. Chips, SegmentedControl & Tabs -->
    <section class="bezel-card">
      <div class="bezel-card-tray-top">
        <span class="font-medium text-fg">2. FilterChip / SegmentedControl / Tabs</span>
        <span class="font-mono text-fg-subtle">concentric track-item radius</span>
      </div>
      <div class="bezel-card-inner p-4 space-y-4">
        <div class="flex flex-wrap items-center gap-1.5">
          <FilterChip :active="activeChip === 'all'" variant="subtle" @click="activeChip = 'all'">全部</FilterChip>
          <FilterChip :active="activeChip === 'untagged'" variant="subtle" @click="activeChip = 'untagged'">
            无标签
          </FilterChip>
          <FilterChip :active="activeChip === 'hy2'" :count="26" @click="activeChip = 'hy2'">HY2</FilterChip>
          <FilterChip :active="activeChip === 'tuic'" :count="26" @click="activeChip = 'tuic'">TUIC</FilterChip>
          <FilterChip variant="ghost" @click="activeChip = 'all'">清除筛选</FilterChip>
        </div>

        <div class="flex flex-wrap items-center gap-4">
          <SegmentedControl v-model="segValue" :options="segOptions" size="sm" />
          <SegmentedControl v-model="segMdValue" :options="segMdOptions" size="md" />
        </div>

        <div class="flex flex-wrap items-center gap-4">
          <Tabs v-model="tabDefault">
            <TabsList variant="default">
              <TabsTrigger value="overview" variant="default">Overview</TabsTrigger>
              <TabsTrigger value="rules" variant="default">Rules</TabsTrigger>
              <TabsTrigger value="logs" variant="default">Logs</TabsTrigger>
            </TabsList>
          </Tabs>

          <Tabs v-model="tabModal">
            <TabsList variant="modal">
              <TabsTrigger value="basic" variant="modal">Basic</TabsTrigger>
              <TabsTrigger value="advanced" variant="modal">Advanced</TabsTrigger>
            </TabsList>
          </Tabs>

          <Tabs v-model="tabUnderline">
            <TabsList variant="underline">
              <TabsTrigger value="nodes" variant="underline">独立节点</TabsTrigger>
              <TabsTrigger value="airports" variant="underline">机场订阅</TabsTrigger>
            </TabsList>
          </Tabs>
        </div>
      </div>
    </section>

    <!-- 3. Badges & Client Compatibility -->
    <section class="bezel-card">
      <div class="bezel-card-tray-top">
        <span class="font-medium text-fg">3. Badge（h-5 / h-6，radius-sm 防饱和）</span>
      </div>
      <div class="bezel-card-inner p-4 space-y-3">
        <div class="flex flex-wrap items-center gap-1.5">
          <Badge v-for="variant in badgeVariants" :key="`sm-${variant}`" :variant="variant" size="sm">
            {{ variant }}
          </Badge>
          <Badge as="button" interactive size="sm" variant="default">interactive</Badge>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <Badge v-for="variant in badgeVariants" :key="`md-${variant}`" :variant="variant" size="md">
            {{ variant }}
          </Badge>
        </div>

        <div class="space-y-2 pt-1">
          <NodeClientBadges :clients="sampleClients" compact />
          <NodeClientBadges :clients="sampleClients" />
        </div>
      </div>
    </section>

    <!-- 4. Nested Surfaces & Overlays -->
    <section class="bezel-card">
      <div class="bezel-card-tray-top">
        <span class="font-medium text-fg">4. 嵌套表面 & 浮层同心圆角</span>
      </div>
      <div class="bezel-card-inner p-4 space-y-4">
        <div class="bezel-well p-3 text-xs text-fg-muted">bezel-card &gt; bezel-card-inner &gt; bezel-well</div>

        <div class="flex flex-wrap items-center gap-2">
          <DropdownMenu>
            <DropdownMenuTrigger as-child>
              <Button size="sm" variant="secondary">
                DropdownMenu
                <ChevronDown class="h-3.5 w-3.5" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent class="w-44">
              <DropdownMenuItem>批量操作</DropdownMenuItem>
              <DropdownMenuItem>导入订阅</DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive">删除选中</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>

          <Popover>
            <PopoverTrigger as-child>
              <Button size="sm" variant="secondary">Popover</Button>
            </PopoverTrigger>
            <PopoverContent class="w-56 text-xs text-fg-muted">
              Popover 内容容器使用 popover-surface 与 data-corner="surface"。
            </PopoverContent>
          </Popover>

          <Button size="sm" variant="secondary" @click="dialogOpen = true">Open Dialog</Button>
        </div>

        <Dialog v-model:open="dialogOpen">
          <DialogContent size="sm">
            <DialogHeader>
              <DialogTitle>Dialog 示例</DialogTitle>
            </DialogHeader>
            <DialogBody class="text-xs text-fg-muted">
              校验弹窗外壳、内部滚动区、菜单和按钮在各圆角刻度与曲率下的同心关系。
            </DialogBody>
            <DialogFooter>
              <Button size="sm" variant="secondary" @click="dialogOpen = false">关闭</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </div>
    </section>

    <!-- 5. Form Controls -->
    <section class="bezel-card">
      <div class="bezel-card-tray-top">
        <span class="font-medium text-fg">5. 表单控件</span>
      </div>
      <div class="bezel-card-inner p-4 space-y-4">
        <div class="grid gap-3 sm:grid-cols-2">
          <Input placeholder="标准输入框" />
          <TagInput v-model="tags" :suggestions="['Biznet', 'OCI', 'AWS', 'WARP']" placeholder="添加标签..." />
        </div>
        <Textarea class="min-h-20" placeholder="多行文本输入..." />
        <div class="flex items-center gap-6 text-xs text-fg">
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <Checkbox v-model="checkboxValue" />
            <span>Checkbox</span>
          </label>
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <Switch v-model="switchValue" />
            <span>Switch（始终保持 round）</span>
          </label>
        </div>
      </div>
    </section>
  </div>
</template>
