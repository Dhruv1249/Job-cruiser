import { AdapterRegistry } from './adapters/adapter-registry';
import { JobPageMetadata } from './adapters/adapter-interface';
import { FieldClassifier } from './field-classifier';
import { InputInjector } from './input-injector';
import {
  CustomFormField,
  FieldType,
  QuickFillProfile,
} from './types';

/**
 * Metadata describing a visible form field that could not be matched to a saved value.
 */
export interface UnmatchedFieldSummary {
  label: string;
  fieldType: FieldType;
}

/**
 * Summary outcome returned after running whole-page form autofill.
 */
export interface PageAutofillResult {
  filledCount: number;
  skippedFilledCount: number;
  unmatchedFields: UnmatchedFieldSummary[];
}

/**
 * Options configuring whole-page form autofill execution.
 */
export interface PageAutofillOptions {
  overwriteExisting?: boolean;
}

/**
 * Candidate matched job enriched with tracked CRM application status for the active tab.
 */
export interface MatchedPageJobSummary {
  jobId: string;
  title: string;
  companyName: string;
  url: string;
  matchScore: number;
  applicationId?: string;
  status: string;
}

/**
 * Normalized tailored resume or cover letter entry for sidepanel listing and search.
 */
export interface TailoredDocListItem {
  id: string;
  kind: 'resume' | 'cover_letter';
  jobId: string;
  label: string;
  folderPath: string;
  createdAtMs: number;
  raw: Record<string, unknown>;
}

/**
 * Options filtering and limiting tailored document entries displayed in the sidepanel.
 */
export interface SelectTailoredDocsOptions {
  query?: string;
  matchedJobId?: string;
  defaultLimit?: number;
  searchLimit?: number;
}

const NON_AUTOFILL_INPUT_TYPES = new Set([
  'hidden',
  'submit',
  'button',
  'reset',
  'image',
  'file',
  'checkbox',
  'radio',
  'password',
  'search',
]);

const SKIPPED_CAPTURE_FIELD_TYPES = new Set<FieldType>([
  'resume_upload',
  'cover_letter_upload',
  'skills',
]);

/**
 * Resolves the stored candidate profile or custom answer matching a classified form field.
 */
export function resolveProfileValueForField(
  fieldType: FieldType,
  visibleLabel: string,
  profile: QuickFillProfile
): string {
  const nameParts = profile.fullName?.trim()
    ? profile.fullName.trim().split(/\s+/)
    : [];
  const derivedFirstName =
    profile.firstName?.trim() || (nameParts.length > 0 ? nameParts[0] : '') || '';
  const derivedLastName =
    profile.lastName?.trim() ||
    (nameParts.length > 1 ? nameParts[nameParts.length - 1] : '') ||
    '';

  let resolved = '';
  switch (fieldType) {
    case 'first_name':
      resolved = derivedFirstName;
      break;
    case 'last_name':
      resolved = derivedLastName;
      break;
    case 'full_name':
      resolved = profile.fullName ?? '';
      break;
    case 'email':
      resolved = profile.email ?? '';
      break;
    case 'phone':
      resolved = profile.phone ?? '';
      break;
    case 'location':
      resolved = profile.location ?? '';
      break;
    case 'country':
      resolved = profile.country ?? '';
      break;
    case 'professional_headline':
      resolved = profile.professionalHeadline ?? '';
      break;
    case 'linkedin':
      resolved = profile.linkedinUrl ?? '';
      break;
    case 'github':
      resolved = profile.githubUrl ?? '';
      break;
    case 'portfolio':
    case 'website':
      resolved = profile.portfolioUrl ?? '';
      if (!resolved.trim() && profile.customLinks?.length) {
        resolved = profile.customLinks[0]?.url ?? '';
      }
      break;
    case 'current_company':
      resolved = profile.currentCompany ?? '';
      break;
    case 'current_title':
      resolved = profile.currentRole ?? '';
      break;
    case 'degree':
      resolved = profile.highestDegree ?? '';
      break;
    case 'university':
      resolved = profile.institution ?? '';
      break;
    case 'graduation_year':
      resolved = profile.graduationYear ?? '';
      break;
    case 'work_authorization':
      resolved = profile.workAuthorization ?? '';
      break;
    case 'visa_sponsorship':
      resolved = profile.visaSponsorship ?? '';
      break;
    case 'notice_period':
      resolved = profile.noticePeriod ?? '';
      break;
    case 'willing_to_relocate':
      resolved = profile.willingToRelocate ?? '';
      break;
    case 'salary_expectation':
      resolved = profile.expectedSalary ?? '';
      break;
    case 'current_salary':
      resolved = profile.currentSalary ?? '';
      break;
    case 'bio_summary':
      resolved = profile.bioSummary ?? '';
      break;
    default:
      resolved = '';
      break;
  }

  if (resolved.trim()) {
    return resolved.trim();
  }

  const normalizedVisible = visibleLabel.trim().toLowerCase();
  if (normalizedVisible && profile.customFields?.length) {
    for (const customField of profile.customFields) {
      const candidateValue = customField.value?.trim() ?? '';
      const candidateLabel = customField.label?.trim().toLowerCase() ?? '';
      if (
        candidateValue &&
        candidateLabel &&
        (normalizedVisible.includes(candidateLabel) ||
          candidateLabel.includes(normalizedVisible))
      ) {
        return candidateValue;
      }
    }
  }

  return '';
}

/**
 * Fills all recognized empty application form inputs and selects within the provided DOM root.
 */
export function fillPageFields(
  root: Document | Element,
  profile: QuickFillProfile,
  classifier: FieldClassifier,
  adapterRegistry: AdapterRegistry,
  injector: InputInjector,
  options: PageAutofillOptions = {}
): PageAutofillResult {
  const adapter = adapterRegistry.detectActiveAdapter();
  const elements = collectAutofillElements(root);

  let filledCount = 0;
  let skippedFilledCount = 0;
  const unmatchedFields: UnmatchedFieldSummary[] = [];
  const overwrite = Boolean(options.overwriteExisting);

  for (const element of elements) {
    const baseClassification = classifier.classify(element);
    const classification = adapter.enhanceClassification(element, baseClassification);

    if (
      classification.fieldType === 'skills' ||
      classification.fieldType === 'resume_upload' ||
      classification.fieldType === 'cover_letter_upload'
    ) {
      continue;
    }

    const currentValue = readControlValue(element);
    if (!overwrite && currentValue.trim().length > 0 && element.tagName.toLowerCase() !== 'select') {
      skippedFilledCount += 1;
      continue;
    }

    if (
      !overwrite &&
      element.tagName.toLowerCase() === 'select' &&
      (element as HTMLSelectElement).selectedIndex > 0 &&
      currentValue.trim().length > 0
    ) {
      skippedFilledCount += 1;
      continue;
    }

    const candidateValue = resolveProfileValueForField(
      classification.fieldType,
      classification.visibleLabel,
      profile
    );

    if (!candidateValue) {
      if (classification.visibleLabel.trim()) {
        unmatchedFields.push({
          label: classification.visibleLabel.trim(),
          fieldType: classification.fieldType,
        });
      }
      continue;
    }

    if (element.tagName.toLowerCase() === 'select') {
      const injected = injector.injectSelectValue(
        element as HTMLSelectElement,
        candidateValue
      );
      if (injected) {
        filledCount += 1;
      }
      continue;
    }

    injector.injectTextValue(
      element as HTMLInputElement | HTMLTextAreaElement,
      candidateValue
    );
    filledCount += 1;
  }

  return {
    filledCount,
    skippedFilledCount,
    unmatchedFields,
  };
}

/**
 * Scans filled text fields on the page for new non-empty answers absent from the candidate Vault.
 */
export function collectSaveableAnswers(
  root: Document | Element,
  profile: QuickFillProfile,
  classifier: FieldClassifier,
  adapterRegistry: AdapterRegistry
): CustomFormField[] {
  const adapter = adapterRegistry.detectActiveAdapter();
  const elements = collectAutofillElements(root);
  const existingValueSet = buildNormalizedExistingValueSet(profile);
  const candidates: CustomFormField[] = [];
  const seenPairs = new Set<string>();

  for (const element of elements) {
    if (element.tagName.toLowerCase() === 'select') {
      continue;
    }

    const rawValue = readControlValue(element).trim();
    if (rawValue.length < 2) {
      continue;
    }

    const baseClassification = classifier.classify(element);
    const classification = adapter.enhanceClassification(element, baseClassification);
    if (SKIPPED_CAPTURE_FIELD_TYPES.has(classification.fieldType)) {
      continue;
    }

    const label = classification.visibleLabel.trim();
    if (label.length < 3) {
      continue;
    }

    const normalizedValue = rawValue.toLowerCase();
    const matchedStandard = resolveProfileValueForField(
      classification.fieldType,
      label,
      profile
    )
      .trim()
      .toLowerCase();

    if (normalizedValue === matchedStandard || existingValueSet.has(normalizedValue)) {
      continue;
    }

    const pairKey = `${label.toLowerCase()}|${normalizedValue}`;
    if (seenPairs.has(pairKey)) {
      continue;
    }
    seenPairs.add(pairKey);

    candidates.push({
      id: buildCapturedFieldId(label),
      label,
      value: rawValue,
      category: 'Page Capture',
    });
  }

  return candidates;
}

/**
 * Matches the current browser page metadata against fetched Job Cruiser jobs and CRM applications.
 */
export function matchJobForPage(
  jobs: Array<Record<string, unknown>>,
  applications: Array<Record<string, unknown>>,
  pageContext: JobPageMetadata | null
): MatchedPageJobSummary | null {
  if (!pageContext) {
    return null;
  }

  const normalizeUrl = (raw: string): string => {
    try {
      const parsed = new URL(raw);
      return `${parsed.hostname.toLowerCase().replace(/^www\./, '')}${parsed.pathname.replace(/\/+$/, '').toLowerCase()}`;
    } catch {
      return raw.trim().toLowerCase().split('?')[0]?.replace(/\/+$/, '') ?? '';
    }
  };

  const targetUrlKey = normalizeUrl(pageContext.jobUrl || '');
  const targetCompany = (pageContext.companyName ?? '').trim().toLowerCase();
  const targetTitle = (pageContext.jobTitle ?? '').trim().toLowerCase();

  const appsByJobId = new Map<string, { applicationId: string; status: string }>();
  for (const app of applications) {
    const jobId = String(app.job_id ?? '').trim();
    if (!jobId) {
      continue;
    }
    appsByJobId.set(jobId, {
      applicationId: String(app.application_id ?? app.id ?? ''),
      status: String(app.status ?? 'unapplied'),
    });
  }

  let bestMatch: { score: number; summary: MatchedPageJobSummary } | null = null;

  for (const rawJob of jobs) {
    const jobId = String(rawJob.job_id ?? rawJob.id ?? '').trim();
    if (!jobId) {
      continue;
    }
    const jobUrl = String(rawJob.url ?? '');
    const companyName = String(rawJob.company ?? rawJob.company_name ?? '').trim();
    const title = String(rawJob.title ?? '').trim();
    const normalizedJobUrl = normalizeUrl(jobUrl);

    let score = 0;
    if (targetUrlKey && normalizedJobUrl && targetUrlKey === normalizedJobUrl) {
      score += 100;
    } else if (
      targetUrlKey &&
      normalizedJobUrl &&
      (targetUrlKey.includes(normalizedJobUrl) || normalizedJobUrl.includes(targetUrlKey))
    ) {
      score += 65;
    }

    if (targetCompany && companyName.toLowerCase().includes(targetCompany)) {
      score += 20;
    }
    if (targetTitle && title.toLowerCase().includes(targetTitle)) {
      score += 25;
    }

    if (score === 0) {
      continue;
    }

    const trackedApp = appsByJobId.get(jobId);
    const summary: MatchedPageJobSummary = {
      jobId,
      title,
      companyName,
      url: jobUrl,
      matchScore: Number(rawJob.match_score ?? 0),
      applicationId: trackedApp?.applicationId,
      status: trackedApp?.status ?? String(rawJob.application_status ?? 'unapplied'),
    };

    if (!bestMatch || score > bestMatch.score) {
      bestMatch = { score, summary };
    }
  }

  return bestMatch?.summary ?? null;
}

/**
 * Filters and orders tailored resumes and cover letters, showing only recent entries unless searching.
 */
export function selectVisibleTailoredDocs(
  resumes: Array<Record<string, unknown>>,
  coverLetters: Array<Record<string, unknown>>,
  options: SelectTailoredDocsOptions = {}
): TailoredDocListItem[] {
  const toItem = (
    raw: Record<string, unknown>,
    kind: 'resume' | 'cover_letter'
  ): TailoredDocListItem | null => {
    const id = String(raw.id ?? '').trim();
    if (!id) {
      return null;
    }
    const status = String(raw.status ?? 'ready').trim().toLowerCase();
    if (status === 'failed') {
      return null;
    }
    const rawCreated = String(raw.created_at ?? '');
    const parsedTime = Date.parse(rawCreated);
    return {
      id,
      kind,
      jobId: String(raw.job_id ?? '').trim(),
      label: String(
        raw.label ?? (kind === 'resume' ? 'Tailored Resume' : 'Tailored Cover Letter')
      ).trim(),
      folderPath: String(raw.overleaf_folder_path ?? '').trim(),
      createdAtMs: Number.isFinite(parsedTime) ? parsedTime : 0,
      raw,
    };
  };

  const combined: TailoredDocListItem[] = [];
  for (const item of resumes) {
    const parsed = toItem(item, 'resume');
    if (parsed) {
      combined.push(parsed);
    }
  }
  for (const item of coverLetters) {
    const parsed = toItem(item, 'cover_letter');
    if (parsed) {
      combined.push(parsed);
    }
  }

  const trimmedQuery = (options.query ?? '').trim().toLowerCase();
  const matchedJobId = (options.matchedJobId ?? '').trim();

  combined.sort((left, right) => {
    if (!trimmedQuery && matchedJobId) {
      const leftMatches = left.jobId === matchedJobId ? 1 : 0;
      const rightMatches = right.jobId === matchedJobId ? 1 : 0;
      if (rightMatches !== leftMatches) {
        return rightMatches - leftMatches;
      }
    }
    return right.createdAtMs - left.createdAtMs;
  });

  if (!trimmedQuery) {
    const defaultLimit = options.defaultLimit ?? 2;
    return combined.slice(0, defaultLimit);
  }

  const searchLimit = options.searchLimit ?? 8;
  return combined
    .filter((item) => {
      const typeToken = item.kind === 'resume' ? 'cv resume' : 'cl cover letter';
      const searchable = `${item.label} ${item.folderPath} ${typeToken}`.toLowerCase();
      return searchable.includes(trimmedQuery);
    })
    .slice(0, searchLimit);
}

/**
 * Counts interactive editable controls inside a DOM root.
 */
export function countAutofillControls(root: Document | Element): number {
  return collectAutofillElements(root).length;
}

function collectAutofillElements(root: Document | Element): HTMLElement[] {
  const candidates = Array.from(
    root.querySelectorAll('input, textarea, select')
  ) as HTMLElement[];

  return candidates.filter((element) => {
    if (element.hasAttribute('disabled') || element.hasAttribute('readonly')) {
      return false;
    }
    const tag = element.tagName.toLowerCase();
    if (tag === 'input') {
      const inputType = (element.getAttribute('type') ?? 'text').toLowerCase();
      if (NON_AUTOFILL_INPUT_TYPES.has(inputType)) {
        return false;
      }
    }
    return true;
  });
}

function readControlValue(element: HTMLElement): string {
  const tag = element.tagName.toLowerCase();
  if (tag === 'select') {
    return (element as HTMLSelectElement).value ?? '';
  }
  return (element as HTMLInputElement | HTMLTextAreaElement).value ?? '';
}

function buildNormalizedExistingValueSet(profile: QuickFillProfile): Set<string> {
  const existing = new Set<string>();
  const standardValues = [
    profile.fullName,
    profile.firstName,
    profile.lastName,
    profile.email,
    profile.phone,
    profile.location,
    profile.country,
    profile.professionalHeadline,
    profile.linkedinUrl,
    profile.githubUrl,
    profile.portfolioUrl,
    profile.currentCompany,
    profile.currentRole,
    profile.highestDegree,
    profile.institution,
    profile.graduationYear,
    profile.workAuthorization,
    profile.visaSponsorship,
    profile.noticePeriod,
    profile.willingToRelocate,
    profile.expectedSalary,
    profile.currentSalary,
    profile.bioSummary,
  ];
  for (const val of standardValues) {
    const cleaned = val?.trim().toLowerCase();
    if (cleaned) {
      existing.add(cleaned);
    }
  }
  for (const link of profile.customLinks ?? []) {
    const cleaned = link.url?.trim().toLowerCase();
    if (cleaned) {
      existing.add(cleaned);
    }
  }
  for (const field of profile.customFields ?? []) {
    const cleaned = field.value?.trim().toLowerCase();
    if (cleaned) {
      existing.add(cleaned);
    }
  }
  return existing;
}

function buildCapturedFieldId(label: string): string {
  const slug = label
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^_+|_+$/g, '')
    .slice(0, 32);
  return `captured_${slug || 'field'}`;
}
