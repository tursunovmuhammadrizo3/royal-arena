import { Routes } from '@angular/router';
import { adminAuthGuard } from './core/admin-auth.guard';
import { AdminShellComponent } from './layout/admin-shell.component';

export const routes: Routes = [
  {
    path: 'login',
    loadComponent: () => import('./pages/login/login.component').then((m) => m.LoginComponent),
  },
  {
    path: '',
    component: AdminShellComponent,
    canActivate: [adminAuthGuard],
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'dashboard' },
      {
        path: 'dashboard',
        loadComponent: () =>
          import('./pages/dashboard/dashboard.component').then((m) => m.DashboardComponent),
      },
      {
        path: 'poker-tables',
        loadComponent: () =>
          import('./pages/poker-tables/poker-tables.component').then((m) => m.PokerTablesComponent),
      },
      {
        path: 'settings',
        loadComponent: () =>
          import('./pages/settings/settings.component').then((m) => m.SettingsComponent),
      },
      {
        path: 'tournaments',
        loadComponent: () =>
          import('./pages/tournaments/tournaments.component').then((m) => m.TournamentsComponent),
      },
      {
        path: 'withdrawals',
        loadComponent: () =>
          import('./pages/withdrawals/withdrawals.component').then((m) => m.WithdrawalsComponent),
      },
      {
        path: 'users',
        loadComponent: () => import('./pages/users/users.component').then((m) => m.UsersComponent),
      },
      {
        path: 'bots',
        loadComponent: () => import('./pages/bots/bots.component').then((m) => m.BotsComponent),
      },
    ],
  },
  { path: '**', redirectTo: 'dashboard' },
];
