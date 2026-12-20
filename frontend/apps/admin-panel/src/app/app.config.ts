import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { ApplicationConfig, provideZoneChangeDetection } from '@angular/core';
import { provideRouter } from '@angular/router';
import { API_BASE_URL, AUTH_TOKEN_KEY, WS_BASE_URL, authInterceptor } from '@shared';
import { environment } from '../environments/environment';
import { routes } from './app.routes';
import { unauthorizedInterceptor } from './core/unauthorized.interceptor';

export const appConfig: ApplicationConfig = {
  providers: [
    provideZoneChangeDetection({ eventCoalescing: true }),
    provideRouter(routes),
    provideHttpClient(withInterceptors([authInterceptor, unauthorizedInterceptor])),
    { provide: API_BASE_URL, useValue: environment.apiUrl },
    { provide: WS_BASE_URL, useValue: environment.wsUrl },
    { provide: AUTH_TOKEN_KEY, useValue: 'admin_token' },
  ],
};
