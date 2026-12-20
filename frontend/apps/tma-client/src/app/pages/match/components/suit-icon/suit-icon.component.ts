import { Component, computed, input } from '@angular/core';
import { isRedSuit, normalizeSuit } from '../../card-utils';

@Component({
  selector: 'app-suit-icon',
  standalone: true,
  template: `
    <svg
      [attr.width]="size()"
      [attr.height]="size()"
      viewBox="0 0 24 24"
      [class.suit-red]="isRed()"
      [class.suit-dark]="!isRed()"
      aria-hidden="true"
    >
      @switch (normalizedSuit()) {
        @case ('S') {
          <path
            fill="currentColor"
            d="M12 2.2C8.4 6.7 3.8 10.4 3.8 14.3a4.6 4.6 0 0 0 7.1 3.9c-.4 1.6-1.2 2.9-2.4 3.6h7c-1.2-.7-2-2-2.4-3.6a4.6 4.6 0 0 0 7.1-3.9c0-3.9-4.6-7.6-8.2-12.1Z"
          />
        }
        @case ('H') {
          <path
            fill="currentColor"
            d="M12 21.1 10.5 19.8C5.3 15.1 2.2 12.2 2.2 8.6a5.1 5.1 0 0 1 5.2-5.1c1.9 0 3.5.9 4.6 2.4 1.1-1.5 2.7-2.4 4.6-2.4a5.1 5.1 0 0 1 5.2 5.1c0 3.6-3.1 6.5-8.3 11.2L12 21.1Z"
          />
        }
        @case ('D') {
          <path fill="currentColor" d="M12 2 20.5 12 12 22 3.5 12 12 2Z" />
        }
        @case ('C') {
          <path
            fill="currentColor"
            d="M12 2.4a4.4 4.4 0 0 0-3.6 6.9 4.3 4.3 0 0 0-5 4.2 4.3 4.3 0 0 0 7.5 2.9c-.4 2-1.2 3.6-2.4 4.6h7c-1.2-1-2-2.6-2.4-4.6a4.3 4.3 0 0 0 7.5-2.9 4.3 4.3 0 0 0-5-4.2A4.4 4.4 0 0 0 12 2.4Z"
          />
        }
      }
    </svg>
  `,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .suit-red {
      color: var(--card-red);
    }

    .suit-dark {
      color: var(--text-primary);
    }
  `,
})
export class SuitIconComponent {
  readonly suit = input.required<string>();
  readonly size = input<number>(14);

  readonly normalizedSuit = computed(() => normalizeSuit(this.suit()));
  readonly isRed = computed(() => isRedSuit(this.suit()));
}
