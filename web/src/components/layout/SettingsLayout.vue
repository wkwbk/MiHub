<script setup lang="ts">
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
</script>

<template>
  <div class="w-full space-y-4 relative">
    <WorkspaceTopBar actions-test-id="settings-footer" data-testid="settings-topbar">
      <div class="min-w-0 max-w-full flex-1 -mb-px">
        <slot name="sidebar"></slot>
      </div>
      <template #actions>
        <slot name="footer"></slot>
      </template>
    </WorkspaceTopBar>

    <main class="w-full min-w-0 relative">
      <div class="[contain:layout_style]">
        <slot></slot>
      </div>
    </main>
  </div>
</template>
