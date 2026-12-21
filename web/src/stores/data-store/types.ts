import type { StoreProfileConfig, StoreResourceItem } from '@/queries/useAppDataQueries.js';

export interface MutationConflict<T = unknown> {
  current?: T;
  message: string;
  code?: string;
}

export interface RecordConflictBannerModel {
  message?: string;
  localVersion: number;
  serverVersion: number;
}

export interface MutationResult<T = void> {
  ok: boolean;
  data?: T;
  conflict?: MutationConflict<T>;
  error?: string;
}

export interface RecordPatchOptions {
  expectedConfigVersion?: number;
  force?: boolean;
  silent?: boolean;
  suppressConflictToast?: boolean;
}

export interface DeleteRecordPayload {
  id: string;
  updatedProfiles?: StoreProfileConfig[];
}

export interface BatchDeleteResultPayload {
  deletedIds: string[];
  updatedProfiles?: StoreProfileConfig[];
}

export interface NodeRenameUpdate {
  id: string;
  name: string;
  url: string;
}

export interface ResourceRenameUpdate {
  id: string;
  name: string;
}

export interface SubscriptionRuntimePatch {
  nodeCount?: number;
  lastGoodNodeCount?: number;
  userInfo?: StoreResourceItem['userInfo'];
  detectedName?: string;
  lastError?: string | null;
  lastUpdate?: string | null;
  nodeCacheUpdatedAt?: string | null;
  nodeCacheCount?: number | null;
  isUpdating?: boolean;
}

export type EditableResourceKind = 'subscription' | 'node';
export type ResourceKind = EditableResourceKind | 'profile';

export interface ResourceEndpointGroup {
  base: string;
  batch?: string;
  batchDelete: string;
  batchTags: string;
  reorder: string;
}
