export const PassThroughStub = {
  inheritAttrs: true,
  template: '<div><slot /></div>',
};

export const TeleportStub = PassThroughStub;

export const ButtonStub = {
  props: ['disabled', 'variant', 'size', 'type'],
  template: '<button :type="type || \'button\'" :disabled="disabled"><slot /></button>',
};

export const SwitchStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<button type="button" role="switch" class="switch-stub" :aria-checked="Boolean(modelValue)" :disabled="disabled" @click="!disabled && $emit(\'update:modelValue\', !modelValue)" />',
};

export const CheckboxStub = {
  props: ['modelValue', 'disabled'],
  emits: ['update:modelValue'],
  template:
    '<input type="checkbox" :checked="Boolean(modelValue)" :disabled="disabled" @change="$emit(\'update:modelValue\', $event.target.checked)" />',
};

export const DIALOG_STUBS = {
  Dialog: {
    props: ['open'],
    emits: ['update:open'],
    template: '<div v-if="open !== false"><slot /></div>',
  },
  DialogContent: PassThroughStub,
  DialogHeader: PassThroughStub,
  DialogTitle: { template: '<h3><slot /></h3>' },
  DialogFooter: PassThroughStub,
};

export const PASSIVE_SELECT_STUBS = {
  Select: {
    props: ['modelValue', 'disabled'],
    emits: ['update:modelValue'],
    template: '<div><slot /></div>',
  },
  SelectTrigger: PassThroughStub,
  SelectValue: PassThroughStub,
  SelectContent: PassThroughStub,
  SelectItem: {
    props: ['value', 'disabled'],
    template: '<div :data-value="value"><slot /></div>',
  },
};

export const NATIVE_SELECT_STUBS = {
  Select: {
    props: ['modelValue', 'disabled'],
    emits: ['update:modelValue'],
    template:
      '<select :value="modelValue" :disabled="disabled" @change="$emit(\'update:modelValue\', $event.target.value)"><slot /></select>',
  },
  SelectTrigger: { template: '<div />' },
  SelectValue: { template: '<span />' },
  SelectContent: PassThroughStub,
  SelectItem: {
    props: ['value', 'disabled'],
    template: '<option :value="value" :disabled="disabled"><slot /></option>',
  },
};

export const TABS_STUBS = {
  Tabs: {
    props: ['modelValue'],
    emits: ['update:modelValue'],
    provide() {
      return {
        tabsSelect: (value) => this.$emit('update:modelValue', value),
      };
    },
    template: '<div><slot /></div>',
  },
  TabsList: PassThroughStub,
  TabsTrigger: {
    props: ['value'],
    inject: {
      tabsSelect: { default: null },
    },
    template: '<button type="button" role="tab" :data-value="value" @click="tabsSelect?.(value)"><slot /></button>',
  },
  TabsContent: {
    props: ['value'],
    template: '<div><slot /></div>',
  },
};

export const UI_MODAL_STUBS = {
  Teleport: TeleportStub,
  ...DIALOG_STUBS,
  ...PASSIVE_SELECT_STUBS,
  Button: ButtonStub,
  Switch: SwitchStub,
  Checkbox: CheckboxStub,
};

export const OVERLAY_STUBS = {
  TooltipProvider: PassThroughStub,
  Tooltip: PassThroughStub,
  TooltipTrigger: PassThroughStub,
  TooltipContent: PassThroughStub,
  DropdownMenu: PassThroughStub,
  DropdownMenuTrigger: PassThroughStub,
  DropdownMenuContent: PassThroughStub,
  DropdownMenuItem: PassThroughStub,
  Popover: PassThroughStub,
  PopoverTrigger: PassThroughStub,
  PopoverContent: PassThroughStub,
};

export const MORE_ACTIONS_MENU_STUBS = {
  MoreActionsMenu: { template: '<div><slot name="menu" /></div>' },
  DropdownMenuItem: {
    props: ['disabled', 'variant'],
    emits: ['select'],
    template: '<button type="button" :disabled="disabled" @click="!disabled && $emit(\'select\')"><slot /></button>',
  },
  DropdownMenuSeparator: { template: '<div role="separator" />' },
};
