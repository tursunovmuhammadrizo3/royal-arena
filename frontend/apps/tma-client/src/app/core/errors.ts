import { HttpErrorResponse } from '@angular/common/http';

export function extractErrorMessage(err: unknown, fallback: string): string {
  if (err instanceof HttpErrorResponse) {
    const body = err.error as { error?: string } | null;
    if (body && typeof body.error === 'string' && body.error.trim()) {
      return body.error;
    }
  }
  if (err instanceof Error && err.message.trim()) {
    return err.message;
  }
  return fallback;
}

export function extractErrorCode(err: unknown): string | null {
  if (err instanceof HttpErrorResponse) {
    const body = err.error as { code?: string } | null;
    if (body && typeof body.code === 'string' && body.code.trim()) {
      return body.code.trim();
    }
  }
  return null;
}
