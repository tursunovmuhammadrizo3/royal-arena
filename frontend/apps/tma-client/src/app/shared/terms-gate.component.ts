import { Component, inject, signal } from '@angular/core';
import {
  AppLang,
  BottomSheetComponent,
  TranslatePipe,
  TranslateService,
} from '@shared';
import { SessionService } from '../core/session.service';
import { TelegramService } from '../core/telegram.service';
import { LegalContentComponent, LegalDocKind } from './legal-content.component';

@Component({
  selector: 'app-terms-gate',
  standalone: true,
  imports: [BottomSheetComponent, LegalContentComponent, TranslatePipe],
  template: `
    <main class="gate-outer">
      <div class="gate-shell">
        <div class="gate-topbar">
          <div class="gate-brand">
            <span class="gate-emblem" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor">
                <path d="M3 18h18l-1.5-10-4.7 4-2.8-6-2.8 6-4.7-4L3 18Zm1.5 2a1 1 0 0 0 0 2h15a1 1 0 1 0 0-2h-15Z" />
              </svg>
            </span>
            <span class="gate-brand-name">{{ 'brand.name' | t }}</span>
          </div>

          <div class="lang-switch" role="radiogroup" [attr.aria-label]="'lang.title' | t">
            @for (opt of i18n.options; track opt.id) {
              <button
                type="button"
                class="lang-pill"
                [class.lang-pill-active]="i18n.lang() === opt.id"
                [attr.aria-checked]="i18n.lang() === opt.id"
                (click)="setLang(opt.id)"
              >
                {{ opt.short }}
              </button>
            }
          </div>
        </div>

        <div class="gate-hero card-elevated">
          <div class="hero-glow" aria-hidden="true"></div>
          <div class="hero-art" aria-hidden="true">
            <svg viewBox="0 0 88 88" width="76" height="76" fill="none">
              <defs>
                <linearGradient id="tgShield" x1="0" y1="0" x2="88" y2="88" gradientUnits="userSpaceOnUse">
                  <stop offset="0%" stop-color="#8B5CF6" />
                  <stop offset="52%" stop-color="#6E42E5" />
                  <stop offset="100%" stop-color="#1475E1" />
                </linearGradient>
                <linearGradient id="tgGold" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stop-color="#FEF08A" />
                  <stop offset="100%" stop-color="#E5A200" />
                </linearGradient>
              </defs>
              <circle cx="44" cy="44" r="40" fill="url(#tgShield)" opacity="0.2" />
              <path d="M44 10 71 21v21c0 17.5-11.2 31.2-27 36-15.8-4.8-27-18.5-27-36V21L44 10Z" fill="url(#tgShield)" stroke="url(#tgGold)" stroke-width="2.6" />
              <path d="m32 45 8.2 8.2L57 35" stroke="#FFFFFF" stroke-width="5.5" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </div>

          <span class="pill pill-gold">{{ 'terms_gate.badge' | t }}</span>
          <h1 class="gate-title">{{ 'terms_gate.title' | t }}</h1>
          <p class="gate-sub">{{ 'terms_gate.subtitle' | t }}</p>

          <div class="doc-list">
            <button type="button" class="doc-card" (click)="openDoc('terms')">
              <span class="doc-icon doc-icon-gold" aria-hidden="true">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8Z" />
                  <path d="M14 2v6h6M8 13h8M8 17h5" />
                </svg>
              </span>
              <span class="doc-copy">
                <span class="doc-title">{{ 'terms_gate.read_terms' | t }}</span>
                <span class="doc-sub">{{ 'terms_gate.read_terms_sub' | t }}</span>
              </span>
              <svg class="doc-chevron" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round">
                <path d="m9 18 6-6-6-6" />
              </svg>
            </button>

            <button type="button" class="doc-card" (click)="openDoc('privacy')">
              <span class="doc-icon doc-icon-ton" aria-hidden="true">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10Z" />
                  <path d="m9 12 2 2 4-4" />
                </svg>
              </span>
              <span class="doc-copy">
                <span class="doc-title">{{ 'terms_gate.read_privacy' | t }}</span>
                <span class="doc-sub">{{ 'terms_gate.read_privacy_sub' | t }}</span>
              </span>
              <svg class="doc-chevron" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round">
                <path d="m9 18 6-6-6-6" />
              </svg>
            </button>
          </div>
        </div>

        <div class="gate-footer">
          @if (errorMsg()) {
            <div class="alert-danger" role="alert">{{ errorMsg() }}</div>
          }

          <label class="consent-row" [class.consent-checked]="accepted()">
            <input
              type="checkbox"
              class="consent-input"
              [checked]="accepted()"
              (change)="toggleAccepted($any($event.target).checked)"
            />
            <span class="consent-box" aria-hidden="true">
              @if (accepted()) {
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="m5 12 4.5 4.5L19 7" />
                </svg>
              }
            </span>
            <span class="consent-label">{{ 'terms_gate.checkbox' | t }}</span>
          </label>

          <button
            type="button"
            class="btn btn-primary gate-cta"
            [disabled]="!accepted() || submitting()"
            (click)="submit()"
          >
            {{ submitting() ? ('terms_gate.accepting' | t) : ('terms_gate.accept_btn' | t) }}
          </button>
        </div>
      </div>
    </main>

    <app-bottom-sheet
      [open]="activeDoc() !== null"
      [title]="(activeDoc() === 'privacy' ? 'legal.privacy_title' : 'legal.terms_title') | t"
      (closed)="activeDoc.set(null)"
    >
      @if (activeDoc(); as doc) {
        <app-legal-content [doc]="doc" />
      }
      <div sheet-footer>
        <button type="button" class="btn btn-primary full-btn" (click)="activeDoc.set(null)">
          {{ 'common.understood' | t }}
        </button>
      </div>
    </app-bottom-sheet>
  `,
  styles: `
    .gate-outer {
      min-height: 100dvh;
      display: flex;
      justify-content: center;
      padding: max(14px, env(safe-area-inset-top)) 14px max(20px, env(safe-area-inset-bottom));
    }

    .gate-shell {
      width: 100%;
      max-width: 440px;
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      gap: 18px;
    }

    .gate-topbar {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
    }

    .gate-brand {
      display: inline-flex;
      align-items: center;
      gap: 8px;
    }

    .gate-emblem {
      width: 34px;
      height: 34px;
      border-radius: 11px;
      background: linear-gradient(145deg, #FEF08A 0%, #F5B700 55%, #B45309 100%);
      color: #1B1200;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      box-shadow: 0 4px 14px rgba(245, 183, 0, 0.3);
    }

    .gate-brand-name {
      font-size: 16px;
      font-weight: 800;
      letter-spacing: -0.02em;
      color: var(--text-primary);
    }

    .lang-switch {
      display: inline-flex;
      padding: 3px;
      border-radius: var(--radius-pill);
      background-color: var(--bg-inset);
      box-shadow: inset 0 2px 6px rgba(0, 0, 0, 0.36);
      gap: 2px;
    }

    .lang-pill {
      min-width: 38px;
      height: 30px;
      padding: 0 10px;
      border: none;
      border-radius: var(--radius-pill);
      background: transparent;
      color: var(--text-muted);
      font-size: 11px;
      font-weight: 800;
      cursor: pointer;
      transition: background-color 140ms var(--ease-tactile), color 140ms var(--ease-tactile);
    }

    .lang-pill-active {
      background-color: var(--bg-elevated);
      color: var(--text-primary);
      box-shadow: 0 2px 6px rgba(0, 0, 0, 0.36);
    }

    .gate-hero {
      position: relative;
      overflow: hidden;
      padding: 24px 18px 20px;
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: 12px;
      background-image: var(--glow-hero);
    }

    .hero-glow {
      position: absolute;
      inset: 0;
      background: radial-gradient(circle at 50% 0%, rgba(245, 183, 0, 0.16) 0%, transparent 62%);
      pointer-events: none;
    }

    .hero-art {
      position: relative;
      display: flex;
      align-items: center;
      justify-content: center;
    }

    .gate-title {
      position: relative;
      margin: 0;
      font-size: 22px;
      font-weight: 800;
      letter-spacing: -0.025em;
      line-height: 1.2;
      color: var(--text-primary);
    }

    .gate-sub {
      position: relative;
      margin: 0;
      max-width: 330px;
      font-size: 13px;
      line-height: 1.48;
      color: var(--text-secondary);
    }

    .doc-list {
      position: relative;
      width: 100%;
      display: flex;
      flex-direction: column;
      gap: 9px;
      margin-top: 6px;
    }

    .doc-card {
      width: 100%;
      padding: 13px 14px;
      border-radius: var(--radius-md);
      border: none;
      background-color: var(--bg-surface);
      box-shadow: var(--shadow-surface), inset 0 0 0 1px var(--border-subtle);
      display: flex;
      align-items: center;
      gap: 12px;
      text-align: left;
      cursor: pointer;
      transition: transform 110ms var(--ease-tactile), background-color 140ms var(--ease-tactile);
    }

    .doc-card:hover {
      background-color: var(--bg-hover);
    }

    .doc-card:active {
      transform: scale(0.985);
    }

    .doc-icon {
      width: 38px;
      height: 38px;
      border-radius: 12px;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .doc-icon-gold {
      background-color: var(--accent-gold-bg);
      color: var(--accent-gold);
    }

    .doc-icon-ton {
      background-color: var(--accent-ton-bg);
      color: #60A5FA;
    }

    .doc-copy {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .doc-title {
      font-size: 14px;
      font-weight: 800;
      color: var(--text-primary);
    }

    .doc-sub {
      font-size: 11px;
      font-weight: 600;
      color: var(--text-secondary);
    }

    .doc-chevron {
      color: var(--text-muted);
      flex-shrink: 0;
    }

    .gate-footer {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }

    .consent-row {
      display: flex;
      align-items: flex-start;
      gap: 11px;
      padding: 13px 14px;
      border-radius: var(--radius-md);
      background-color: var(--bg-surface);
      box-shadow: var(--shadow-surface), inset 0 0 0 1px var(--border-subtle);
      cursor: pointer;
      transition: box-shadow 150ms var(--ease-tactile), background-color 150ms var(--ease-tactile);
    }

    .consent-checked {
      box-shadow: var(--shadow-surface), inset 0 0 0 1.5px var(--accent-primary);
    }

    .consent-input {
      position: absolute;
      opacity: 0;
      pointer-events: none;
    }

    .consent-box {
      width: 22px;
      height: 22px;
      margin-top: 1px;
      border-radius: 7px;
      background-color: var(--bg-inset);
      box-shadow: inset 0 0 0 1.5px var(--border-strong);
      color: var(--text-on-primary);
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
      transition: background-color 140ms var(--ease-tactile), box-shadow 140ms var(--ease-tactile);
    }

    .consent-checked .consent-box {
      background-color: var(--accent-primary);
      box-shadow: none;
    }

    .consent-label {
      font-size: 12.5px;
      font-weight: 600;
      line-height: 1.45;
      color: var(--text-primary);
    }

    .gate-cta,
    .full-btn {
      width: 100%;
    }
  `,
})
export class TermsGateComponent {
  private readonly session = inject(SessionService);
  private readonly telegram = inject(TelegramService);
  readonly i18n = inject(TranslateService);

  readonly accepted = signal<boolean>(false);
  readonly submitting = signal<boolean>(false);
  readonly errorMsg = signal<string>('');
  readonly activeDoc = signal<LegalDocKind | null>(null);

  setLang(lang: AppLang): void {
    this.session.setLanguage(lang);
  }

  openDoc(doc: LegalDocKind): void {
    this.telegram.haptic('light');
    this.activeDoc.set(doc);
  }

  toggleAccepted(checked: boolean): void {
    this.telegram.haptic('light');
    this.accepted.set(checked);
    this.errorMsg.set('');
  }

  async submit(): Promise<void> {
    if (!this.accepted() || this.submitting()) {
      return;
    }
    this.submitting.set(true);
    this.errorMsg.set('');
    const ok = await this.session.acceptTerms('1.0');
    this.submitting.set(false);
    if (!ok) {
      this.errorMsg.set(this.i18n.t('terms_gate.error'));
    }
  }
}
