<script setup lang="ts">
import WorkspaceTopBar from '@/components/layout/WorkspaceTopBar.vue';
</script>

<template>
  <div class="w-full relative">
    <WorkspaceTopBar actions-test-id="settings-footer" data-testid="settings-topbar">
      <div class="min-w-0 max-w-full flex-1">
        <slot name="sidebar"></slot>
      </div>
      <template #actions>
        <slot name="footer"></slot>
      </template>
    </WorkspaceTopBar>

    <div class="app-page-container app-page-top min-w-0 relative">
      <div class="[contain:layout_style]">
        <slot></slot>
      </div>
    </div>
  </div>
</template>
