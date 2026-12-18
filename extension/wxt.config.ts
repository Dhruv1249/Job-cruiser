import preact from '@preact/preset-vite';
import { defineConfig } from 'wxt';

/**
 * Build and manifest configuration for the Job Cruiser Quick Fill browser extension.
 * Configures permissions, supported host origins, Preact plugin integration,
 * and strict content security policies across Chrome and Firefox targets.
 */
export default defineConfig({
  vite: () => ({
    plugins: [preact()],
  }),
  manifest: ({ browser }) => ({
    name: 'Job Cruiser Quick Fill',
    description:
      'Password-manager-style autofill for job applications. Works standalone or synced with Job Cruiser.',
    icons: {
      16: 'icon/16.png',
      32: 'icon/32.png',
      48: 'icon/48.png',
      128: 'icon/128.png',
    },
    permissions:
      browser === 'firefox'
        ? ['storage', 'activeTab', 'tabs']
        : ['storage', 'sidePanel', 'activeTab', 'tabs', 'scripting'],
    action: {
      default_title: 'Job Cruiser Quick Fill',
      default_icon: {
        16: 'icon/16.png',
        32: 'icon/32.png',
        48: 'icon/48.png',
        128: 'icon/128.png',
      },
    },
    commands: {
      _execute_action: {
        suggested_key: {
          default: 'Alt+Shift+J',
          mac: 'Alt+Shift+J',
        },
        description: 'Open Job Cruiser Quick Fill',
      },
    },
    host_permissions: [
      '*://*.greenhouse.io/*',
      '*://*.lever.co/*',
      '*://*.ashbyhq.com/*',
      '*://*.myworkdaysite.com/*',
      '*://*.myworkdayjobs.com/*',
      '*://*.smartrecruiters.com/*',
      '<all_urls>',
    ],
    browser_specific_settings: {
      gecko: {
        id: process.env.FIREFOX_EXTENSION_ID || 'jobcruiser-quickfill@jobcruiser.app',
        strict_min_version: '140.0',
        data_collection_permissions: {
          required: ['none'],
        },
      },
    },
    content_security_policy:
      browser === 'firefox'
        ? "script-src 'self'; object-src 'self';"
        : {
            extension_pages: "script-src 'self'; object-src 'self';",
          },
  }),
});
