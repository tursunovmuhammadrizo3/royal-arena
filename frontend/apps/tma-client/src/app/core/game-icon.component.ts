import { Component, input } from '@angular/core';
import { GameCode } from '@shared';

@Component({
  selector: 'app-game-icon',
  standalone: true,
  template: `
    @switch (game()) {
      @case ('poker') {
        <svg [attr.width]="size()" [attr.height]="size()" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
          <path d="M12 2.5C9 6.6 4.5 9.8 4.5 13.7a4.2 4.2 0 0 0 6.5 3.5c-.2 1.8-.9 3.1-2.2 4.3h6.4c-1.3-1.2-2-2.5-2.2-4.3a4.2 4.2 0 0 0 6.5-3.5c0-3.9-4.5-7.1-7.5-11.2Z" />
        </svg>
      }
      @case ('bura') {
        <svg [attr.width]="size()" [attr.height]="size()" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <rect x="4" y="4" width="11" height="15" rx="2" />
          <path d="M9 19.5h8.5a2 2 0 0 0 2-2V7" />
          <path d="M9.5 8.5 11.7 11 9.5 13.5 7.3 11Z" fill="currentColor" stroke="none" />
        </svg>
      }
      @case ('checkers') {
        <svg [attr.width]="size()" [attr.height]="size()" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" aria-hidden="true">
          <circle cx="12" cy="12" r="8.2" />
          <circle cx="12" cy="12" r="4.6" />
          <circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none" />
        </svg>
      }
      @default {
        <svg [attr.width]="size()" [attr.height]="size()" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M7 20h10" />
          <path d="M8.5 17 9.5 9h5l1 8" />
          <path d="M8 5h2v2h4V5h2v4H8V5Z" />
          <path d="M6.5 20l1.5-3h8l1.5 3" />
        </svg>
      }
    }
  `,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }
  `,
})
export class GameIconComponent {
  readonly game = input.required<GameCode>();
  readonly size = input<number>(15);
}
