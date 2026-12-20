import { Component, input } from '@angular/core';
import { TranslatePipe } from '@shared';

export type LegalDocKind = 'terms' | 'privacy';

const TERMS_SECTIONS = [
  { t: 'legal.terms.s1.t', b: 'legal.terms.s1.b' },
  { t: 'legal.terms.s2.t', b: 'legal.terms.s2.b' },
  { t: 'legal.terms.s3.t', b: 'legal.terms.s3.b' },
  { t: 'legal.terms.s4.t', b: 'legal.terms.s4.b' },
  { t: 'legal.terms.s5.t', b: 'legal.terms.s5.b' },
] as const;

const PRIVACY_SECTIONS = [
  { t: 'legal.privacy.s1.t', b: 'legal.privacy.s1.b' },
  { t: 'legal.privacy.s2.t', b: 'legal.privacy.s2.b' },
  { t: 'legal.privacy.s3.t', b: 'legal.privacy.s3.b' },
  { t: 'legal.privacy.s4.t', b: 'legal.privacy.s4.b' },
] as const;

@Component({
  selector: 'app-legal-content',
  standalone: true,
  imports: [TranslatePipe],
  template: `
    <div class="legal-stack">
      <p class="legal-lead">{{ (doc() === 'terms' ? 'legal.terms_body' : 'legal.privacy_body') | t }}</p>

      @for (section of doc() === 'terms' ? termsSections : privacySections; track section.t) {
        <article class="legal-card">
          <h3 class="legal-heading">{{ section.t | t }}</h3>
          <p class="legal-copy">{{ section.b | t }}</p>
        </article>
      }
    </div>
  `,
  styles: `
    .legal-stack {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    .legal-lead {
      margin: 0;
      padding: 12px 13px;
      border-radius: var(--radius-md);
      background-color: var(--accent-ton-bg);
      box-shadow: inset 0 0 0 1px var(--accent-ton-border);
      color: var(--text-primary);
      font-size: 12px;
      font-weight: 600;
      line-height: 1.5;
    }

    .legal-card {
      padding: 12px 13px;
      border-radius: var(--radius-md);
      background-color: var(--bg-inset);
      box-shadow: inset 0 0 0 1px var(--border-subtle);
      display: flex;
      flex-direction: column;
      gap: 5px;
    }

    .legal-heading {
      margin: 0;
      font-size: 13px;
      font-weight: 800;
      color: var(--text-primary);
      line-height: 1.3;
    }

    .legal-copy {
      margin: 0;
      font-size: 12px;
      font-weight: 500;
      color: var(--text-secondary);
      line-height: 1.52;
    }
  `,
})
export class LegalContentComponent {
  readonly doc = input.required<LegalDocKind>();
  readonly termsSections = TERMS_SECTIONS;
  readonly privacySections = PRIVACY_SECTIONS;
}
