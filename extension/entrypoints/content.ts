import { defineContentScript } from 'wxt/utils/define-content-script';
import browser from 'webextension-polyfill';
import { AdapterRegistry } from '../lib/adapters/adapter-registry';
import { AutocompleteOverlay } from '../lib/autocomplete-overlay';
import { FieldClassifier } from '../lib/field-classifier';
import { FocusMonitor } from '../lib/focus-monitor';
import { InputInjector } from '../lib/input-injector';
import {
  collectSaveableAnswers,
  countAutofillControls,
  fillPageFields,
} from '../lib/page-autofill';
import { SkillsInjector } from '../lib/skills-injector';
import {
  CONFIGURATION_STORAGE_KEY,
  DEFAULT_CONFIGURATION,
  DEFAULT_PROFILE,
  PROFILE_STORAGE_KEY,
} from '../lib/storage-service';
import {
  ExtensionConfig,
  ExtensionMessage,
  QuickFillProfile,
} from '../lib/types';
import {
  isJobCruiserPortal,
  scanWindowForAuthToken,
} from '../lib/web-auth-bridge';

/**
 * Job Cruiser Quick Fill content script entrypoint.
 * Automatically initializes field classification, autocomplete overlay,
 * and focus monitoring across all target web pages.
 */
export default defineContentScript({
  matches: ['<all_urls>'],
  runAt: 'document_idle',
  allFrames: true,
  async main() {
    let candidateProfile: QuickFillProfile = DEFAULT_PROFILE;
    let extensionConfiguration: ExtensionConfig = DEFAULT_CONFIGURATION;

    try {
      const localStore = await browser.storage.local.get([
        PROFILE_STORAGE_KEY,
        CONFIGURATION_STORAGE_KEY,
      ]);
      if (localStore[PROFILE_STORAGE_KEY]) {
        candidateProfile = localStore[PROFILE_STORAGE_KEY] as QuickFillProfile;
      } else {
        const fetchedProfile = (await browser.runtime.sendMessage({
          action: 'GET_PROFILE',
        })) as QuickFillProfile | undefined;

        if (fetchedProfile) {
          candidateProfile = fetchedProfile;
        }
      }

      if (localStore[CONFIGURATION_STORAGE_KEY]) {
        extensionConfiguration = localStore[CONFIGURATION_STORAGE_KEY] as ExtensionConfig;
      } else {
        const fetchedConfiguration = (await browser.runtime.sendMessage({
          action: 'GET_CONFIG',
        })) as ExtensionConfig | undefined;

        if (fetchedConfiguration) {
          extensionConfiguration = fetchedConfiguration;
        }
      }
    } catch {
      candidateProfile = DEFAULT_PROFILE;
      extensionConfiguration = DEFAULT_CONFIGURATION;
    }

    let lastActiveEditableElement: HTMLElement | null = null;
    let lastSelectionStart: number | null = null;
    let lastSelectionEnd: number | null = null;

    const trackActiveEditable = (event: Event) => {
      const target = event.target;
      if (
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        (target instanceof HTMLElement && target.isContentEditable)
      ) {
        lastActiveEditableElement = target;
        if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) {
          try {
            lastSelectionStart = target.selectionStart;
            lastSelectionEnd = target.selectionEnd;
          } catch {
            lastSelectionStart = null;
            lastSelectionEnd = null;
          }
        }
      }
    };

    document.addEventListener('focusin', trackActiveEditable, true);
    document.addEventListener('focus', trackActiveEditable, true);
    document.addEventListener('click', trackActiveEditable, true);
    document.addEventListener('mouseup', trackActiveEditable, true);
    document.addEventListener('keyup', trackActiveEditable, true);
    document.addEventListener('select', trackActiveEditable, true);

    const fieldClassifier = new FieldClassifier();
    const adapterRegistry = new AdapterRegistry();
    const inputInjector = new InputInjector();
    const skillsInjector = new SkillsInjector(inputInjector);
    const autocompleteOverlay = new AutocompleteOverlay(() => {});

    const focusMonitor = new FocusMonitor(
      candidateProfile,
      extensionConfiguration,
      fieldClassifier,
      autocompleteOverlay,
      inputInjector,
      skillsInjector,
    );

    try {
      const sidepanelStore = await browser.storage.local.get('is_sidepanel_open');
      const isInitialOpen = Boolean(sidepanelStore['is_sidepanel_open']);
      focusMonitor.setSidepanelOpen(isInitialOpen);
    } catch {
      focusMonitor.setSidepanelOpen(false);
    }

    focusMonitor.start();

    if (window.self === window.top && isJobCruiserPortal(window.location.href)) {
      let lastBroadcastedToken: string | null = null;

      const broadcastDetectedToken = async () => {
        const detectedToken = await scanWindowForAuthToken();
        if (detectedToken && detectedToken !== lastBroadcastedToken) {
          lastBroadcastedToken = detectedToken;
          try {
            await browser.runtime.sendMessage({
              action: 'AUTO_LOGIN_FROM_WEB',
              payload: {
                token: detectedToken,
                origin: window.location.origin,
              },
            });
          } catch {
            return;
          }
        }
      };

      void broadcastDetectedToken();

      setInterval(() => {
        void broadcastDetectedToken();
      }, 2000);

      window.addEventListener('click', () => {
        void broadcastDetectedToken();
      });

      window.addEventListener('keyup', () => {
        void broadcastDetectedToken();
      });

      window.addEventListener('storage', () => {
        void broadcastDetectedToken();
      });
    }

    browser.runtime.onMessage.addListener(async (message: unknown) => {
      const extensionMessage = message as ExtensionMessage;
      if (extensionMessage.action === 'SIDEPANEL_VISIBILITY_CHANGED') {
        const isOpen = Boolean(extensionMessage.payload?.isOpen);
        focusMonitor.setSidepanelOpen(isOpen);
        return { success: true };
      }
      if (extensionMessage.action === 'REQUEST_WEB_TOKEN') {
        const detectedToken = await scanWindowForAuthToken();
        return { token: detectedToken };
      }
      if (extensionMessage.action === 'SAVE_PROFILE') {
        focusMonitor.stop();
        candidateProfile = extensionMessage.payload;
        focusMonitor.updateProfile(candidateProfile);
        focusMonitor.start();
        return { success: true };
      }
      if (extensionMessage.action === 'INJECT_AT_CURSOR') {
        const textPayload = (extensionMessage.payload as { text?: string })?.text ?? '';
        let target: HTMLElement | null = null;
        const active = document.activeElement;
        if (
          active instanceof HTMLInputElement ||
          active instanceof HTMLTextAreaElement ||
          (active instanceof HTMLElement && active.isContentEditable)
        ) {
          target = active;
        } else if (lastActiveEditableElement && lastActiveEditableElement.isConnected) {
          target = lastActiveEditableElement;
        }

        if (textPayload && target && target.isConnected) {
          inputInjector.injectAtCursor(
            target,
            textPayload,
            lastSelectionStart,
            lastSelectionEnd
          );
          return { success: true };
        }
        return undefined;
      }
      if (extensionMessage.action === 'AUTOFILL_PAGE') {
        if (countAutofillControls(document) === 0) {
          return undefined;
        }
        const result = fillPageFields(
          document,
          candidateProfile,
          fieldClassifier,
          adapterRegistry,
          inputInjector
        );
        return { success: true, ...result };
      }
      if (extensionMessage.action === 'COLLECT_PAGE_ANSWERS') {
        if (countAutofillControls(document) === 0) {
          return undefined;
        }
        const candidates = collectSaveableAnswers(
          document,
          candidateProfile,
          fieldClassifier,
          adapterRegistry
        );
        return { success: true, candidates };
      }
      if (extensionMessage.action === 'GET_PAGE_JOB_CONTEXT') {
        const activeAdapter = adapterRegistry.detectActiveAdapter();
        const isTopFrame = window.self === window.top;
        if (!isTopFrame && !activeAdapter.detect()) {
          return undefined;
        }
        const metadata = activeAdapter.getJobMetadata() ?? {
          jobTitle: document.title || null,
          companyName: null,
          jobUrl: window.location.href,
          isApplicationPage: false,
        };
        return { success: true, context: metadata };
      }
      if (extensionMessage.action === 'INJECT_RESUME_FILE') {
        const fileInputs = Array.from(
          document.querySelectorAll('input[type="file"]')
        ) as HTMLInputElement[];
        if (fileInputs.length === 0) {
          return undefined;
        }
        const expectedFieldType =
          extensionMessage.payload.kind === 'cover_letter'
            ? 'cover_letter_upload'
            : 'resume_upload';
        let targetInput = fileInputs.find(
          (inputEl) =>
            fieldClassifier.classify(inputEl).fieldType === expectedFieldType
        );
        if (!targetInput) {
          targetInput = fileInputs[0];
        }
        if (!targetInput) {
          return { success: false, error: 'No matching file input found' };
        }
        const binaryString = atob(extensionMessage.payload.base64Data);
        const bytes = new Uint8Array(binaryString.length);
        for (let i = 0; i < binaryString.length; i += 1) {
          bytes[i] = binaryString.charCodeAt(i);
        }
        const pdfBlob = new Blob([bytes], { type: 'application/pdf' });
        await inputInjector.injectFileUpload(
          targetInput,
          pdfBlob,
          extensionMessage.payload.fileName
        );
        return { success: true };
      }
      return undefined;
    });

    browser.storage.onChanged.addListener((changes, areaName) => {
      if (areaName === 'local') {
        const sidepanelChange = changes['is_sidepanel_open'];
        if (sidepanelChange) {
          const isOpen = Boolean(sidepanelChange.newValue);
          focusMonitor.setSidepanelOpen(isOpen);
        }

        const profileChange = changes[PROFILE_STORAGE_KEY];
        if (profileChange && profileChange.newValue) {
          focusMonitor.stop();
          candidateProfile = profileChange.newValue as QuickFillProfile;
          focusMonitor.updateProfile(candidateProfile);
          focusMonitor.start();
        }

        const configurationChange = changes[CONFIGURATION_STORAGE_KEY];
        if (configurationChange && configurationChange.newValue) {
          extensionConfiguration = configurationChange.newValue as ExtensionConfig;
          focusMonitor.updateConfig(extensionConfiguration);
        }
      }
    });
  },
});
