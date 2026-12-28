import { Component, inject } from '@angular/core';
import { Router } from '@angular/router';
import { BottomSheetComponent } from '@shared';
import { SessionService } from '../core/session.service';
import { TelegramService } from '../core/telegram.service';

@Component({
  selector: 'app-free-limit-sheet',
  standalone: true,
  imports: [BottomSheetComponent],
  template: `
    <app-bottom-sheet
      [open]="session.freeLimitSheetOpen()"
      title="Бесплатные игры закончились"
      subtitle="Лимит на сегодня исчерпан"
      (closed)="session.closeFreeLimitSheet()"
    >
      <div class="fl-stack">
        <div class="fl-hero">
          <img class="fl-wolf" src="/wolf-mark.png" alt="Duel Club" />
          <p class="fl-copy">
            Бесплатные игры на сегодня закончились! Пополните кошелёк, чтобы играть от 0.1 TON, или пригласите друга и получите билет на бесплатный турнир.
          </p>
        </div>

        <div class="fl-actions">
          <button type="button" class="btn btn-primary fl-btn" (click)="goDeposit()">
            Пополнить TON
          </button>
          <button type="button" class="btn btn-ton fl-btn" (click)="goReferral()">
            Пригласить друга
          </button>
        </div>
      </div>
    </app-bottom-sheet>
  `,
  styles: `
    .fl-stack {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }

    .fl-hero {
      padding: 16px;
      border-radius: var(--radius-lg);
      background: #0F212E;
      border: 1px solid rgba(255, 255, 255, 0.08);
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: 12px;
    }

    .fl-wolf {
      width: 52px;
      height: 52px;
      border-radius: 14px;
      object-fit: cover;
    }

    .fl-copy {
      margin: 0;
      font-size: 13.5px;
      line-height: 1.5;
      color: var(--text-primary);
    }

    .fl-actions {
      display: flex;
      flex-direction: column;
      gap: 9px;
    }

    .fl-btn {
      width: 100%;
      min-height: 48px;
    }
  `,
})
export class FreeLimitSheetComponent {
  readonly session = inject(SessionService);
  private readonly router = inject(Router);
  private readonly telegram = inject(TelegramService);

  goDeposit(): void {
    this.telegram.haptic('light');
    this.session.closeFreeLimitSheet();
    void this.router.navigate(['/wallet'], { queryParams: { tab: 'deposit' } });
  }

  goReferral(): void {
    this.telegram.haptic('light');
    this.session.closeFreeLimitSheet();
    void this.router.navigate(['/referral']);
  }
}
