import zhCNPublic from './zh-CN-public.js';
import zhCNAdmin from './zh-CN-admin.js';

export default {
  ...zhCNPublic,
  ...zhCNAdmin,
  settings: {
    ...zhCNPublic.settings,
    ...zhCNAdmin.settings,
  },
};
