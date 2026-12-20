import { Component, computed, input } from '@angular/core';

export type SkeletonVariant =
  | 'line'
  | 'circle'
  | 'poker-card'
  | 'duel-row'
  | 'tx-row'
  | 'podium'
  | 'tournament-card'
  | 'profile-hero'
  | 'board';

@Component({
  selector: 'app-skeleton',
  standalone: true,
  template: `
    <div class="sk-stack" aria-busy="true">
      @for (idx of items(); track idx) {
        @switch (variant()) {
          @case ('poker-card') {
            <div class="card sk-card">
              <div class="sk-between">
                <div class="sk-row">
                  <div class="skeleton sk-pill-lg"></div>
                  <div class="skeleton sk-pill-sm"></div>
                </div>
                <div class="skeleton sk-pill-md"></div>
              </div>
              <div class="sk-grid-2">
                <div class="skeleton sk-stat"></div>
                <div class="skeleton sk-stat"></div>
              </div>
              <div class="sk-between">
                <div class="skeleton sk-dots"></div>
                <div class="skeleton sk-btn-sm"></div>
              </div>
            </div>
          }
          @case ('duel-row') {
            <div class="card sk-duel">
              <div class="sk-row">
                <div class="skeleton sk-avatar"></div>
                <div class="sk-col">
                  <div class="skeleton sk-line-md"></div>
                  <div class="skeleton sk-line-sm"></div>
                </div>
              </div>
              <div class="skeleton sk-btn-sm"></div>
            </div>
          }
          @case ('tx-row') {
            <div class="sk-tx">
              <div class="skeleton sk-avatar-sm"></div>
              <div class="sk-col sk-flex">
                <div class="skeleton sk-line-md"></div>
                <div class="skeleton sk-line-xs"></div>
              </div>
              <div class="skeleton sk-line-val"></div>
            </div>
          }
          @case ('podium') {
            <div class="sk-podium-grid">
              <div class="skeleton sk-podium-side"></div>
              <div class="skeleton sk-podium-center"></div>
              <div class="skeleton sk-podium-side"></div>
            </div>
          }
          @case ('tournament-card') {
            <div class="card sk-card">
              <div class="sk-between">
                <div class="skeleton sk-pill-md"></div>
                <div class="skeleton sk-pill-sm"></div>
              </div>
              <div class="skeleton sk-title"></div>
              <div class="sk-grid-3">
                <div class="skeleton sk-stat"></div>
                <div class="skeleton sk-stat"></div>
                <div class="skeleton sk-stat"></div>
              </div>
              <div class="skeleton sk-bar"></div>
              <div class="sk-grid-2">
                <div class="skeleton sk-btn"></div>
                <div class="skeleton sk-btn"></div>
              </div>
            </div>
          }
          @case ('profile-hero') {
            <div class="card sk-card">
              <div class="sk-row">
                <div class="skeleton sk-avatar-lg"></div>
                <div class="sk-col sk-flex">
                  <div class="skeleton sk-title"></div>
                  <div class="skeleton sk-line-sm"></div>
                </div>
                <div class="skeleton sk-donut"></div>
              </div>
              <div class="sk-grid-3">
                <div class="skeleton sk-stat"></div>
                <div class="skeleton sk-stat"></div>
                <div class="skeleton sk-stat"></div>
              </div>
            </div>
          }
          @case ('board') {
            <div class="card sk-board-box">
              <div class="skeleton sk-board-surface"></div>
            </div>
          }
          @case ('circle') {
            <div class="skeleton sk-avatar"></div>
          }
          @default {
            <div class="skeleton sk-line-full"></div>
          }
        }
      }
    </div>
  `,
  styles: `
    :host {
      display: block;
      width: 100%;
    }

    .sk-stack {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    .sk-card {
      padding: 14px;
      display: flex;
      flex-direction: column;
      gap: 12px;
    }

    .sk-duel {
      padding: 12px;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
    }

    .sk-tx {
      display: flex;
      align-items: center;
      gap: 11px;
      padding: 10px 0;
    }

    .sk-row,
    .sk-between {
      display: flex;
      align-items: center;
      gap: 10px;
    }

    .sk-between {
      justify-content: space-between;
    }

    .sk-col {
      display: flex;
      flex-direction: column;
      gap: 6px;
    }

    .sk-flex {
      flex: 1;
      min-width: 0;
    }

    .sk-grid-2 {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 8px;
    }

    .sk-grid-3 {
      display: grid;
      grid-template-columns: repeat(3, minmax(0, 1fr));
      gap: 8px;
    }

    .sk-podium-grid {
      display: grid;
      grid-template-columns: 1fr 1.14fr 1fr;
      gap: 8px;
      align-items: end;
      padding-top: 8px;
    }

    .sk-podium-side {
      height: 138px;
      border-radius: var(--radius-lg);
    }

    .sk-podium-center {
      height: 170px;
      border-radius: var(--radius-lg);
    }

    .sk-avatar {
      width: 38px;
      height: 38px;
      border-radius: 50%;
      flex-shrink: 0;
    }

    .sk-avatar-sm {
      width: 34px;
      height: 34px;
      border-radius: 50%;
      flex-shrink: 0;
    }

    .sk-avatar-lg {
      width: 56px;
      height: 56px;
      border-radius: 50%;
      flex-shrink: 0;
    }

    .sk-donut {
      width: 72px;
      height: 72px;
      border-radius: 50%;
      flex-shrink: 0;
    }

    .sk-pill-lg {
      width: 112px;
      height: 18px;
      border-radius: var(--radius-pill);
    }

    .sk-pill-md {
      width: 82px;
      height: 18px;
      border-radius: var(--radius-pill);
    }

    .sk-pill-sm {
      width: 54px;
      height: 18px;
      border-radius: var(--radius-pill);
    }

    .sk-title {
      width: 72%;
      height: 16px;
      border-radius: var(--radius-pill);
    }

    .sk-line-full {
      width: 100%;
      height: 12px;
      border-radius: var(--radius-pill);
    }

    .sk-line-md {
      width: 120px;
      height: 12px;
      border-radius: var(--radius-pill);
    }

    .sk-line-sm {
      width: 84px;
      height: 10px;
      border-radius: var(--radius-pill);
    }

    .sk-line-xs {
      width: 68px;
      height: 9px;
      border-radius: var(--radius-pill);
    }

    .sk-line-val {
      width: 62px;
      height: 13px;
      border-radius: var(--radius-pill);
      flex-shrink: 0;
    }

    .sk-stat {
      height: 48px;
      border-radius: var(--radius-md);
    }

    .sk-bar {
      height: 8px;
      border-radius: var(--radius-pill);
    }

    .sk-dots {
      width: 96px;
      height: 12px;
      border-radius: var(--radius-pill);
    }

    .sk-btn {
      height: 42px;
      border-radius: var(--radius-md);
    }

    .sk-btn-sm {
      width: 78px;
      height: 34px;
      border-radius: var(--radius-sm);
      flex-shrink: 0;
    }

    .sk-board-box {
      padding: 14px;
    }

    .sk-board-surface {
      width: 100%;
      aspect-ratio: 1 / 1;
      max-height: 380px;
      border-radius: var(--radius-lg);
    }
  `,
})
export class SkeletonComponent {
  readonly variant = input<SkeletonVariant>('line');
  readonly count = input<number>(1);

  readonly items = computed(() => Array.from({ length: Math.max(1, this.count()) }, (_, i) => i));
}
