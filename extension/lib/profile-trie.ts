import { FieldType, InputKind, OverlaySuggestion, QuickFillProfile } from './types';

/**
 * Search options controlling Trie suggestion ranking and action formatting.
 */
export interface TrieSearchOptions {
  preferredFieldType?: FieldType;
  inputKind?: InputKind;
  limit?: number;
}

interface IndexedProfileEntry {
  readonly id: number;
  readonly fieldTypes: ReadonlyArray<FieldType>;
  readonly fieldName: string;
  readonly content: string;
  readonly normalizedName: string;
  readonly normalizedContent: string;
  readonly suggestion: OverlaySuggestion;
}

interface TrieHitMetadata {
  readonly entryId: number;
  readonly source: 'content' | 'name';
  readonly isFullPrefix: boolean;
}

class TrieNode {
  public readonly children: Map<string, TrieNode> = new Map();
  public readonly hits: Map<string, TrieHitMetadata> = new Map();
}

/**
 * Prefix Trie indexing saved candidate profile fields by both saved field name and value content
 * for LSP-style live typing autocomplete.
 */
export class ProfileSuggestionTrie {
  private readonly root: TrieNode = new TrieNode();
  private readonly entries: IndexedProfileEntry[] = [];

  /**
   * Builds a searchable prefix Trie from all populated fields in the candidate profile.
   */
  public constructor(profile: QuickFillProfile) {
    this.buildFromProfile(profile);
  }

  /**
   * Queries the Trie using typed input text, matching against both saved field contents and names.
   */
  public search(
    query: string,
    options: TrieSearchOptions = {}
  ): OverlaySuggestion[] {
    const normalizedQuery = query.trim().toLowerCase();
    if (!normalizedQuery) {
      return [];
    }

    const queryTokens = this.tokenizeQuery(normalizedQuery);
    if (queryTokens.length === 0) {
      return [];
    }

    const tokenHitMaps: Array<Map<number, { score: number }>> = [];
    for (const token of queryTokens) {
      const node = this.traversePrefix(token);
      if (!node || node.hits.size === 0) {
        return [];
      }
      const perTokenScores = new Map<number, { score: number }>();
      for (const hit of node.hits.values()) {
        const entry = this.entries[hit.entryId];
        if (!entry) {
          continue;
        }
        const hitScore = this.computeHitScore(
          entry,
          hit,
          normalizedQuery,
          token,
          options.preferredFieldType
        );
        const existing = perTokenScores.get(hit.entryId);
        if (!existing || hitScore > existing.score) {
          perTokenScores.set(hit.entryId, { score: hitScore });
        }
      }
      tokenHitMaps.push(perTokenScores);
    }

    const intersectedScores = new Map<number, number>();
    const firstTokenHits = tokenHitMaps[0];
    if (!firstTokenHits) {
      return [];
    }

    for (const [entryId, firstScoreObj] of firstTokenHits.entries()) {
      let combinedScore = firstScoreObj.score;
      let matchesAllTokens = true;
      for (let i = 1; i < tokenHitMaps.length; i += 1) {
        const otherMap = tokenHitMaps[i];
        const otherHit = otherMap?.get(entryId);
        if (!otherHit) {
          matchesAllTokens = false;
          break;
        }
        combinedScore += otherHit.score;
      }
      if (matchesAllTokens) {
        intersectedScores.set(entryId, combinedScore);
      }
    }

    const rankedEntries = Array.from(intersectedScores.entries())
      .map(([entryId, score]) => ({
        entry: this.entries[entryId],
        score,
      }))
      .filter((item): item is { entry: IndexedProfileEntry; score: number } =>
        Boolean(item.entry)
      );

    rankedEntries.sort((left, right) => {
      if (right.score !== left.score) {
        return right.score - left.score;
      }
      const fieldCompare = left.entry.fieldName.localeCompare(right.entry.fieldName);
      if (fieldCompare !== 0) {
        return fieldCompare;
      }
      return left.entry.content.localeCompare(right.entry.content);
    });

    const maxResults = options.limit ?? 8;
    const isSelectInput = options.inputKind === 'select';
    const deduplicated: OverlaySuggestion[] = [];
    const seenKeys = new Set<string>();

    for (const item of rankedEntries) {
      const suggestion = item.entry.suggestion;
      if (
        isSelectInput &&
        (suggestion.action === 'skills_cycle' || suggestion.action === 'skills_dump')
      ) {
        continue;
      }
      const effectiveAction = isSelectInput
        ? ('fill_select' as const)
        : (suggestion.action ?? 'fill_text');
      const dedupeKey = `${effectiveAction}|${suggestion.value.toLowerCase()}|${(suggestion.secondaryText ?? '').toLowerCase()}`;
      if (seenKeys.has(dedupeKey)) {
        continue;
      }
      seenKeys.add(dedupeKey);
      deduplicated.push({
        ...suggestion,
        action: effectiveAction,
      });
      if (deduplicated.length >= maxResults) {
        break;
      }
    }

    return deduplicated;
  }

  private buildFromProfile(profile: QuickFillProfile): void {
    const nameParts = profile.fullName?.trim()
      ? profile.fullName.trim().split(/\s+/)
      : [];
    const derivedFirstName =
      profile.firstName?.trim() || (nameParts.length > 0 ? nameParts[0] : '') || '';
    const derivedLastName =
      profile.lastName?.trim() ||
      (nameParts.length > 1 ? nameParts[nameParts.length - 1] : '') ||
      '';

    this.addEntry(['full_name', 'first_name', 'last_name'], 'Full Name', profile.fullName, 'user');
    this.addEntry(['first_name', 'full_name'], 'First Name', derivedFirstName, 'user');
    this.addEntry(['last_name', 'full_name'], 'Last Name', derivedLastName, 'user');
    this.addEntry(['email'], 'Email Address', profile.email, 'mail');
    this.addEntry(['phone'], 'Phone Number', profile.phone, 'phone');
    this.addEntry(['location'], 'Location', profile.location, 'map-pin');
    this.addEntry(['country'], 'Country', profile.country, 'globe');
    this.addEntry(['professional_headline'], 'Headline', profile.professionalHeadline, 'briefcase');
    this.addEntry(['current_company'], 'Current Company', profile.currentCompany, 'building');
    this.addEntry(['current_title'], 'Current Title', profile.currentRole, 'briefcase');
    this.addEntry(['degree'], 'Highest Degree', profile.highestDegree, 'graduation-cap');
    this.addEntry(['university'], 'Institution', profile.institution, 'building');
    this.addEntry(['graduation_year'], 'Graduation Year', profile.graduationYear, 'calendar');
    this.addEntry(['work_authorization'], 'Work Authorization', profile.workAuthorization, 'check');
    this.addEntry(['visa_sponsorship'], 'Visa Sponsorship', profile.visaSponsorship, 'clipboard');
    this.addEntry(['notice_period'], 'Notice Period', profile.noticePeriod, 'clock');
    this.addEntry(['willing_to_relocate'], 'Relocation Preference', profile.willingToRelocate, 'truck');
    this.addEntry(['salary_expectation'], 'Expected Compensation', profile.expectedSalary, 'dollar-sign');
    this.addEntry(['current_salary'], 'Current Compensation', profile.currentSalary, 'dollar-sign');
    this.addEntry(['linkedin'], 'LinkedIn', profile.linkedinUrl, 'link');
    this.addEntry(['github'], 'GitHub', profile.githubUrl, 'link');
    this.addEntry(['portfolio', 'website'], 'Portfolio', profile.portfolioUrl, 'globe');

    const bio = profile.bioSummary?.trim() ?? '';
    if (bio) {
      this.addCustomSuggestionEntry(
        ['bio_summary', 'open_ended_question'],
        'Bio / Summary',
        bio,
        {
          icon: 'file-text',
          primaryText: bio.length > 50 ? `${bio.slice(0, 47)}...` : bio,
          secondaryText: 'Bio / Summary',
          value: bio,
          action: 'fill_text',
        }
      );
    }

    for (const customLink of profile.customLinks ?? []) {
      const label = customLink.label?.trim() ?? '';
      const url = customLink.url?.trim() ?? '';
      if (url) {
        this.addCustomSuggestionEntry(['website', 'portfolio'], label || 'Custom Link', url, {
          icon: 'link',
          primaryText: label || url,
          secondaryText: url,
          value: url,
          action: 'fill_text',
        });
      }
    }

    for (const customField of profile.customFields ?? []) {
      const label = customField.label?.trim() ?? '';
      const value = customField.value?.trim() ?? '';
      if (value) {
        this.addEntry(['open_ended_question', 'unknown'], label || 'Custom Field', value, 'tag');
      }
    }

    const skills = (profile.skills ?? []).map((s) => s.trim()).filter(Boolean);
    if (skills.length > 0) {
      const joinedSkills = skills.join(', ');
      const previewSkills =
        joinedSkills.length > 40 ? `${joinedSkills.slice(0, 40)}...` : joinedSkills;
      this.addCustomSuggestionEntry(['skills'], 'Skills Cycle One-by-One', joinedSkills, {
        icon: 'rotate-cw',
        primaryText: 'Cycle One-by-One',
        secondaryText: `${skills.length} skills via Enter key`,
        action: 'skills_cycle',
        value: '',
      });
      this.addCustomSuggestionEntry(['skills'], 'Skills Dump All', joinedSkills, {
        icon: 'list',
        primaryText: 'Dump All',
        secondaryText: previewSkills,
        action: 'skills_dump',
        value: joinedSkills,
      });
      for (const skill of skills) {
        this.addEntry(['skills'], 'Skill', skill, 'tag');
      }
    }
  }

  private addEntry(
    fieldTypes: FieldType[],
    fieldName: string,
    rawContent: string | undefined,
    icon: string
  ): void {
    const content = rawContent?.trim() ?? '';
    if (!content) {
      return;
    }
    this.addCustomSuggestionEntry(fieldTypes, fieldName, content, {
      icon,
      primaryText: content.length > 60 ? `${content.slice(0, 57)}...` : content,
      secondaryText: fieldName,
      value: content,
      action: 'fill_text',
    });
  }

  private addCustomSuggestionEntry(
    fieldTypes: FieldType[],
    fieldName: string,
    content: string,
    suggestion: OverlaySuggestion
  ): void {
    const entryId = this.entries.length;
    const normalizedName = fieldName.trim().toLowerCase();
    const normalizedContent = content.trim().toLowerCase();

    const entry: IndexedProfileEntry = {
      id: entryId,
      fieldTypes,
      fieldName: fieldName.trim(),
      content: content.trim(),
      normalizedName,
      normalizedContent,
      suggestion,
    };
    this.entries.push(entry);

    if (normalizedContent) {
      this.insertTerm(normalizedContent, {
        entryId,
        source: 'content',
        isFullPrefix: true,
      });
      for (const token of this.tokenizeText(normalizedContent)) {
        this.insertTerm(token, {
          entryId,
          source: 'content',
          isFullPrefix: false,
        });
      }
    }

    if (normalizedName) {
      this.insertTerm(normalizedName, {
        entryId,
        source: 'name',
        isFullPrefix: true,
      });
      for (const token of this.tokenizeText(normalizedName)) {
        this.insertTerm(token, {
          entryId,
          source: 'name',
          isFullPrefix: false,
        });
      }
    }
  }

  private insertTerm(term: string, metadata: TrieHitMetadata): void {
    if (!term) {
      return;
    }
    let currentNode = this.root;
    const hitKey = `${metadata.entryId}:${metadata.source}`;
    for (let i = 0; i < term.length; i += 1) {
      const char = term[i];
      if (!char) {
        continue;
      }
      let childNode = currentNode.children.get(char);
      if (!childNode) {
        childNode = new TrieNode();
        currentNode.children.set(char, childNode);
      }
      currentNode = childNode;
      const existingHit = currentNode.hits.get(hitKey);
      if (!existingHit || (!existingHit.isFullPrefix && metadata.isFullPrefix)) {
        currentNode.hits.set(hitKey, metadata);
      }
    }
  }

  private traversePrefix(prefix: string): TrieNode | null {
    let currentNode = this.root;
    for (let i = 0; i < prefix.length; i += 1) {
      const char = prefix[i];
      if (!char) {
        continue;
      }
      const nextNode = currentNode.children.get(char);
      if (!nextNode) {
        return null;
      }
      currentNode = nextNode;
    }
    return currentNode;
  }

  private computeHitScore(
    entry: IndexedProfileEntry,
    hit: TrieHitMetadata,
    fullQuery: string,
    token: string,
    preferredFieldType?: FieldType
  ): number {
    let score = 0;

    if (preferredFieldType && entry.fieldTypes.includes(preferredFieldType)) {
      score += 60;
    }

    if (hit.source === 'content') {
      if (entry.normalizedContent.startsWith(fullQuery)) {
        score += 45;
      } else if (hit.isFullPrefix) {
        score += 35;
      } else {
        score += 22;
      }
      if (entry.normalizedContent === fullQuery || entry.normalizedContent === token) {
        score += 20;
      }
    } else {
      if (entry.normalizedName.startsWith(fullQuery)) {
        score += 40;
      } else if (hit.isFullPrefix) {
        score += 30;
      } else {
        score += 18;
      }
      if (entry.normalizedName === fullQuery || entry.normalizedName === token) {
        score += 15;
      }
    }

    if (entry.suggestion.action === 'skills_cycle' || entry.suggestion.action === 'skills_dump') {
      score += 10;
    }

    return score;
  }

  private tokenizeQuery(normalizedQuery: string): string[] {
    const rawTokens = normalizedQuery.split(/\s+/).filter(Boolean);
    const expandedTokens: string[] = [];
    for (const token of rawTokens) {
      if (!expandedTokens.includes(token)) {
        expandedTokens.push(token);
      }
    }
    return expandedTokens;
  }

  private tokenizeText(normalizedText: string): string[] {
    const parts = normalizedText.split(/[\s_.,:;/@+\-()[\]{}|\\]+/).filter(Boolean);
    const uniqueParts: string[] = [];
    for (const part of parts) {
      if (!uniqueParts.includes(part)) {
        uniqueParts.push(part);
      }
      if (part.startsWith('https') || part.startsWith('http')) {
        continue;
      }
    }
    return uniqueParts;
  }
}
