import { Injectable, signal } from '@angular/core';

export type ToastVariant = 'info' | 'success' | 'warning' | 'error';

export interface ToastItem {
  id: number;
  message: string;
  variant: ToastVariant;
}

const MAX_VISIBLE_TOASTS = 4;
const DEFAULT_DURATION_MS = 3500;

@Injectable({ providedIn: 'root' })
export class ToastService {
  private nextId = 1;
  private readonly timers = new Map<number, ReturnType<typeof setTimeout>>();

  readonly toasts = signal<ToastItem[]>([]);

  show(message: string, variant: ToastVariant = 'info', durationMs = DEFAULT_DURATION_MS): number {
    const trimmed = message.trim();
    if (!trimmed) {
      return 0;
    }
    const id = this.nextId++;
    const entry: ToastItem = { id, message: trimmed, variant };

    this.toasts.update((items) => {
      const next = [...items, entry];
      if (next.length > MAX_VISIBLE_TOASTS) {
        const evicted = next.splice(0, next.length - MAX_VISIBLE_TOASTS);
        for (const item of evicted) {
          this.clearTimer(item.id);
        }
      }
      return next;
    });

    if (durationMs > 0) {
      const timer = setTimeout(() => {
        this.dismiss(id);
      }, durationMs);
      this.timers.set(id, timer);
    }

    return id;
  }

  success(message: string, durationMs = DEFAULT_DURATION_MS): number {
    return this.show(message, 'success', durationMs);
  }

  error(message: string, durationMs = DEFAULT_DURATION_MS): number {
    return this.show(message, 'error', durationMs);
  }

  warning(message: string, durationMs = DEFAULT_DURATION_MS): number {
    return this.show(message, 'warning', durationMs);
  }

  info(message: string, durationMs = DEFAULT_DURATION_MS): number {
    return this.show(message, 'info', durationMs);
  }

  dismiss(id: number): void {
    this.clearTimer(id);
    this.toasts.update((items) => items.filter((item) => item.id !== id));
  }

  clear(): void {
    for (const timer of this.timers.values()) {
      clearTimeout(timer);
    }
    this.timers.clear();
    this.toasts.set([]);
  }

  private clearTimer(id: number): void {
    const existing = this.timers.get(id);
    if (existing !== undefined) {
      clearTimeout(existing);
      this.timers.delete(id);
    }
  }
}
