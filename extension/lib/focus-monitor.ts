import { AutocompleteOverlay } from './autocomplete-overlay';
import { FieldClassifier } from './field-classifier';
import { InputInjector } from './input-injector';
import { ProfileSuggestionTrie } from './profile-trie';
import { SkillsInjector } from './skills-injector';
import {
  ExtensionConfig,
  FieldClassification,
  FieldType,
  OverlaySuggestion,
  QuickFillProfile,
} from './types';

/**
 * Monitors user focus and typing events across web form fields and coordinates field classification,
 * LSP-style Trie completion, suggestion rendering, and automated autofill injection.
 */
export class FocusMonitor {
  private profile: QuickFillProfile;
  private configuration: ExtensionConfig;
  private profileTrie: ProfileSuggestionTrie;
  private readonly classifier: FieldClassifier;
  private readonly overlay: AutocompleteOverlay;
  private readonly injector: InputInjector;
  private readonly skillsInjector: SkillsInjector;
  private boundFocusInHandler: ((event: FocusEvent) => void) | null = null;
  private boundInputHandler: ((event: Event) => void) | null = null;
  private mutationObserver: MutationObserver | null = null;
  private isRunning: boolean = false;
  private isSidepanelOpen: boolean = true;
  private isApplyingSuggestion: boolean = false;

  /**
   * Initializes a new instance of FocusMonitor with profile data, services, and configuration.
   *
   * @param profile - The candidate profile containing resume and personal details.
   * @param config - The extension configuration governing operational behavior.
   * @param classifier - The field classifier service analyzing form controls.
   * @param overlay - The floating autocomplete suggestion overlay component.
   * @param injector - The input injector service populating form fields.
   * @param skillsInjector - The skills injector service populating technical skills.
   */
  public constructor(
    profile: QuickFillProfile,
    config: ExtensionConfig,
    classifier: FieldClassifier,
    overlay: AutocompleteOverlay,
    injector: InputInjector,
    skillsInjector: SkillsInjector
  ) {
    this.profile = profile;
    this.configuration = config;
    this.profileTrie = new ProfileSuggestionTrie(profile);
    this.classifier = classifier;
    this.overlay = overlay;
    this.injector = injector;
    this.skillsInjector = skillsInjector;

    this.overlay.setSelectionHandler((suggestion, targetElement) => {
      this.onOverlaySuggestionSelected(suggestion, targetElement);
    });
  }

  /**
   * Attaches global focus event listeners and mutation observers to discover and respond to active form fields.
   */
  public start(): void {
    if (this.isRunning) {
      return;
    }

    this.isRunning = true;

    this.boundFocusInHandler = (event: Event) => {
      this.handleFocusIn(event as FocusEvent);
    };
    this.boundInputHandler = (event: Event) => {
      this.handleInputChange(event);
    };

    document.addEventListener('focusin', this.boundFocusInHandler, true);
    document.addEventListener('focus', this.boundFocusInHandler, true);
    document.addEventListener('click', this.boundFocusInHandler, true);
    document.addEventListener('mouseup', this.boundFocusInHandler, true);
    document.addEventListener('input', this.boundInputHandler, true);

    if (typeof MutationObserver !== 'undefined' && document.body) {
      this.mutationObserver = new MutationObserver(() => {});
      this.mutationObserver.observe(document.body, {
        childList: true,
        subtree: true,
      });
    }
  }

  /**
   * Removes all active DOM listeners, disconnects observers, and hides open autocomplete overlays.
   */
  public stop(): void {
    if (!this.isRunning) {
      return;
    }

    this.isRunning = false;

    if (this.boundFocusInHandler) {
      document.removeEventListener('focusin', this.boundFocusInHandler, true);
      document.removeEventListener('focus', this.boundFocusInHandler, true);
      document.removeEventListener('click', this.boundFocusInHandler, true);
      document.removeEventListener('mouseup', this.boundFocusInHandler, true);
      this.boundFocusInHandler = null;
    }

    if (this.boundInputHandler) {
      document.removeEventListener('input', this.boundInputHandler, true);
      this.boundInputHandler = null;
    }

    if (this.mutationObserver) {
      this.mutationObserver.disconnect();
      this.mutationObserver = null;
    }

    this.overlay.hide();
  }

  /**
   * Updates the candidate profile data used to generate suggestions.
   *
   * @param updatedProfile - The new candidate profile data.
   */
  public updateProfile(updatedProfile: QuickFillProfile): void {
    this.profile = updatedProfile;
    this.profileTrie = new ProfileSuggestionTrie(updatedProfile);
  }

  /**
   * Updates the extension configuration governing autofill behavior.
   *
   * @param updatedConfiguration - The new extension configuration.
   */
  public updateConfig(updatedConfiguration: ExtensionConfig): void {
    this.configuration = updatedConfiguration;
  }

  /**
   * Sets whether the extension side panel is currently open.
   * When closed, autocomplete overlays are suppressed and any visible overlay is hidden.
   *
   * @param isOpen - Flag indicating whether the side panel is open.
   */
  public setSidepanelOpen(isOpen: boolean): void {
    this.isSidepanelOpen = isOpen;
    if (!isOpen) {
      this.overlay.hide();
    }
  }

  /**
   * Retrieves whether the extension side panel is currently open.
   */
  public getSidepanelOpen(): boolean {
    return this.isSidepanelOpen;
  }

  private handleFocusIn(event: FocusEvent): void {
    if (
      this.isApplyingSuggestion ||
      this.configuration.isEnabled === false ||
      !this.isSidepanelOpen
    ) {
      return;
    }

    const targetElement = event.target as Element | null;
    if (!targetElement || !this.isFormField(targetElement)) {
      return;
    }

    const classification = this.classifier.classify(targetElement);
    let suggestions = this.buildSuggestionsForClassification(classification);

    if (suggestions.length === 0) {
      suggestions = this.buildFallbackSuggestions(targetElement);
    }

    if (suggestions.length > 0) {
      this.overlay.show(targetElement, suggestions);
    } else {
      this.overlay.hide();
    }
  }

  private handleInputChange(event: Event): void {
    if (
      this.isApplyingSuggestion ||
      this.configuration.isEnabled === false ||
      !this.isSidepanelOpen
    ) {
      return;
    }

    const targetElement = event.target as Element | null;
    if (!targetElement || !this.isFormField(targetElement)) {
      return;
    }

    const classification = this.classifier.classify(targetElement);
    const typedText = this.readElementTextValue(targetElement);

    if (!typedText.trim()) {
      let defaultSuggestions = this.buildSuggestionsForClassification(classification);
      if (defaultSuggestions.length === 0) {
        defaultSuggestions = this.buildFallbackSuggestions(targetElement);
      }
      if (defaultSuggestions.length > 0) {
        this.overlay.show(targetElement, defaultSuggestions);
      } else {
        this.overlay.hide();
      }
      return;
    }

    const trieMatches = this.profileTrie.search(typedText, {
      preferredFieldType: classification.fieldType,
      inputKind: classification.inputKind,
      limit: 8,
    });

    if (trieMatches.length > 0) {
      this.overlay.show(targetElement, trieMatches);
    } else {
      this.overlay.hide();
    }
  }

  private readElementTextValue(element: HTMLElement): string {
    if (
      element instanceof HTMLInputElement ||
      element instanceof HTMLTextAreaElement ||
      element.tagName.toLowerCase() === 'input' ||
      element.tagName.toLowerCase() === 'textarea'
    ) {
      return (element as HTMLInputElement | HTMLTextAreaElement).value ?? '';
    }
    if (element.isContentEditable) {
      return element.textContent ?? '';
    }
    return '';
  }

  private isFormField(element: Element): element is HTMLElement {
    if (!(element instanceof HTMLElement)) {
      return false;
    }

    const tagName = element.tagName.toLowerCase();

    if (tagName === 'input') {
      const inputType = (element.getAttribute('type') ?? 'text').toLowerCase();
      const nonInteractiveTypes = [
        'hidden',
        'submit',
        'button',
        'reset',
        'image',
      ];
      return (
        !nonInteractiveTypes.includes(inputType) &&
        !element.hasAttribute('disabled')
      );
    }

    if (tagName === 'textarea' || tagName === 'select') {
      return !element.hasAttribute('disabled');
    }

    const roleAttribute = element.getAttribute('role');
    const ariaHasPopup = element.getAttribute('aria-haspopup');
    if (
      roleAttribute === 'combobox' ||
      (tagName === 'div' && ariaHasPopup === 'listbox')
    ) {
      return true;
    }

    return false;
  }

  private buildSuggestionsForClassification(
    classification: FieldClassification
  ): OverlaySuggestion[] {
    const suggestions: OverlaySuggestion[] = [];
    const fieldType = classification.fieldType;

    if (fieldType === 'skills') {
      return this.buildSkillsSuggestions();
    }

    const contactSuggestions = this.buildContactSuggestions(fieldType);
    suggestions.push(...contactSuggestions);

    if (fieldType === 'professional_headline') {
      const value = this.profile.professionalHeadline ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'briefcase',
          primaryText: value,
          secondaryText: 'Headline',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'current_company') {
      const value = this.profile.currentCompany ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'building',
          primaryText: value,
          secondaryText: 'Current Company',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'current_title') {
      const value = this.profile.currentRole ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'briefcase',
          primaryText: value,
          secondaryText: 'Current Title',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'degree') {
      const value = this.profile.highestDegree ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'graduation-cap',
          primaryText: value,
          secondaryText: 'Highest Degree',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'university') {
      const value = this.profile.institution ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'building',
          primaryText: value,
          secondaryText: 'Institution',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'graduation_year') {
      const value = this.profile.graduationYear ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'calendar',
          primaryText: value,
          secondaryText: 'Graduation Year',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'work_authorization') {
      const value = this.profile.workAuthorization ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'check',
          primaryText: value,
          secondaryText: 'Work Authorization',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'visa_sponsorship') {
      const value = this.profile.visaSponsorship ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'clipboard',
          primaryText: value,
          secondaryText: 'Visa Sponsorship',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'notice_period') {
      const value = this.profile.noticePeriod ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'clock',
          primaryText: value,
          secondaryText: 'Notice Period',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'willing_to_relocate') {
      const value = this.profile.willingToRelocate ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'truck',
          primaryText: value,
          secondaryText: 'Relocation Preference',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'salary_expectation') {
      const value = this.profile.expectedSalary ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'dollar-sign',
          primaryText: value,
          secondaryText: 'Expected Compensation',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'current_salary') {
      const value = this.profile.currentSalary ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'dollar-sign',
          primaryText: value,
          secondaryText: 'Current Compensation',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'bio_summary') {
      const value = this.profile.bioSummary ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'file-text',
          primaryText: value.length > 50 ? `${value.slice(0, 47)}...` : value,
          secondaryText: 'Bio / Summary',
          value,
          action: 'fill_text',
        });
      }
    }

    if (
      (fieldType === 'website' || fieldType === 'portfolio') &&
      this.profile.customLinks &&
      this.profile.customLinks.length > 0
    ) {
      const maximumLinks = this.profile.customLinks.slice(0, 3);
      for (const customLink of maximumLinks) {
        if (customLink.url && customLink.url.trim().length > 0) {
          suggestions.push({
            icon: 'link',
            primaryText: customLink.label,
            secondaryText: customLink.url,
            value: customLink.url,
            action: 'fill_text',
          });
        }
      }
    }

    if (
      this.profile.customFields &&
      classification.visibleLabel.trim().length > 0
    ) {
      const normalizedVisibleLabel = classification.visibleLabel
        .trim()
        .toLowerCase();

      for (const customField of this.profile.customFields) {
        if (!customField.value || customField.value.trim().length === 0) {
          continue;
        }

        const normalizedCustomLabel = customField.label.trim().toLowerCase();
        const matchesLabel =
          normalizedVisibleLabel.includes(normalizedCustomLabel) ||
          normalizedCustomLabel.includes(normalizedVisibleLabel);

        if (matchesLabel) {
          suggestions.push({
            icon: 'tag',
            primaryText: customField.value,
            secondaryText: customField.label,
            value: customField.value,
            action: 'fill_text',
          });
        }
      }
    }

    if (classification.inputKind === 'select') {
      return suggestions
        .filter((suggestion) => suggestion.value.trim().length > 0)
        .map((suggestion) => ({
          ...suggestion,
          action: 'fill_select' as const,
        }));
    }

    return suggestions.filter(
      (suggestion) =>
        suggestion.action === 'skills_cycle' ||
        suggestion.value.trim().length > 0
    );
  }

  private buildSkillsSuggestions(): OverlaySuggestion[] {
    const skills = this.profile.skills;
    if (skills.length === 0) {
      return [];
    }

    const joinedSkills = skills.join(', ');
    const previewSkills =
      joinedSkills.length > 40
        ? `${joinedSkills.slice(0, 40)}...`
        : joinedSkills;

    return [
      {
        icon: 'rotate-cw',
        primaryText: 'Cycle One-by-One',
        secondaryText: `${skills.length} skills via Enter key`,
        action: 'skills_cycle',
        value: '',
      },
      {
        icon: 'list',
        primaryText: 'Dump All',
        secondaryText: previewSkills,
        action: 'skills_dump',
        value: joinedSkills,
      },
    ];
  }

  private buildFallbackSuggestions(targetElement: HTMLElement): OverlaySuggestion[] {
    const suggestions: OverlaySuggestion[] = [];
    const isTextarea = targetElement.tagName.toLowerCase() === 'textarea';

    if (isTextarea && this.profile.bioSummary?.trim()) {
      suggestions.push({
        icon: 'file-text',
        primaryText:
          this.profile.bioSummary.length > 50
            ? `${this.profile.bioSummary.slice(0, 47)}...`
            : this.profile.bioSummary,
        secondaryText: 'Bio / Summary',
        value: this.profile.bioSummary,
        action: 'fill_text',
      });
    }

    if (this.profile.fullName?.trim()) {
      suggestions.push({
        icon: 'user',
        primaryText: this.profile.fullName.trim(),
        secondaryText: 'Full Name',
        value: this.profile.fullName.trim(),
        action: 'fill_text',
      });
    }

    if (this.profile.email?.trim()) {
      suggestions.push({
        icon: 'mail',
        primaryText: this.profile.email.trim(),
        secondaryText: 'Email Address',
        value: this.profile.email.trim(),
        action: 'fill_text',
      });
    }

    if (this.profile.phone?.trim()) {
      suggestions.push({
        icon: 'phone',
        primaryText: this.profile.phone.trim(),
        secondaryText: 'Phone Number',
        value: this.profile.phone.trim(),
        action: 'fill_text',
      });
    }

    if (this.profile.location?.trim()) {
      suggestions.push({
        icon: 'map-pin',
        primaryText: this.profile.location.trim(),
        secondaryText: 'Location',
        value: this.profile.location.trim(),
        action: 'fill_text',
      });
    }

    if (this.profile.linkedinUrl?.trim()) {
      suggestions.push({
        icon: 'link',
        primaryText: this.profile.linkedinUrl.trim(),
        secondaryText: 'LinkedIn',
        value: this.profile.linkedinUrl.trim(),
        action: 'fill_text',
      });
    }

    if (this.profile.githubUrl?.trim()) {
      suggestions.push({
        icon: 'link',
        primaryText: this.profile.githubUrl.trim(),
        secondaryText: 'GitHub',
        value: this.profile.githubUrl.trim(),
        action: 'fill_text',
      });
    }

    if (this.profile.portfolioUrl?.trim()) {
      suggestions.push({
        icon: 'globe',
        primaryText: this.profile.portfolioUrl.trim(),
        secondaryText: 'Portfolio',
        value: this.profile.portfolioUrl.trim(),
        action: 'fill_text',
      });
    }

    for (const field of this.profile.customFields ?? []) {
      if (field.value?.trim()) {
        suggestions.push({
          icon: 'tag',
          primaryText: field.value.trim(),
          secondaryText: field.label,
          value: field.value.trim(),
          action: 'fill_text',
        });
      }
    }

    return suggestions.slice(0, 8);
  }

  private buildContactSuggestions(
    fieldType: FieldType
  ): OverlaySuggestion[] {
    const suggestions: OverlaySuggestion[] = [];
    const nameParts = this.profile.fullName
      ? this.profile.fullName.trim().split(/\s+/)
      : [];

    if (fieldType === 'first_name') {
      const firstNameValue = (
        this.profile.firstName?.trim() ||
        (nameParts.length > 0 ? nameParts[0] : '') ||
        ''
      ).trim();

      if (firstNameValue) {
        suggestions.push({
          icon: 'user',
          primaryText: firstNameValue,
          secondaryText: 'First Name',
          value: firstNameValue,
          action: 'fill_text',
        });
      }

      const fullNameValue = (this.profile.fullName ?? '').trim();
      if (fullNameValue && fullNameValue !== firstNameValue) {
        suggestions.push({
          icon: 'user',
          primaryText: fullNameValue,
          secondaryText: 'Full Name',
          value: fullNameValue,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'last_name') {
      const lastNameValue = (
        this.profile.lastName?.trim() ||
        (nameParts.length > 1 ? nameParts[nameParts.length - 1] : '') ||
        ''
      ).trim();

      if (lastNameValue) {
        suggestions.push({
          icon: 'user',
          primaryText: lastNameValue,
          secondaryText: 'Last Name',
          value: lastNameValue,
          action: 'fill_text',
        });
      }

      const fullNameValue = (this.profile.fullName ?? '').trim();
      if (fullNameValue && fullNameValue !== lastNameValue) {
        suggestions.push({
          icon: 'user',
          primaryText: fullNameValue,
          secondaryText: 'Full Name',
          value: fullNameValue,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'full_name') {
      const fullNameValue = (this.profile.fullName ?? '').trim();
      if (fullNameValue) {
        suggestions.push({
          icon: 'user',
          primaryText: fullNameValue,
          secondaryText: 'Full Name',
          value: fullNameValue,
          action: 'fill_text',
        });
      }

      const firstNameValue = (
        this.profile.firstName?.trim() ||
        (nameParts.length > 0 ? nameParts[0] : '') ||
        ''
      ).trim();
      if (firstNameValue && firstNameValue !== fullNameValue) {
        suggestions.push({
          icon: 'user',
          primaryText: firstNameValue,
          secondaryText: 'First Name',
          value: firstNameValue,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'email') {
      const value = this.profile.email ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'mail',
          primaryText: value,
          secondaryText: 'Email Address',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'phone') {
      const value = this.profile.phone ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'phone',
          primaryText: value,
          secondaryText: 'Phone Number',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'location') {
      const value = this.profile.location ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'map-pin',
          primaryText: value,
          secondaryText: 'Location',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'country') {
      const value = this.profile.country ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'globe',
          primaryText: value,
          secondaryText: 'Country',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'linkedin') {
      const value = this.profile.linkedinUrl ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'link',
          primaryText: value,
          secondaryText: 'LinkedIn',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'github') {
      const value = this.profile.githubUrl ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'link',
          primaryText: value,
          secondaryText: 'GitHub',
          value,
          action: 'fill_text',
        });
      }
    } else if (fieldType === 'portfolio' || fieldType === 'website') {
      const value = this.profile.portfolioUrl ?? '';
      if (value.trim()) {
        suggestions.push({
          icon: 'globe',
          primaryText: value,
          secondaryText: 'Portfolio',
          value,
          action: 'fill_text',
        });
      }
    }

    return suggestions;
  }

  private onOverlaySuggestionSelected(
    suggestion: OverlaySuggestion,
    target: HTMLElement
  ): void {
    this.isApplyingSuggestion = true;
    try {
      const action = suggestion.action ?? 'fill_text';

      if (action === 'skills_cycle') {
        void this.skillsInjector.cycleOneByOne(target, [...this.profile.skills]);
        return;
      }

      if (action === 'skills_dump') {
        this.skillsInjector.dumpAll(target, [...this.profile.skills]);
        return;
      }

      if (
        action === 'fill_select' ||
        target.tagName.toLowerCase() === 'select'
      ) {
        this.injector.injectSelectValue(
          target as HTMLSelectElement,
          suggestion.value
        );
        return;
      }

      if (
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        target.tagName.toLowerCase() === 'input' ||
        target.tagName.toLowerCase() === 'textarea'
      ) {
        this.injector.injectTextValue(
          target as HTMLInputElement | HTMLTextAreaElement,
          suggestion.value
        );
      }
    } finally {
      this.isApplyingSuggestion = false;
    }
  }
}
