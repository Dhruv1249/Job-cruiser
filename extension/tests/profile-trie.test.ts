import { describe, expect, it } from 'vitest';
import { ProfileSuggestionTrie } from '../lib/profile-trie';
import { QuickFillProfile } from '../lib/types';

describe('ProfileSuggestionTrie', () => {
  const sampleProfile: QuickFillProfile = {
    fullName: 'Ada Lovelace',
    firstName: 'Ada',
    lastName: 'Lovelace',
    email: 'ada.lovelace@analytical.engine',
    phone: '+44 20 7946 0958',
    location: 'London, United Kingdom',
    country: 'United Kingdom',
    professionalHeadline: 'Mathematician & First Computer Programmer',
    linkedinUrl: 'https://linkedin.com/in/adalovelace',
    githubUrl: 'https://github.com/adalovelace',
    portfolioUrl: 'https://analyticalengine.dev',
    currentCompany: 'Babbage Labs',
    currentRole: 'Principal Algorithm Architect',
    highestDegree: 'Doctorate of Mathematics',
    institution: 'University of London',
    graduationYear: '1843',
    workAuthorization: 'Authorized without sponsorship',
    visaSponsorship: 'No sponsorship required',
    noticePeriod: '2 weeks',
    willingToRelocate: 'Yes, remote or hybrid',
    expectedSalary: '180000',
    currentSalary: '150000',
    bioSummary: 'Authored the first published computer algorithm.',
    skills: ['TypeScript', 'Rust', 'Mathematics'],
    customLinks: [{ label: 'Research Notes', url: 'https://notes.ada.dev' }],
    customFields: [
      {
        id: 'cf-1',
        label: 'Why Analytical Engines?',
        value: 'Poetical science and symbolic computation',
        category: 'Short Answers',
      },
    ],
  };

  it('matches saved fields by content prefix via Trie traversal', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    const results = trie.search('babb');
    expect(results.length).toBeGreaterThan(0);
    expect(results[0]?.value).toBe('Babbage Labs');
    expect(results[0]?.secondaryText).toBe('Current Company');
  });

  it('matches saved fields by saved field name prefix just like IDE LSP', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    const linkedInResults = trie.search('link');
    expect(linkedInResults[0]?.value).toBe('https://linkedin.com/in/adalovelace');
    expect(linkedInResults[0]?.secondaryText).toBe('LinkedIn');

    const noticeResults = trie.search('notice');
    expect(noticeResults[0]?.value).toBe('2 weeks');
    expect(noticeResults[0]?.secondaryText).toBe('Notice Period');

    const customQuestionResults = trie.search('why');
    expect(customQuestionResults[0]?.value).toBe(
      'Poetical science and symbolic computation'
    );
    expect(customQuestionResults[0]?.secondaryText).toBe('Why Analytical Engines?');
  });

  it('matches content sub-tokens such as email domain or URL handle prefixes', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    const emailDomainMatches = trie.search('analy');
    expect(emailDomainMatches.some((item) => item.value === 'ada.lovelace@analytical.engine')).toBe(
      true
    );

    const urlMatches = trie.search('adalovelace');
    expect(
      urlMatches.some((item) => item.value === 'https://github.com/adalovelace')
    ).toBe(true);
  });

  it('prioritizes field-classified matches first when typing inside a matching input', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    const emailTypedMatches = trie.search('ada', { preferredFieldType: 'email' });
    expect(emailTypedMatches[0]?.value).toBe('ada.lovelace@analytical.engine');

    const githubTypedMatches = trie.search('ada', { preferredFieldType: 'github' });
    expect(githubTypedMatches[0]?.value).toBe('https://github.com/adalovelace');
  });

  it('intersects multiple query tokens across field name and value content', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    const results = trie.search('visa no');
    expect(results.length).toBe(1);
    expect(results[0]?.secondaryText).toBe('Visa Sponsorship');
    expect(results[0]?.value).toBe('No sponsorship required');
  });

  it('maps suggestions to fill_select and excludes skills cycle/dump for select inputs', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    const results = trie.search('skill', { inputKind: 'select' });
    expect(results.every((item) => item.action === 'fill_select')).toBe(true);
  });

  it('returns empty array for blank or unmatched prefixes', () => {
    const trie = new ProfileSuggestionTrie(sampleProfile);

    expect(trie.search('   ')).toEqual([]);
    expect(trie.search('zzzzunmatchedprefix')).toEqual([]);
  });
});
