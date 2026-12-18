import { defineBackground } from 'wxt/utils/define-background';
import browser from 'webextension-polyfill';
import { resolveBackendUrl, storageService } from '../lib/storage-service';
import { ExtensionConfig, ExtensionMessage } from '../lib/types';
import {
  decryptFlutterSecureStorageToken,
  isJobCruiserPortal,
} from '../lib/web-auth-bridge';

/**
 * Initializes and registers background service worker handlers for extension messages
 * and browser side panel interactions.
 */
export default defineBackground(() => {
  setupSidePanelBehavior();
  setupMessageListeners();
});

/**
 * Configures Chrome side panel to automatically open when the extension action icon is clicked.
 */
function setupSidePanelBehavior(): void {
  void browser.storage.local.set({ is_sidepanel_open: false });

  let activeSidepanelCount = 0;

  const broadcastSidepanelState = async (isOpen: boolean) => {
    try {
      await browser.storage.local.set({ is_sidepanel_open: isOpen });
    } catch {
      return;
    }

    try {
      const tabs = await browser.tabs.query({});
      for (const tab of tabs) {
        if (tab.id) {
          browser.tabs
            .sendMessage(tab.id, {
              action: 'SIDEPANEL_VISIBILITY_CHANGED',
              payload: { isOpen },
            })
            .catch(() => {});
        }
      }
    } catch {
      return;
    }
  };

  browser.runtime.onConnect.addListener((port) => {
    if (port.name === 'sidepanel-connection') {
      activeSidepanelCount += 1;
      void broadcastSidepanelState(true);

      port.onDisconnect.addListener(() => {
        activeSidepanelCount = Math.max(0, activeSidepanelCount - 1);
        if (activeSidepanelCount === 0) {
          void broadcastSidepanelState(false);
        }
      });
    }
  });

  const chromeGlobal = (
    globalThis as unknown as {
      chrome?: {
        action?: {
          onClicked?: {
            addListener: (
              callback: (tab: { windowId?: number }) => void,
            ) => void;
          };
        };
        sidePanel?: {
          setPanelBehavior?: (options: {
            openPanelOnActionClick: boolean;
          }) => Promise<void>;
          open?: (options: { windowId: number }) => Promise<void>;
        };
      };
    }
  ).chrome;

  if (chromeGlobal?.sidePanel?.setPanelBehavior) {
    chromeGlobal.sidePanel
      .setPanelBehavior({ openPanelOnActionClick: true })
      .catch(() => {});
  }

  if (chromeGlobal?.action?.onClicked) {
    chromeGlobal.action.onClicked.addListener((tab) => {
      if (tab.windowId && chromeGlobal?.sidePanel?.open) {
        chromeGlobal.sidePanel.open({ windowId: tab.windowId }).catch(() => {});
      }
    });
  }

  const browserAny = browser as unknown as {
    sidebarAction?: {
      open?: () => Promise<void>;
    };
    browserAction?: {
      onClicked?: {
        addListener: (callback: () => void) => void;
      };
    };
    commands?: {
      onCommand?: {
        addListener: (callback: (command: string) => void) => void;
      };
    };
  };

  if (browserAny?.browserAction?.onClicked && browserAny?.sidebarAction?.open) {
    browserAny.browserAction.onClicked.addListener(() => {
      browserAny.sidebarAction?.open?.().catch(() => {});
    });
  }

  if (browserAny?.commands?.onCommand) {
    browserAny.commands.onCommand.addListener(async (commandName) => {
      if (commandName === '_execute_action') {
        try {
          const currentWindow = await browser.windows.getCurrent();
          if (currentWindow.id && chromeGlobal?.sidePanel?.open) {
            await chromeGlobal.sidePanel.open({ windowId: currentWindow.id });
          } else if (browserAny?.sidebarAction?.open) {
            await browserAny.sidebarAction.open();
          }
        } catch {
          return;
        }
      }
    });
  }
}

/**
 * Registers runtime message listener for handling profile, configuration, and synchronization requests.
 */
function setupMessageListeners(): void {
  browser.runtime.onMessage.addListener(async (message: unknown) => {
    const extensionMessage = message as ExtensionMessage;

    switch (extensionMessage.action) {
      case 'GET_PROFILE':
        return await storageService.getProfile();

      case 'SAVE_PROFILE':
        await storageService.saveProfile(extensionMessage.payload);
        return { success: true };

      case 'GET_CONFIG':
        return await storageService.getConfig();

      case 'SAVE_CONFIG':
        await storageService.saveConfig(extensionMessage.payload);
        return { success: true };

      case 'SYNC_FROM_BACKEND':
        return await storageService.syncFromBackend();

      case 'LOGIN_WITH_CREDENTIALS':
        return await storageService.loginWithCredentials(
          extensionMessage.payload.email,
          extensionMessage.payload.password,
          extensionMessage.payload.backendUrl,
        );

      case 'AUTO_LOGIN_FROM_WEB': {
        const receivedToken = extensionMessage.payload.token?.trim();
        if (!receivedToken) {
          return { success: false, error: 'Empty token payload' };
        }
        const currentConfig = await storageService.getConfig();
        if (
          currentConfig.mode === 'connected' &&
          currentConfig.apiSecret === receivedToken &&
          !currentConfig.isSessionExpired
        ) {
          return { success: true, alreadyConnected: true };
        }
        const updatedConfig: ExtensionConfig = {
          ...currentConfig,
          mode: 'connected',
          backendUrl: resolveBackendUrl(currentConfig.backendUrl),
          apiSecret: receivedToken,
          isSessionExpired: false,
        };
        await storageService.saveConfig(updatedConfig);
        const syncResult = await storageService.syncFromBackend();
        try {
          await browser.runtime.sendMessage({
            action: 'SESSION_CONNECTED',
            payload: { token: receivedToken },
          });
        } catch {
          return { success: true, syncResult };
        }
        return { success: true, syncResult };
      }

      case 'DETECT_WEB_SESSION': {
        try {
          const activeConfiguration = await storageService.getConfig();
          const configuredPortalUrl = activeConfiguration.webPortalUrl?.trim() || '';
          const configuredBackendUrl = activeConfiguration.backendUrl?.trim() || '';

          const matchingTabs = await browser.tabs.query({});
          for (const tab of matchingTabs) {
            let isTargetTab = false;
            if (tab.url) {
              if (isJobCruiserPortal(tab.url)) {
                isTargetTab = true;
              } else if (configuredPortalUrl) {
                try {
                  const portalHost = new URL(configuredPortalUrl).hostname.toLowerCase();
                  const tabHost = new URL(tab.url).hostname.toLowerCase();
                  if (portalHost && tabHost === portalHost) {
                    isTargetTab = true;
                  }
                } catch {
                  isTargetTab = false;
                }
              }
              if (!isTargetTab && configuredBackendUrl) {
                try {
                  const backendHost = new URL(configuredBackendUrl).hostname.toLowerCase();
                  const tabHost = new URL(tab.url).hostname.toLowerCase();
                  if (backendHost && tabHost === backendHost) {
                    isTargetTab = true;
                  }
                } catch {
                  isTargetTab = false;
                }
              }
            }

            if (tab.id && isTargetTab) {
              let extractedToken: string | null = null;

              try {
                const response = (await browser.tabs.sendMessage(tab.id, {
                  action: 'REQUEST_WEB_TOKEN',
                })) as { token?: string } | undefined;
                if (response?.token?.trim()) {
                  extractedToken = response.token.trim();
                }
              } catch {
                extractedToken = null;
              }

              if (!extractedToken) {
                try {
                  const chromeGlobal = (
                    globalThis as unknown as {
                      chrome?: {
                        scripting?: {
                          executeScript: (
                            options: unknown,
                          ) => Promise<Array<{ result: unknown }>>;
                        };
                      };
                    }
                  ).chrome;

                  if (chromeGlobal?.scripting?.executeScript) {
                    const injectionResults =
                      await chromeGlobal.scripting.executeScript({
                        target: { tabId: tab.id },
                        func: () => {
                          try {
                            for (let i = 0; i < localStorage.length; i += 1) {
                              const k = localStorage.key(i);
                              if (k && k.endsWith('.jwt_token')) {
                                const prefix = k.slice(0, -'.jwt_token'.length);
                                const rawKey = localStorage.getItem(prefix);
                                const cipher = localStorage.getItem(k);
                                if (rawKey && cipher) {
                                  return { rawKey, cipher };
                                }
                              }
                              const val = k ? localStorage.getItem(k) : null;
                              if (
                                val &&
                                val.startsWith('eyJ') &&
                                val.split('.').length === 3
                              ) {
                                return { directToken: val };
                              }
                            }
                          } catch {
                            return null;
                          }
                          return null;
                        },
                      });

                    const res = injectionResults?.[0]?.result as
                      | {
                          rawKey?: string;
                          cipher?: string;
                          directToken?: string;
                        }
                      | undefined;

                    if (res?.directToken) {
                      extractedToken = res.directToken;
                    } else if (res?.rawKey && res?.cipher) {
                      extractedToken = await decryptFlutterSecureStorageToken(
                        res.rawKey,
                        res.cipher,
                      );
                    }
                  }
                } catch {
                  extractedToken = null;
                }
              }

              if (!extractedToken && tab.id) {
                try {
                  const browserTabs = browser.tabs as unknown as {
                    executeScript?: (
                      tabId: number,
                      details: { code: string },
                    ) => Promise<unknown[]>;
                  };
                  if (browserTabs?.executeScript) {
                    const codeToRun = `(() => {
                      try {
                        for (let i = 0; i < localStorage.length; i += 1) {
                          const k = localStorage.key(i);
                          if (k && k.endsWith('.jwt_token')) {
                            const prefix = k.slice(0, -'.jwt_token'.length);
                            const rawKey = localStorage.getItem(prefix);
                            const cipher = localStorage.getItem(k);
                            if (rawKey && cipher) return JSON.stringify({ rawKey, cipher });
                          }
                          const val = k ? localStorage.getItem(k) : null;
                          if (val && val.startsWith('eyJ') && val.split('.').length === 3) {
                            return JSON.stringify({ directToken: val });
                          }
                        }
                      } catch (_) {}
                      return null;
                    })()`;
                    const evalResults = await browserTabs.executeScript(tab.id, {
                      code: codeToRun,
                    });
                    const rawJson = evalResults?.[0];
                    if (typeof rawJson === 'string') {
                      const parsed = JSON.parse(rawJson) as {
                        rawKey?: string;
                        cipher?: string;
                        directToken?: string;
                      };
                      if (parsed.directToken) {
                        extractedToken = parsed.directToken;
                      } else if (parsed.rawKey && parsed.cipher) {
                        extractedToken = await decryptFlutterSecureStorageToken(
                          parsed.rawKey,
                          parsed.cipher,
                        );
                      }
                    }
                  }
                } catch {
                  extractedToken = null;
                }
              }

              if (extractedToken && extractedToken.trim().length > 10) {
                const currentConfig = await storageService.getConfig();
                const updatedConfig: ExtensionConfig = {
                  ...currentConfig,
                  mode: 'connected',
                  backendUrl: resolveBackendUrl(currentConfig.backendUrl),
                  apiSecret: extractedToken.trim(),
                  isSessionExpired: false,
                };
                await storageService.saveConfig(updatedConfig);
                await storageService.syncFromBackend();
                return { success: true, token: extractedToken.trim() };
              }
            }
          }
          return {
            success: false,
            error:
              'No active authenticated Job Cruiser tab found. Make sure you are logged in on the web portal.',
          };
        } catch (error: unknown) {
          const failureMessage =
            error instanceof Error
              ? error.message
              : 'Failed querying browser tabs';
          return { success: false, error: failureMessage };
        }
      }

      case 'CHECK_SIDEPANEL_OPEN': {
        const sidepanelStore = await browser.storage.local.get('is_sidepanel_open');
        return { isOpen: Boolean(sidepanelStore['is_sidepanel_open']) };
      }

      case 'GET_SKILLS': {
        const candidateProfile = await storageService.getProfile();
        return candidateProfile.skills;
      }

      case 'INJECT_SKILLS': {
        if (extensionMessage.payload?.targetTabId) {
          return await browser.tabs.sendMessage(
            extensionMessage.payload.targetTabId,
            extensionMessage,
          );
        }
        return { success: false, error: 'Target tab identifier not provided' };
      }

      case 'INJECT_AT_CURSOR': {
        const textPayload = extensionMessage.payload?.text ?? '';
        const targetTabId = await resolveActiveWebTabId();
        if (targetTabId) {
          try {
            const response = await browser.tabs.sendMessage(targetTabId, {
              action: 'INJECT_AT_CURSOR',
              payload: { text: textPayload },
            });
            return response ?? { success: false, error: 'No focused text field found' };
          } catch {
            return { success: false, error: 'Could not communicate with tab' };
          }
        }
        return { success: false, error: 'No active web tab found' };
      }

      case 'AUTOFILL_PAGE':
      case 'COLLECT_PAGE_ANSWERS':
      case 'GET_PAGE_JOB_CONTEXT':
      case 'INJECT_RESUME_FILE': {
        const targetTabId = await resolveActiveWebTabId();
        if (!targetTabId) {
          return { success: false, error: 'No active web tab found' };
        }
        try {
          const response = await browser.tabs.sendMessage(targetTabId, extensionMessage);
          if (response) {
            return response;
          }
          if (extensionMessage.action === 'GET_PAGE_JOB_CONTEXT') {
            const activeTab = await browser.tabs.get(targetTabId);
            return {
              success: true,
              context: {
                jobTitle: activeTab.title ?? null,
                companyName: null,
                jobUrl: activeTab.url ?? '',
                isApplicationPage: false,
              },
            };
          }
          return { success: false, error: 'No fillable form controls found on active page' };
        } catch {
          return { success: false, error: 'Could not communicate with tab' };
        }
      }

      case 'FETCH_CURRENT_JOB_CONTEXT': {
        return await storageService.fetchCurrentJobAndDocsContext({
          jobUrl: extensionMessage.payload.jobUrl,
          companyName: extensionMessage.payload.companyName ?? null,
          jobTitle: extensionMessage.payload.jobTitle ?? null,
          isApplicationPage: false,
        });
      }

      case 'UPDATE_APPLICATION_STATUS': {
        return await storageService.upsertApplicationStatus(extensionMessage.payload);
      }

      case 'FETCH_DOC_PDF': {
        return await storageService.fetchDocumentPdfBase64(
          extensionMessage.payload.kind,
          extensionMessage.payload.versionId
        );
      }

      case 'CHECK_BACKEND_HEALTH': {
        return await storageService.checkBackendHealth(
          extensionMessage.payload.backendUrl
        );
      }

      default:
        return undefined;
    }
  });
}

async function resolveActiveWebTabId(): Promise<number | null> {
  const isWebTab = (tab: browser.Tabs.Tab): boolean =>
    Boolean(
      tab.id &&
        tab.url &&
        !tab.url.startsWith('chrome-extension://') &&
        !tab.url.startsWith('moz-extension://')
    );

  const queries: Array<browser.Tabs.QueryQueryInfoType> = [
    { active: true, lastFocusedWindow: true },
    { active: true, currentWindow: true },
    { active: true },
  ];

  for (const queryInfo of queries) {
    try {
      const tabs = await browser.tabs.query(queryInfo);
      const validTab = tabs.find(isWebTab);
      if (validTab?.id) {
        return validTab.id;
      }
    } catch {
      continue;
    }
  }

  return null;
}
