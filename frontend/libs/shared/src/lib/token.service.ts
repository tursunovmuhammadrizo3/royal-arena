import { Injectable, inject } from '@angular/core';
import { AUTH_TOKEN_KEY } from './tokens';

@Injectable({ providedIn: 'root' })
export class TokenService {
  private readonly tokenKey = inject(AUTH_TOKEN_KEY);

  get(): string | null {
    if (typeof localStorage === 'undefined') {
      return null;
    }
    return localStorage.getItem(this.tokenKey);
  }

  set(token: string): void {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(this.tokenKey, token);
    }
  }

  clear(): void {
    if (typeof localStorage !== 'undefined') {
      localStorage.removeItem(this.tokenKey);
    }
  }
}
