import { Component, computed, inject, signal } from '@angular/core';
import { SessionService } from '../core/session.service';
import { TelegramService } from '../core/telegram.service';

interface OnboardingSlide {
  id: 'games' | 'free' | 'wallet';
  badge: string;
  title: string;
  body: string;
}

const SLIDES: readonly OnboardingSlide[] = [
  {
    id: 'games',
    badge: 'ШАГ 1 ИЗ 3',
    title: 'Выбирай игру',
    body: 'Покер 5/9, Бура, Шахматы и Шашки против реальных соперников. Попробуй бесплатно прямо сейчас!',
  },
  {
    id: 'free',
    badge: 'ШАГ 2 ИЗ 3',
    title: '3 бесплатные игры каждый день',
    body: 'Играй на рейтинг без вложений (0 TON) или начинай реальные дуэли от 0.1 TON.',
  },
  {
    id: 'wallet',
    badge: 'ШАГ 3 ИЗ 3',
    title: 'Выводи выигрыш в TON',
    body: 'Подключай TON Connect, побеждай за столами и выводи выигрыши напрямую на свой кошелёк.',
  },
];

@Component({
  selector: 'app-onboarding-overlay',
  standalone: true,
  template: `
    <section
      class="ob-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Добро пожаловать в Duel Club"
      (touchstart)="onTouchStart($event)"
      (touchend)="onTouchEnd($event)"
    >
      <div class="ob-shell">
        <header class="ob-top">
          <div class="ob-brand">
            <img class="ob-wolf" src="/wolf-mark.png" alt="Duel Club" />
            <span class="ob-brand-name">Duel Club</span>
          </div>

          <button
            type="button"
            class="ob-skip"
            [disabled]="session.onboardingSubmitting()"
            (click)="finish()"
          >
            Пропустить
          </button>
        </header>

        <div class="ob-viewport">
          <div class="ob-track" [style.transform]="'translateX(-' + activeIndex() * 100 + '%)'">
            @for (slide of slides; track slide.id) {
              <article class="ob-slide">
                <div class="ob-card">
                  <div class="ob-art" [class]="'ob-art-' + slide.id" aria-hidden="true">
                    @switch (slide.id) {
                      @case ('games') {
                        <svg viewBox="0 0 180 140" width="170" height="132" fill="none">
                          <rect x="20" y="24" width="58" height="82" rx="10" transform="rotate(-12 20 24)" fill="#FFFDF9" stroke="#1475E1" stroke-width="2.5" />
                          <path d="M44 48l7 10-7 10-7-10 7-10Z" fill="#DC2626" />
                          <rect x="98" y="18" width="58" height="82" rx="10" transform="rotate(10 98 18)" fill="#FFFDF9" stroke="#F5B700" stroke-width="2.5" />
                          <circle cx="122" cy="58" r="9" fill="#0F172A" />
                          <circle cx="90" cy="94" r="24" fill="#1A2C38" stroke="#00E701" stroke-width="3" />
                          <path d="M82 104h16M84 99h12l-1.2-10.5L97 84l-2.5-6h-9l-2.5 6 2.2 4.5L84 99Z" stroke="#F5B700" stroke-width="2.2" stroke-linejoin="round" />
                        </svg>
                      }
                      @case ('free') {
                        <svg viewBox="0 0 180 140" width="170" height="132" fill="none">
                          <circle cx="90" cy="70" r="52" fill="#00E701" opacity="0.14" />
                          <rect x="38" y="42" width="104" height="62" rx="16" fill="#0F212E" stroke="#00E701" stroke-width="2.8" />
                          <text x="90" y="76" text-anchor="middle" fill="#00E701" font-size="30" font-weight="900" font-family="Inter, sans-serif">0 TON</text>
                          <rect x="52" y="84" width="76" height="12" rx="6" fill="#1A2C38" />
                          <rect x="52" y="84" width="76" height="12" rx="6" fill="#00E701" opacity="0.28" />
                          <text x="90" y="30" text-anchor="middle" fill="#F5B700" font-size="14" font-weight="900" font-family="Inter, sans-serif">3 / 3 БЕСПЛАТНО</text>
                        </svg>
                      }
                      @default {
                        <svg viewBox="0 0 180 140" width="170" height="132" fill="none">
                          <circle cx="90" cy="70" r="52" fill="#1475E1" opacity="0.18" />
                          <path d="M90 22l44 24v48l-44 24-44-24V46l44-24Z" fill="#0F212E" stroke="#1475E1" stroke-width="3" />
                          <path d="M90 100 66 60c-2-3.3.4-7.5 4.2-7.5h39.6c3.8 0 6.2 4.2 4.2 7.5L90 100Z" stroke="#38BDF8" stroke-width="3.5" stroke-linejoin="round" />
                          <path d="M90 52.5V100" stroke="#38BDF8" stroke-width="3" />
                          <circle cx="132" cy="36" r="14" fill="#00E701" />
                          <path d="m126 36 4.2 4.2 8-8.2" stroke="#041A0D" stroke-width="3.2" stroke-linecap="round" stroke-linejoin="round" />
                        </svg>
                      }
                    }
                  </div>

                  <span class="ob-badge num">{{ slide.badge }}</span>
                  <h1 class="ob-title">{{ slide.title }}</h1>
                  <p class="ob-body">{{ slide.body }}</p>
                </div>
              </article>
            }
          </div>
        </div>

        <footer class="ob-footer">
          <div class="ob-dots" role="tablist" aria-label="Слайды">
            @for (slide of slides; track slide.id; let idx = $index) {
              <button
                type="button"
                class="ob-dot"
                [class.ob-dot-active]="activeIndex() === idx"
                [attr.aria-selected]="activeIndex() === idx"
                [attr.aria-label]="slide.title"
                (click)="goTo(idx)"
              ></button>
            }
          </div>

          @if (isLastSlide()) {
            <button
              type="button"
              class="btn btn-primary ob-cta"
              [disabled]="session.onboardingSubmitting()"
              (click)="finish()"
            >
              {{ session.onboardingSubmitting() ? 'Загрузка...' : 'Начать игру' }}
            </button>
          } @else {
            <button
              type="button"
              class="btn btn-ton ob-cta"
              (click)="next()"
            >
              Далее
            </button>
          }
        </footer>
      </div>
    </section>
  `,
  styles: `
    .ob-backdrop {
      position: fixed;
      inset: 0;
      z-index: 120;
      background:
        radial-gradient(ellipse 85% 45% at 50% -10%, rgba(20, 117, 225, 0.24) 0%, transparent 70%),
        radial-gradient(ellipse 65% 40% at 90% 100%, rgba(0, 231, 1, 0.14) 0%, transparent 65%),
        #0F212E;
      display: flex;
      justify-content: center;
      padding: max(16px, env(safe-area-inset-top)) 14px max(22px, env(safe-area-inset-bottom));
    }

    .ob-shell {
      width: 100%;
      max-width: 440px;
      display: flex;
      flex-direction: column;
      justify-content: space-between;
      gap: 18px;
    }

    .ob-top {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
    }

    .ob-brand {
      display: inline-flex;
      align-items: center;
      gap: 10px;
    }

    .ob-wolf {
      width: 38px;
      height: 38px;
      border-radius: 11px;
      object-fit: cover;
      box-shadow: 0 6px 18px rgba(0, 0, 0, 0.42);
    }

    .ob-brand-name {
      font-size: 18px;
      font-weight: 900;
      letter-spacing: -0.03em;
      color: #FFFFFF;
    }

    .ob-skip {
      min-height: 36px;
      padding: 0 14px;
      border: 1px solid rgba(255, 255, 255, 0.12);
      border-radius: 9999px;
      background: #1A2C38;
      color: #B1BAD3;
      font-size: 12.5px;
      font-weight: 700;
      cursor: pointer;
    }

    .ob-skip:disabled {
      opacity: 0.5;
    }

    .ob-viewport {
      overflow: hidden;
      width: 100%;
      flex: 1;
      display: flex;
      align-items: center;
    }

    .ob-track {
      display: flex;
      width: 100%;
      transition: transform 280ms cubic-bezier(0.2, 0.85, 0.25, 1);
    }

    .ob-slide {
      flex: 0 0 100%;
      padding: 4px 2px;
    }

    .ob-card {
      padding: 26px 20px 28px;
      border-radius: 24px;
      background: #1A2C38;
      box-shadow: 0 18px 44px rgba(0, 0, 0, 0.48), inset 0 1px 0 rgba(255, 255, 255, 0.08);
      display: flex;
      flex-direction: column;
      align-items: center;
      text-align: center;
      gap: 14px;
    }

    .ob-art {
      width: 100%;
      min-height: 152px;
      border-radius: 18px;
      background: #0F212E;
      display: flex;
      align-items: center;
      justify-content: center;
      box-shadow: inset 0 2px 10px rgba(0, 0, 0, 0.36);
    }

    .ob-art-free {
      background: radial-gradient(circle at 50% 50%, rgba(0, 231, 1, 0.14) 0%, #0F212E 72%);
    }

    .ob-art-wallet {
      background: radial-gradient(circle at 50% 50%, rgba(20, 117, 225, 0.2) 0%, #0F212E 72%);
    }

    .ob-badge {
      padding: 4px 10px;
      border-radius: 9999px;
      background: rgba(20, 117, 225, 0.18);
      color: #60A5FA;
      font-size: 10.5px;
      font-weight: 800;
      letter-spacing: 0.06em;
    }

    .ob-title {
      margin: 0;
      font-size: 23px;
      font-weight: 900;
      line-height: 1.18;
      letter-spacing: -0.025em;
      color: #FFFFFF;
    }

    .ob-body {
      margin: 0;
      max-width: 310px;
      font-size: 14px;
      line-height: 1.5;
      color: #B1BAD3;
    }

    .ob-footer {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }

    .ob-dots {
      display: flex;
      align-items: center;
      justify-content: center;
      gap: 8px;
    }

    .ob-dot {
      width: 9px;
      height: 9px;
      padding: 0;
      border: none;
      border-radius: 9999px;
      background: rgba(255, 255, 255, 0.2);
      cursor: pointer;
      transition: width 200ms cubic-bezier(0.2, 0.85, 0.25, 1), background-color 200ms;
    }

    .ob-dot-active {
      width: 28px;
      background: #00E701;
    }

    .ob-cta {
      width: 100%;
      min-height: 50px;
      font-size: 15px;
      font-weight: 800;
    }
  `,
})
export class OnboardingOverlayComponent {
  readonly session = inject(SessionService);
  private readonly telegram = inject(TelegramService);

  readonly slides = SLIDES;
  readonly activeIndex = signal<number>(0);
  readonly isLastSlide = computed(() => this.activeIndex() === this.slides.length - 1);

  private touchStartX = 0;

  goTo(index: number): void {
    this.telegram.haptic('light');
    this.activeIndex.set(Math.max(0, Math.min(this.slides.length - 1, index)));
  }

  next(): void {
    this.goTo(this.activeIndex() + 1);
  }

  finish(): void {
    void this.session.completeOnboarding();
  }

  onTouchStart(event: TouchEvent): void {
    this.touchStartX = event.changedTouches[0]?.clientX ?? 0;
  }

  onTouchEnd(event: TouchEvent): void {
    const endX = event.changedTouches[0]?.clientX ?? 0;
    const diff = endX - this.touchStartX;
    if (diff < -45 && this.activeIndex() < this.slides.length - 1) {
      this.next();
    } else if (diff > 45 && this.activeIndex() > 0) {
      this.goTo(this.activeIndex() - 1);
    }
  }
}
