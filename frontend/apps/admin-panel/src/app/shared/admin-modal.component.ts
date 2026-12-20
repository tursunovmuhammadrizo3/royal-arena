import { Component, EventEmitter, HostListener, Input, Output } from '@angular/core';

@Component({
  selector: 'app-admin-modal',
  standalone: true,
  template: `
    @if (open) {
      <div class="admin-modal-backdrop" (click)="onBackdropClick($event)">
        <div
          class="admin-modal"
          [style.max-width]="maxWidth"
          role="dialog"
          aria-modal="true"
          [attr.aria-label]="title"
          (click)="$event.stopPropagation()"
        >
          <div class="admin-modal-head">
            <div class="min-w-0">
              <h3 class="admin-modal-title">{{ title }}</h3>
              @if (subtitle) {
                <p class="admin-modal-subtitle">{{ subtitle }}</p>
              }
            </div>
            <button
              type="button"
              class="admin-modal-close"
              aria-label="Yopish"
              (click)="requestClose()"
            >
              <svg viewBox="0 0 20 20" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
                <path d="M15 5 5 15M5 5l10 10" />
              </svg>
            </button>
          </div>

          <div class="admin-modal-body">
            <ng-content />
          </div>

          <div class="admin-modal-foot">
            <ng-content select="[modal-actions]" />
          </div>
        </div>
      </div>
    }
  `,
})
export class AdminModalComponent {
  @Input() open = false;
  @Input() title = '';
  @Input() subtitle = '';
  @Input() maxWidth = '560px';
  @Input() busy = false;
  @Output() closed = new EventEmitter<void>();

  @HostListener('document:keydown.escape')
  onEscape(): void {
    if (this.open && !this.busy) {
      this.closed.emit();
    }
  }

  onBackdropClick(event: MouseEvent): void {
    if (event.target === event.currentTarget && !this.busy) {
      this.closed.emit();
    }
  }

  requestClose(): void {
    if (!this.busy) {
      this.closed.emit();
    }
  }
}
