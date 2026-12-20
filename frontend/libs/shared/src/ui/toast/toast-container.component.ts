import { Component, inject } from '@angular/core';
import { ToastService } from './toast.service';

@Component({
  selector: 'app-toast-container',
  standalone: true,
  template: `
    @if (toastService.toasts().length > 0) {
      <div class="toast-stack" role="status" aria-live="polite">
        @for (toast of toastService.toasts(); track toast.id) {
          <div class="toast-item" [class]="'toast-item toast-' + toast.variant">
            <span class="toast-icon" aria-hidden="true">
              @switch (toast.variant) {
                @case ('success') {
                  <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M4.5 10.5 8 14l7.5-8" />
                  </svg>
                }
                @case ('error') {
                  <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <circle cx="10" cy="10" r="7.5" />
                    <path d="M10 6.5v4M10 13.5h.01" />
                  </svg>
                }
                @case ('warning') {
                  <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <path d="M10 3.2 17.4 16H2.6L10 3.2Z" />
                    <path d="M10 8v3.5M10 14h.01" />
                  </svg>
                }
                @default {
                  <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                    <circle cx="10" cy="10" r="7.5" />
                    <path d="M10 9v4.5M10 6.5h.01" />
                  </svg>
                }
              }
            </span>

            <span class="toast-message">{{ toast.message }}</span>

            <button
              type="button"
              class="toast-dismiss"
              aria-label="Yopish"
              (click)="toastService.dismiss(toast.id)"
            >
              <svg viewBox="0 0 20 20" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
                <path d="M15 5 5 15M5 5l10 10" />
              </svg>
            </button>
          </div>
        }
      </div>
    }
  `,
  styles: `
    .toast-stack {
      position: fixed;
      top: max(12px, env(safe-area-inset-top));
      left: 50%;
      transform: translateX(-50%);
      z-index: 80;
      width: calc(100% - 24px);
      max-width: 420px;
      display: flex;
      flex-direction: column;
      gap: 8px;
      pointer-events: none;
    }

    .toast-item {
      pointer-events: auto;
      display: flex;
      align-items: center;
      gap: 10px;
      padding: 12px 14px;
      border-radius: var(--radius-md);
      border: none;
      background-color: var(--bg-elevated);
      color: var(--text-primary);
      box-shadow: var(--shadow-elevated), inset 0 0 0 1px var(--border-strong);
      backdrop-filter: blur(10px);
      -webkit-backdrop-filter: blur(10px);
      animation: toastSlideIn 180ms var(--ease-tactile);
    }

    .toast-icon {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .toast-success {
      box-shadow: var(--shadow-elevated), inset 0 0 0 1px var(--accent-emerald-border);
    }

    .toast-success .toast-icon {
      color: var(--accent-emerald);
    }

    .toast-error {
      box-shadow: var(--shadow-elevated), inset 0 0 0 1px var(--accent-danger-border);
    }

    .toast-error .toast-icon {
      color: var(--accent-danger);
    }

    .toast-warning {
      box-shadow: var(--shadow-elevated), inset 0 0 0 1px var(--accent-gold-border);
    }

    .toast-warning .toast-icon {
      color: var(--accent-gold);
    }

    .toast-info {
      box-shadow: var(--shadow-elevated), inset 0 0 0 1px var(--accent-ton-border);
    }

    .toast-info .toast-icon {
      color: #60A5FA;
    }

    .toast-message {
      flex: 1;
      min-width: 0;
      font-size: 13px;
      font-weight: 500;
      line-height: 1.35;
      overflow-wrap: anywhere;
      color: var(--text-primary);
    }

    .toast-dismiss {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 26px;
      height: 26px;
      flex-shrink: 0;
      border: none;
      border-radius: var(--radius-pill);
      background-color: transparent;
      color: var(--text-secondary);
      cursor: pointer;
    }

    .toast-dismiss:hover {
      background-color: var(--bg-hover);
      color: var(--text-primary);
    }

    @keyframes toastSlideIn {
      from {
        opacity: 0;
        transform: translateY(-10px);
      }
      to {
        opacity: 1;
        transform: translateY(0);
      }
    }
  `,
})
export class ToastContainerComponent {
  readonly toastService = inject(ToastService);
}
