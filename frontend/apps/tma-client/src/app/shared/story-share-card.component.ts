import { Component, computed, inject, input } from '@angular/core';
import { SessionService } from '../core/session.service';
import { TelegramService } from '../core/telegram.service';

@Component({
  selector: 'app-story-share-card',
  standalone: true,
  imports: [],
  template: `
    <div class="ss-card">
      <div class="ss-preview">
        <div class="ss-logo-wrap">
          <img class="ss-wolf" src="/wolf-mark.png" alt="Duel Club" />
        </div>
        <div class="ss-copy">
          <span class="ss-kicker">{{ gameTitle() || 'DUEL CLUB' }}</span>
          <strong class="ss-amount num">{{ badgeText() }}</strong>
        </div>
        <span class="ss-tag">STORY</span>
      </div>

      <button type="button" class="ss-btn" (click)="share()">
        📲 Поделиться в истории
      </button>
    </div>
  `,
  styles: `
    .ss-card {
      padding: 12px;
      border-radius: var(--radius-lg);
      background:
        radial-gradient(circle at 85% 15%, rgba(0, 231, 1, 0.2) 0%, transparent 55%),
        radial-gradient(circle at 12% 90%, rgba(20, 117, 225, 0.24) 0%, transparent 55%),
        #0F212E;
      border: 1px solid rgba(0, 231, 1, 0.34);
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    .ss-preview {
      display: flex;
      align-items: center;
      gap: 11px;
      padding: 10px 12px;
      border-radius: var(--radius-md);
      background: #1A2C38;
      box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.08);
    }

    .ss-logo-wrap {
      width: 44px;
      height: 44px;
      border-radius: 12px;
      overflow: hidden;
      flex-shrink: 0;
      box-shadow: 0 4px 12px rgba(0, 0, 0, 0.36);
    }

    .ss-wolf {
      width: 100%;
      height: 100%;
      object-fit: cover;
    }

    .ss-copy {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      gap: 2px;
    }

    .ss-kicker {
      font-size: 10px;
      font-weight: 800;
      letter-spacing: 0.06em;
      color: #B1BAD3;
      text-transform: uppercase;
    }

    .ss-amount {
      font-size: 18px;
      font-weight: 900;
      color: #00E701;
      line-height: 1.15;
    }

    .ss-tag {
      padding: 4px 8px;
      border-radius: 9999px;
      background: rgba(20, 117, 225, 0.2);
      color: #60A5FA;
      font-size: 10px;
      font-weight: 800;
      letter-spacing: 0.05em;
      flex-shrink: 0;
    }

    .ss-btn {
      width: 100%;
      min-height: 46px;
      padding: 0 16px;
      border: none;
      border-radius: var(--radius-md);
      background: linear-gradient(90deg, #00C853 0%, #1475E1 100%);
      color: #FFFFFF;
      font-size: 14px;
      font-weight: 800;
      cursor: pointer;
      box-shadow: 0 4px 0 #0D4E99, 0 8px 18px rgba(20, 117, 225, 0.28), inset 0 1px 0 rgba(255, 255, 255, 0.28);
      transition: transform 90ms var(--ease-tactile);
    }

    .ss-btn:active {
      transform: translateY(2px);
    }
  `,
})
export class StoryShareCardComponent {
  private readonly telegram = inject(TelegramService);
  private readonly session = inject(SessionService);

  readonly shareCardUrl = input.required<string>();
  readonly shareBotLink = input<string>('');
  readonly amountText = input<string>('');
  readonly isFreeGame = input<boolean>(false);
  readonly gameTitle = input<string>('');

  readonly badgeText = computed(() => {
    if (this.isFreeGame() || !this.amountText().trim() || this.amountText() === '0.00') {
      return 'ПОБЕДА';
    }
    return `+${this.amountText()} TON`;
  });

  share(): void {
    this.telegram.haptic('success');
    const botLink = this.shareBotLink().trim() || this.session.botReferralLink();
    this.telegram.shareToStory(this.shareCardUrl(), botLink);
  }
}
