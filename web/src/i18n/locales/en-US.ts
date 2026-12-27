import enUSPublic from './en-US-public.js';
import enUSAdmin from './en-US-admin.js';

export default {
  ...enUSPublic,
  ...enUSAdmin,
  settings: {
    ...enUSPublic.settings,
    ...enUSAdmin.settings,
  },
};
