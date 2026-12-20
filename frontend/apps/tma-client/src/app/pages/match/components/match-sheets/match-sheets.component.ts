import { Component, computed, inject, input, output, signal } from '@angular/core';
import { BottomSheetComponent, GameCode, ToastService, TranslatePipe, TranslateService } from '@shared';
import { copyTextToClipboard } from '../../../../core/social.utils';
import { TelegramService } from '../../../../core/telegram.service';

interface RuleEntry {
  title: string;
  body: string;
}

const RULES_BY_GAME: Record<GameCode, RuleEntry[]> = {
  bura: [
    { title: 'rule.bura.1.t', body: 'rule.bura.1.b' },
    { title: 'rule.bura.2.t', body: 'rule.bura.2.b' },
    { title: 'rule.bura.3.t', body: 'rule.bura.3.b' },
    { title: 'rule.bura.4.t', body: 'rule.bura.4.b' },
  ],
  checkers: [
    { title: 'rule.checkers.1.t', body: 'rule.checkers.1.b' },
    { title: 'rule.checkers.2.t', body: 'rule.checkers.2.b' },
    { title: 'rule.checkers.3.t', body: 'rule.checkers.3.b' },
    { title: 'rule.checkers.4.t', body: 'rule.checkers.4.b' },
  ],
  chess: [
    { title: 'rule.chess.1.t', body: 'rule.chess.1.b' },
    { title: 'rule.chess.2.t', body: 'rule.chess.2.b' },
    { title: 'rule.chess.3.t', body: 'rule.chess.3.b' },
    { title: 'rule.chess.4.t', body: 'rule.chess.4.b' },
  ],
  poker: [
    { title: 'rule.poker.1.t', body: 'rule.poker.1.b' },
    { title: 'rule.poker.2.t', body: 'rule.poker.2.b' },
  ],
};

@Component({
  selector: 'app-match-sheets',
  standalone: true,
  imports: [BottomSheetComponent, TranslatePipe],
  template: `
    <app-bottom-sheet
      [open]="menuOpen()"
      [title]="gameTitle() + ' menyusi'"
      [subtitle]="'O‘yin #' + matchId()"
      (closed)="closeMenu()"
    >
      <div class="ms-stack">
        @if (confirmingForfeit()) {
          <div class="ms-confirm-box">
            <p class="ms-confirm-title">{{ 'match.forfeit_title' | t }}</p>
            <p class="ms-confirm-copy">{{ 'match.forfeit_desc' | t }}</p>
            <div class="ms-confirm-actions">
              <button type="button" class="btn btn-secondary ms-btn" (click)="confirmingForfeit.set(false)">
                {{ 'common.cancel' | t }}
              </button>
              <button type="button" class="btn btn-danger ms-btn" (click)="onConfirmForfeit()">
                {{ 'match.forfeit_yes' | t }}
              </button>
            </div>
          </div>
        } @else {
          <button type="button" class="ms-item" (click)="openFairPlay.emit()">
            <span class="ms-icon">
              <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 3l7 3v6c0 4.5-3 7.8-7 9-4-1.2-7-4.5-7-9V6l7-3Z" />
                <path d="M9 12l2 2 4-4" />
              </svg>
            </span>
            <span>{{ 'match.fair_title' | t }}</span>
          </button>

          @if (!isFinished() && !isSpectator()) {
            <button type="button" class="ms-item ms-item-danger" (click)="confirmingForfeit.set(true)">
              <span class="ms-icon">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1Z" />
                  <path d="M4 22v-7" />
                </svg>
              </span>
              <span>{{ 'match.forfeit_btn' | t }}</span>
            </button>
          }

          <button type="button" class="ms-item" (click)="openHelp.emit()">
            <span class="ms-icon">
              <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="12" cy="12" r="9" />
                <path d="M9.5 9.5a2.5 2.5 0 1 1 3.7 2.2c-.8.5-1.2 1-1.2 1.8M12 17h.01" />
              </svg>
            </span>
            <span>{{ 'common.help' | t }}</span>
          </button>
        }
      </div>

      @if (isFinished()) {
        <div sheet-footer>
          <button type="button" class="btn btn-secondary ms-full-btn" (click)="goLobby.emit()">
            {{ 'match.back_lobby' | t }}
          </button>
        </div>
      }
    </app-bottom-sheet>

    <app-bottom-sheet
      [open]="fairPlayOpen()"
      [title]="'match.fair_title' | t"
      [subtitle]="'SHA-256 · Match #' + matchId()"
      (closed)="fairPlayClosed.emit()"
    >
      <div class="ms-stack">
        <div class="ms-info-card">
          <div class="ms-hash-head">
            <span class="ms-kv-label">{{ 'match.seed_start' | t }}</span>
            @if (rngSeedHash()) {
              <button type="button" class="ms-copy-btn" (click)="copyValue(rngSeedHash(), 'Hash')">
                {{ 'common.copy' | t }}
              </button>
            }
          </div>
          <code class="ms-hash-val num">{{ rngSeedHash() || ('match.hash_none' | t) }}</code>
        </div>

        <div class="ms-info-card">
          <div class="ms-hash-head">
            <span class="ms-kv-label">{{ 'match.seed_end' | t }}</span>
            @if (rngSeed()) {
              <button type="button" class="ms-copy-btn" (click)="copyValue(rngSeed(), 'Seed')">
                {{ 'common.copy' | t }}
              </button>
            }
          </div>
          <code class="ms-hash-val num">{{ rngSeed() || ('match.seed_none' | t) }}</code>
        </div>

        <p class="ms-note">{{ 'profile.rng_explain' | t }}</p>
      </div>

      <div sheet-footer>
        <button type="button" class="btn btn-secondary ms-full-btn" (click)="fairPlayClosed.emit()">
          {{ 'common.close' | t }}
        </button>
      </div>
    </app-bottom-sheet>

    <app-bottom-sheet
      [open]="helpOpen()"
      [title]="'match.rules_title' | t: { game: gameTitle() }"
      [subtitle]="'match.rules_sub' | t"
      (closed)="helpClosed.emit()"
    >
      <div class="ms-stack">
        @for (rule of rules(); track rule.title) {
          <div class="ms-info-card">
            <span class="ms-rule-title">{{ rule.title | t }}</span>
            <p class="ms-rule-body">{{ rule.body | t }}</p>
          </div>
        }
      </div>

      <div sheet-footer>
        <button type="button" class="btn btn-primary ms-full-btn" (click)="helpClosed.emit()">
          {{ 'common.understood' | t }}
        </button>
      </div>
    </app-bottom-sheet>
  `,
  styles: `
    .ms-stack {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    .ms-item {
      width: 100%;
      min-height: 48px;
      padding: 0 12px;
      border-radius: var(--radius-md);
      border: 1px solid var(--border-subtle);
      background-color: var(--bg-elevated);
      color: var(--text-primary);
      display: flex;
      align-items: center;
      gap: 10px;
      font-size: 13px;
      font-weight: 600;
      cursor: pointer;
      transition: background-color 150ms var(--ease-tactile);
    }

    .ms-item:hover {
      background-color: var(--bg-hover);
    }

    .ms-item-danger {
      color: #FCA5A5;
      border-color: rgba(239, 68, 68, 0.28);
      background-color: var(--accent-danger-bg);
    }

    .ms-icon {
      display: inline-flex;
      color: currentColor;
    }

    .ms-confirm-box {
      padding: 14px;
      border-radius: var(--radius-md);
      border: 1px solid rgba(239, 68, 68, 0.35);
      background-color: var(--accent-danger-bg);
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    .ms-confirm-title {
      margin: 0;
      font-size: 14px;
      font-weight: 700;
      color: var(--text-primary);
    }

    .ms-confirm-copy {
      margin: 0;
      font-size: 12px;
      line-height: 1.45;
      color: var(--text-secondary);
    }

    .ms-confirm-actions {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 8px;
    }

    .ms-btn,
    .ms-full-btn {
      width: 100%;
    }

    .ms-info-card {
      padding: 11px 12px;
      border-radius: var(--radius-md);
      border: 1px solid var(--border-subtle);
      background-color: var(--bg-app);
      display: flex;
      flex-direction: column;
      gap: 5px;
    }

    .ms-hash-head {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 8px;
    }

    .ms-kv-label {
      font-size: 11px;
      font-weight: 600;
      color: var(--text-secondary);
    }

    .ms-copy-btn {
      border: none;
      background: transparent;
      color: var(--accent-ton);
      font-size: 11px;
      font-weight: 700;
      cursor: pointer;
      padding: 0;
    }

    .ms-hash-val {
      font-size: 11px;
      color: var(--text-primary);
      word-break: break-all;
      line-height: 1.4;
    }

    .ms-note {
      margin: 0;
      font-size: 12px;
      line-height: 1.45;
      color: var(--text-secondary);
    }

    .ms-rule-title {
      font-size: 13px;
      font-weight: 700;
      color: var(--text-primary);
    }

    .ms-rule-body {
      margin: 0;
      font-size: 12px;
      line-height: 1.45;
      color: var(--text-secondary);
    }
  `,
})
export class MatchSheetsComponent {
  private readonly toast = inject(ToastService);
  private readonly telegram = inject(TelegramService);
  private readonly i18n = inject(TranslateService);

  readonly matchId = input.required<number>();
  readonly gameCode = input<GameCode | null>(null);
  readonly isFinished = input<boolean>(false);
  readonly isSpectator = input<boolean>(false);
  readonly rngSeedHash = input<string>('');
  readonly rngSeed = input<string>('');

  readonly menuOpen = input<boolean>(false);
  readonly fairPlayOpen = input<boolean>(false);
  readonly helpOpen = input<boolean>(false);

  readonly menuClosed = output<void>();
  readonly fairPlayClosed = output<void>();
  readonly helpClosed = output<void>();
  readonly openFairPlay = output<void>();
  readonly openHelp = output<void>();
  readonly forfeitConfirmed = output<void>();
  readonly goLobby = output<void>();

  readonly confirmingForfeit = signal<boolean>(false);

  readonly gameTitle = computed(() => {
    this.i18n.lang();
    const code = this.gameCode();
    return code ? this.i18n.t(`game.${code}`) : this.i18n.t('common.play');
  });

  readonly rules = computed<RuleEntry[]>(() => {
    const code = this.gameCode() ?? 'bura';
    return RULES_BY_GAME[code] ?? RULES_BY_GAME.bura;
  });

  closeMenu(): void {
    this.confirmingForfeit.set(false);
    this.menuClosed.emit();
  }

  onConfirmForfeit(): void {
    this.confirmingForfeit.set(false);
    this.telegram.haptic('medium');
    this.forfeitConfirmed.emit();
  }

  async copyValue(value: string, successText: string): Promise<void> {
    const ok = await copyTextToClipboard(value);
    if (ok) {
      this.telegram.haptic('success');
      this.toast.success(successText);
    } else {
      this.telegram.haptic('error');
      this.toast.error('Nusxalab bo‘lmadi.');
    }
  }
}
