import { Component, HostListener, input, output, signal } from '@angular/core';

@Component({
  selector: 'app-bottom-sheet',
  standalone: true,
  template: `
    @if (open()) {
      <div
        class="sheet-backdrop"
        (click)="onBackdropClick()"
        role="dialog"
        aria-modal="true"
        [attr.aria-label]="title() || 'Oyna'"
      >
        <div
          class="sheet-panel"
          [style.max-height]="maxHeight()"
          [style.transform]="dragOffsetY() > 0 ? 'translateY(' + dragOffsetY() + 'px)' : null"
          [class.sheet-dragging]="isDragging()"
          (click)="$event.stopPropagation()"
        >
          <div
            class="sheet-handle-area"
            (touchstart)="onTouchStart($event)"
            (touchmove)="onTouchMove($event)"
            (touchend)="onTouchEnd()"
            (touchcancel)="onTouchEnd()"
          >
            <span class="sheet-drag-pill"></span>
          </div>

          @if (title() || dismissible()) {
            <div class="sheet-header">
              <div class="sheet-heading">
                @if (title()) {
                  <h2 class="sheet-title">{{ title() }}</h2>
                }
                @if (subtitle()) {
                  <p class="sheet-subtitle">{{ subtitle() }}</p>
                }
              </div>

              @if (dismissible()) {
                <button
                  type="button"
                  class="sheet-close"
                  aria-label="Yopish"
                  (click)="close()"
                >
                  <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
                    <path d="M18 6 6 18M6 6l12 12" />
                  </svg>
                </button>
              }
            </div>
          }

          <div class="sheet-body">
            <ng-content />
          </div>

          <div class="sheet-footer">
            <ng-content select="[sheet-footer]" />
          </div>
        </div>
      </div>
    }
  `,
  styles: `
    .sheet-backdrop {
      position: fixed;
      inset: 0;
      z-index: 60;
      display: flex;
      align-items: flex-end;
      justify-content: center;
      background-color: rgba(5, 8, 14, 0.72);
      backdrop-filter: blur(8px);
      -webkit-backdrop-filter: blur(8px);
      animation: sheetFadeIn 180ms cubic-bezier(0.2, 0.8, 0.2, 1);
    }

    .sheet-panel {
      width: 100%;
      max-width: 480px;
      display: flex;
      flex-direction: column;
      background-color: var(--bg-surface);
      border: none;
      border-radius: 24px 24px 0 0;
      box-shadow: var(--shadow-sheet), inset 0 1px 0 rgba(255, 255, 255, 0.1);
      padding-bottom: max(16px, env(safe-area-inset-bottom));
      transition: transform 180ms var(--ease-tactile);
      animation: sheetSlideUp 220ms var(--ease-tactile);
      overflow: hidden;
    }

    .sheet-dragging {
      transition: none;
    }

    .sheet-handle-area {
      display: flex;
      justify-content: center;
      padding: 10px 0 6px;
      touch-action: none;
      cursor: grab;
    }

    .sheet-drag-pill {
      width: 40px;
      height: 4px;
      border-radius: var(--radius-pill);
      background-color: rgba(255, 255, 255, 0.22);
    }

    .sheet-header {
      display: flex;
      align-items: flex-start;
      justify-content: space-between;
      gap: 12px;
      padding: 4px 18px 12px;
      border-bottom: 1px solid var(--border-subtle);
    }

    .sheet-heading {
      min-width: 0;
    }

    .sheet-title {
      margin: 0;
      font-size: 17px;
      font-weight: 700;
      line-height: 1.25;
      color: var(--text-primary);
    }

    .sheet-subtitle {
      margin: 3px 0 0;
      font-size: 12px;
      color: var(--text-secondary);
      line-height: 1.35;
    }

    .sheet-close {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 32px;
      height: 32px;
      flex-shrink: 0;
      border-radius: var(--radius-pill);
      border: none;
      background-color: var(--bg-elevated);
      color: var(--text-secondary);
      box-shadow: 0 2px 0 rgba(0, 0, 0, 0.3);
      cursor: pointer;
      transition: background-color 150ms var(--ease-tactile), color 150ms var(--ease-tactile);
    }

    .sheet-close:hover {
      background-color: var(--bg-hover);
      color: var(--text-primary);
    }

    .sheet-body {
      padding: 16px 18px;
      overflow-y: auto;
      overscroll-behavior: contain;
    }

    .sheet-footer:empty {
      display: none;
    }

    .sheet-footer {
      padding: 8px 18px 0;
      border-top: 1px solid var(--border-subtle);
    }

    @keyframes sheetFadeIn {
      from {
        opacity: 0;
      }
      to {
        opacity: 1;
      }
    }

    @keyframes sheetSlideUp {
      from {
        transform: translateY(100%);
      }
      to {
        transform: translateY(0);
      }
    }
  `,
})
export class BottomSheetComponent {
  readonly open = input<boolean>(false);
  readonly title = input<string>('');
  readonly subtitle = input<string>('');
  readonly maxHeight = input<string>('88dvh');
  readonly dismissible = input<boolean>(true);
  readonly closed = output<void>();

  readonly dragOffsetY = signal<number>(0);
  readonly isDragging = signal<boolean>(false);

  private touchStartY = 0;

  @HostListener('document:keydown.escape')
  onEscape(): void {
    if (this.open() && this.dismissible()) {
      this.close();
    }
  }

  onBackdropClick(): void {
    if (this.dismissible()) {
      this.close();
    }
  }

  onTouchStart(event: TouchEvent): void {
    if (!this.dismissible() || event.touches.length !== 1) {
      return;
    }
    this.touchStartY = event.touches[0].clientY;
    this.isDragging.set(true);
  }

  onTouchMove(event: TouchEvent): void {
    if (!this.isDragging() || event.touches.length !== 1) {
      return;
    }
    const delta = event.touches[0].clientY - this.touchStartY;
    this.dragOffsetY.set(delta > 0 ? delta : 0);
  }

  onTouchEnd(): void {
    if (!this.isDragging()) {
      return;
    }
    const offset = this.dragOffsetY();
    this.isDragging.set(false);
    this.dragOffsetY.set(0);
    if (offset > 72 && this.dismissible()) {
      this.close();
    }
  }

  close(): void {
    this.dragOffsetY.set(0);
    this.isDragging.set(false);
    this.closed.emit();
  }
}
