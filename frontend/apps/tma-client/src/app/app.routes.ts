import { Routes } from '@angular/router';

export const routes: Routes = [
  { path: '', pathMatch: 'full', redirectTo: 'lobby' },
  {
    path: 'lobby',
    loadComponent: () => import('./pages/lobby/lobby.component').then((m) => m.LobbyComponent),
  },
  {
    path: 'games/:code',
    loadComponent: () =>
      import('./pages/game-lobby/game-lobby.component').then((m) => m.GameLobbyComponent),
  },
  {
    path: 'tournaments',
    loadComponent: () =>
      import('./pages/tournaments/tournaments.component').then((m) => m.TournamentsComponent),
  },
  {
    path: 'referral',
    loadComponent: () =>
      import('./pages/referral/referral.component').then((m) => m.ReferralComponent),
  },
  {
    path: 'leaderboard',
    loadComponent: () =>
      import('./pages/leaderboard/leaderboard.component').then((m) => m.LeaderboardComponent),
  },
  {
    path: 'wallet',
    loadComponent: () => import('./pages/wallet/wallet.component').then((m) => m.WalletComponent),
  },
  {
    path: 'profile',
    loadComponent: () => import('./pages/profile/profile.component').then((m) => m.ProfileComponent),
  },
  {
    path: 'profile/cashback',
    loadComponent: () =>
      import('./pages/profile/cashback.component').then((m) => m.CashbackComponent),
  },
  {
    path: 'profile/history',
    loadComponent: () =>
      import('./pages/profile/history.component').then((m) => m.ProfileHistoryComponent),
  },
  {
    path: 'poker/:id',
    loadComponent: () =>
      import('./pages/poker-table/poker-table.component').then((m) => m.PokerTablePageComponent),
  },
  {
    path: 'practice/:game',
    loadComponent: () => import('./pages/practice/practice.component').then((m) => m.PracticeComponent),
  },
  {
    path: 'match/:id',
    loadComponent: () => import('./pages/match/match.component').then((m) => m.MatchComponent),
  },
  { path: '**', redirectTo: 'lobby' },
];
