import { beforeEach, describe, expect, it } from 'vitest';
import { AdapterRegistry } from '../lib/adapters/adapter-registry';
import { FieldClassifier } from '../lib/field-classifier';
import { InputInjector } from '../lib/input-injector';
import {
  collectSaveableAnswers,
  fillPageFields,
  matchJobForPage,
  resolveProfileValueForField,
  selectVisibleTailoredDocs,
} from '../lib/page-autofill';
import { QuickFillProfile } from '../lib/types';

describe('page-autofill', () => {
  const classifier = new FieldClassifier();
  const registry = new AdapterRegistry();
  const injector = new InputInjector();

  const profile: QuickFillProfile = {
    fullName: 'Ada Lovelace',
    firstName: 'Ada',
    lastName: 'Lovelace',
    email: 'ada@engine.org',
    phone: '+44 20 7946 0958',
    location: 'London, UK',
    country: 'United Kingdom',
    linkedinUrl: 'https://linkedin.com/in/adalovelace',
    githubUrl: 'https://github.com/adalovelace',
    portfolioUrl: 'https://ada.dev',
    currentCompany: 'Analytical Labs',
    currentRole: 'Principal Engineer',
    workAuthorization: 'Yes',
    visaSponsorship: 'No',
    noticePeriod: '2 weeks',
    willingToRelocate: 'Yes',
    expectedSalary: '180000',
    bioSummary: 'Built symbolic computing algorithms.',
    skills: ['TypeScript', 'Go'],
    customLinks: [],
    customFields: [
      {
        id: 'cf-clearance',
        label: 'Security Clearance',
        value: 'Active DV',
        category: 'Legal',
      },
    ],
  };

  beforeEach(() => {
    document.body.innerHTML = '';
  });

  it('fills recognized empty form inputs and selects while skipping already filled fields', () => {
    document.body.innerHTML = `
      <form>
        <label for="fn">First Name</label>
        <input id="fn" name="first_name" type="text" value="" />

        <label for="ln">Last Name</label>
        <input id="ln" name="last_name" type="text" value="ExistingLast" />

        <label for="em">Email</label>
        <input id="em" name="email" type="email" value="" />

        <label for="wa">Are you authorized to work?</label>
        <select id="wa" name="work_authorization">
          <option value="">Select</option>
          <option value="Yes">Yes</option>
          <option value="No">No</option>
        </select>

        <label for="sc">Security Clearance</label>
        <input id="sc" type="text" value="" />

        <label for="unk">Favorite Algorithm Essay</label>
        <textarea id="unk"></textarea>
      </form>
    `;

    const result = fillPageFields(document, profile, classifier, registry, injector);

    expect(result.filledCount).toBe(4);
    expect(result.skippedFilledCount).toBe(1);
    expect((document.getElementById('fn') as HTMLInputElement).value).toBe('Ada');
    expect((document.getElementById('ln') as HTMLInputElement).value).toBe('ExistingLast');
    expect((document.getElementById('em') as HTMLInputElement).value).toBe('ada@engine.org');
    expect((document.getElementById('wa') as HTMLSelectElement).value).toBe('Yes');
    expect((document.getElementById('sc') as HTMLInputElement).value).toBe('Active DV');
    expect(result.unmatchedFields).toEqual([
      expect.objectContaining({ label: 'Favorite Algorithm Essay' }),
    ]);
  });

  it('resolves full name, links, and custom fields from profile', () => {
    expect(resolveProfileValueForField('github', 'GitHub Profile', profile)).toBe(
      'https://github.com/adalovelace'
    );
    expect(resolveProfileValueForField('unknown', 'Security Clearance', profile)).toBe(
      'Active DV'
    );
  });

  it('collects new non-empty answers that are not already stored in profile or customFields', () => {
    document.body.innerHTML = `
      <form>
        <label for="em">Email</label>
        <input id="em" name="email" value="ada@engine.org" />

        <label for="why">Why do you want to join Turing Co?</label>
        <textarea id="why">I love formal verification and compiler optimization.</textarea>

        <label for="sc">Security Clearance</label>
        <input id="sc" value="Active DV" />

        <label for="pw">Password</label>
        <input id="pw" type="password" value="secret123" />
      </form>
    `;

    const candidates = collectSaveableAnswers(document, profile, classifier, registry);

    expect(candidates).toHaveLength(1);
    expect(candidates[0]).toEqual(
      expect.objectContaining({
        label: 'Why do you want to join Turing Co?',
        value: 'I love formal verification and compiler optimization.',
        category: 'Page Capture',
      })
    );
  });

  it('matches current tab job context against backend jobs and CRM applications', () => {
    const matched = matchJobForPage(
      [
        {
          job_id: 'job-1',
          title: 'Staff Go Engineer',
          company: 'Stripe',
          url: 'https://boards.greenhouse.io/stripe/jobs/12345?gh_src=abc',
          match_score: 94,
          application_status: 'unapplied',
        },
      ],
      [
        {
          application_id: 'app-1',
          job_id: 'job-1',
          status: 'applied',
        },
      ],
      {
        jobUrl: 'https://boards.greenhouse.io/stripe/jobs/12345',
        companyName: 'Stripe',
        jobTitle: 'Staff Go Engineer',
        isApplicationPage: true,
      }
    );

    expect(matched?.jobId).toBe('job-1');
    expect(matched?.applicationId).toBe('app-1');
    expect(matched?.status).toBe('applied');
    expect(matched?.matchScore).toBe(94);
  });

  it('shows only 2 recent tailored docs by default and searches across all docs when query is entered', () => {
    const resumes = [
      {
        id: 'cv-1',
        job_id: 'j-1',
        label: 'twilio — Software Engineer Intern (2026-09-21)',
        created_at: '2026-09-21T10:00:00Z',
        status: 'ready',
      },
      {
        id: 'cv-2',
        job_id: 'j-2',
        label: 'Vaanee AI Labs — Agentic AI Engineer (2026-09-20)',
        created_at: '2026-09-20T10:00:00Z',
        status: 'ready',
      },
      {
        id: 'cv-3',
        job_id: 'j-3',
        label: 'Stripe — Platform Backend (2026-09-18)',
        created_at: '2026-09-18T10:00:00Z',
        status: 'ready',
      },
      {
        id: 'cv-failed',
        job_id: 'j-4',
        label: 'Failed Draft',
        created_at: '2026-09-22T10:00:00Z',
        status: 'failed',
      },
    ];
    const coverLetters = [
      {
        id: 'cl-1',
        job_id: 'j-3',
        label: 'Stripe — Platform Backend Cover Letter (2026-09-19)',
        created_at: '2026-09-19T12:00:00Z',
        status: 'ready',
      },
    ];

    const defaultTwo = selectVisibleTailoredDocs(resumes, coverLetters, {
      query: '',
      defaultLimit: 2,
    });
    expect(defaultTwo).toHaveLength(2);
    expect(defaultTwo.map((d) => d.id)).toEqual(['cv-1', 'cv-2']);

    const searchStripe = selectVisibleTailoredDocs(resumes, coverLetters, {
      query: 'stripe',
      defaultLimit: 2,
    });
    expect(searchStripe.map((d) => d.id)).toEqual(['cl-1', 'cv-3']);

    const prioritizedForStripe = selectVisibleTailoredDocs(resumes, coverLetters, {
      query: '',
      matchedJobId: 'j-3',
      defaultLimit: 2,
    });
    expect(prioritizedForStripe.map((d) => d.id)).toEqual(['cl-1', 'cv-3']);
  });
});
