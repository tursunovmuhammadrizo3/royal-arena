import { Component, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import { ApiService, GameCode, GameConfig, ItemsResponse, ToastService } from '@shared';
import { GAME_LABELS } from '../../core/admin-auth.service';
import {
  compareDecimals,
  extractErrorMessage,
  formatEditableDecimal,
  isValidDecimalInput,
} from '../../core/format';
import { AdminResetCardComponent } from '../../shared/admin-reset-card.component';
import { AdminSkeletonRowComponent } from '../../shared/admin-skeleton-row.component';

interface EditableGameRow {
  id: number;
  code: GameCode;
  name: string;
  commission_pct: string;
  min_stake: string;
  max_stake: string;
  is_active: boolean;
}

interface SettingFieldDef {
  key: string;
  label: string;
  hint: string;
  suffix: string;
  kind: 'money' | 'pct' | 'int';
}

@Component({
  selector: 'app-settings',
  standalone: true,
  imports: [FormsModule, AdminResetCardComponent, AdminSkeletonRowComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Sozlamalar va O‘yinlar</h2>
          <p class="admin-subtitle">Moliyaviy limitlar, foiz stavkalari va 4 ta o‘yin konfiguratsiyasi</p>
        </div>
        <div class="admin-head-actions">
          <button
            type="button"
            [disabled]="loading()"
            (click)="loadAll()"
            class="admin-btn admin-btn-secondary"
          >
            {{ loading() ? 'Yuklanmoqda...' : 'Yangilash' }}
          </button>
        </div>
      </div>

      @if (error()) {
        <div class="admin-alert admin-alert-danger" role="alert">
          <span>{{ error() }}</span>
        </div>
      }

      <div class="admin-panel">
        <div class="admin-panel-head">
          <div>
            <h3 class="admin-panel-title">Tizim sozlamalari</h3>
            <p class="admin-panel-desc">Depozit, pul yechish, hamkorlik dasturi va Hot Wallet limitlari</p>
          </div>
          @if (settingsDirty()) {
            <span class="pill pill-gold">Saqlanmagan o‘zgarishlar</span>
          }
        </div>

        <form (ngSubmit)="saveSettings()" class="admin-panel-body space-y-5">
          @if (loading() && !settingsLoaded()) {
            <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
              @for (field of settingFields; track field.key) {
                <div class="space-y-2">
                  <div class="admin-skeleton h-3.5 w-32"></div>
                  <div class="admin-skeleton h-[38px] w-full"></div>
                  <div class="admin-skeleton h-3 w-48"></div>
                </div>
              }
            </div>
          } @else {
            <div class="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
              @for (field of settingFields; track field.key) {
                <label class="admin-field">
                  <span class="admin-label">{{ field.label }}</span>
                  <div class="admin-input-group">
                    <input
                      type="text"
                      [name]="field.key"
                      [(ngModel)]="settingsForm[field.key]"
                      class="admin-input num"
                      [placeholder]="field.kind === 'pct' ? '0.00' : field.kind === 'int' ? '0' : '0.00'"
                    />
                    <span class="admin-input-suffix">{{ field.suffix }}</span>
                  </div>
                  <span class="admin-hint">{{ field.hint }}</span>
                </label>
              }
            </div>
          }

          <div class="flex flex-wrap items-center justify-end gap-2 border-t border-[var(--border-subtle)] pt-4">
            <button
              type="button"
              [disabled]="!settingsDirty() || savingSettings() || !settingsLoaded()"
              (click)="resetSettings()"
              class="admin-btn admin-btn-secondary"
            >
              Bekor qilish
            </button>
            <button
              type="submit"
              [disabled]="!settingsDirty() || savingSettings() || !settingsLoaded()"
              class="admin-btn admin-btn-primary"
            >
              {{ savingSettings() ? 'Saqlanmoqda...' : 'Sozlamalarni saqlash' }}
            </button>
          </div>
        </form>
      </div>

      <div class="admin-panel overflow-hidden">
        <div class="admin-panel-head">
          <div>
            <h3 class="admin-panel-title">O‘yinlar konfiguratsiyasi</h3>
            <p class="admin-panel-desc">Shashka, Bura, Shaxmat va Poker uchun komissiya, stavka oralig‘i va holat</p>
          </div>
        </div>

        <div class="admin-table-wrap">
          <table class="admin-table">
            <thead>
              <tr>
                <th>O‘yin</th>
                <th>Komissiya (%)</th>
                <th>Min stavka (TON)</th>
                <th>Max stavka (TON)</th>
                <th>Holat</th>
                <th class="is-right">Amal</th>
              </tr>
            </thead>
            <tbody>
              @if (loading() && games().length === 0) {
                @for (row of skeletonRows; track row) {
                  <tr appAdminSkeletonRow [widths]="skeletonWidths"></tr>
                }
              } @else {
                @for (game of games(); track game.id) {
                  <tr>
                    <td>
                      <div class="flex items-center gap-3">
                        <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-[var(--border-subtle)] bg-[var(--bg-app)] text-[#60A5FA]">
                          @switch (game.code) {
                            @case ('checkers') {
                              <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9">
                                <circle cx="12" cy="12" r="7.5" />
                                <circle cx="12" cy="12" r="3.5" />
                              </svg>
                            }
                            @case ('chess') {
                              <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                                <path d="M8 20h8M9 17h6M10 17l.6-5.5L8.5 9l1.5-4h4l1.5 4-2.1 2.5L14 17" />
                              </svg>
                            }
                            @case ('bura') {
                              <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                                <rect x="6" y="4" width="12" height="16" rx="2" />
                                <path d="m12 9 2.2 3-2.2 3-2.2-3L12 9Z" />
                              </svg>
                            }
                            @default {
                              <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                                <rect x="3" y="6.5" width="18" height="11" rx="5.5" />
                                <rect x="6.5" y="9.5" width="11" height="5" rx="2.5" />
                              </svg>
                            }
                          }
                        </span>
                        <div>
                          <p class="font-semibold text-[var(--text-primary)]">{{ gameLabel(game.code) }}</p>
                          <p class="admin-mono text-[11px] text-[var(--text-muted)]">{{ game.code }}</p>
                        </div>
                      </div>
                    </td>
                    <td>
                      <div class="admin-input-group w-28">
                        <input
                          type="text"
                          [(ngModel)]="game.commission_pct"
                          class="admin-input admin-input-compact num"
                          aria-label="Komissiya foizi"
                        />
                        <span class="admin-input-suffix">%</span>
                      </div>
                    </td>
                    <td>
                      <div class="admin-input-group w-36">
                        <input
                          type="text"
                          [(ngModel)]="game.min_stake"
                          class="admin-input admin-input-compact num"
                          aria-label="Minimal stavka"
                        />
                        <span class="admin-input-suffix">TON</span>
                      </div>
                    </td>
                    <td>
                      <div class="admin-input-group w-36">
                        <input
                          type="text"
                          [(ngModel)]="game.max_stake"
                          class="admin-input admin-input-compact num"
                          aria-label="Maksimal stavka"
                        />
                        <span class="admin-input-suffix">TON</span>
                      </div>
                    </td>
                    <td>
                      <button
                        type="button"
                        class="admin-switch"
                        [class.is-on]="game.is_active"
                        [attr.aria-pressed]="game.is_active"
                        (click)="game.is_active = !game.is_active"
                      >
                        <span class="admin-switch-track">
                          <span class="admin-switch-thumb"></span>
                        </span>
                        <span>{{ game.is_active ? 'Faol' : 'Pauza' }}</span>
                      </button>
                    </td>
                    <td class="is-right">
                      <button
                        type="button"
                        [disabled]="savingGameId() === game.id || !isGameDirty(game)"
                        (click)="saveGame(game)"
                        class="admin-btn admin-btn-sm"
                        [class]="isGameDirty(game) ? 'admin-btn-ton' : 'admin-btn-secondary'"
                      >
                        {{ savingGameId() === game.id ? 'Saqlanmoqda...' : 'Saqlash' }}
                      </button>
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="6" class="admin-empty">
                      O‘yinlar topilmadi.
                    </td>
                  </tr>
                }
              }
            </tbody>
          </table>
        </div>
      </div>

      <app-admin-reset-card (resetCompleted)="loadAll()" />
    </section>
  `,
})
export class SettingsComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);

  readonly settingFields: SettingFieldDef[] = [
    {
      key: 'min_deposit',
      label: 'Minimal depozit',
      hint: 'Hisobni to‘ldirish uchun eng kichik summa',
      suffix: 'TON',
      kind: 'money',
    },
    {
      key: 'min_withdraw',
      label: 'Minimal pul yechish',
      hint: 'Chiqim so‘rovi uchun ruxsat etilgan eng kichik summa',
      suffix: 'TON',
      kind: 'money',
    },
    {
      key: 'min_stake_ton',
      label: 'Minimal stavka (TON)',
      hint: 'Barcha o‘yinlar uchun qat’iy pastki chegara (min 0.1 TON)',
      suffix: 'TON',
      kind: 'money',
    },
    {
      key: 'referral_pct',
      label: 'Referral foizi',
      hint: 'Taklif qilingan o‘yinchi komissiyasidan ulush (0–100%)',
      suffix: '%',
      kind: 'pct',
    },
    {
      key: 'cashback_pct',
      label: 'Haftalik cashback',
      hint: 'Sof zarar uchun haftalik qaytarim foizi (0–100%)',
      suffix: '%',
      kind: 'pct',
    },
    {
      key: 'auto_withdraw_limit',
      label: 'Avto-chiqim limiti',
      hint: 'Bu miqdorgacha Hot Wallet avtomatik yuboradi',
      suffix: 'TON',
      kind: 'money',
    },
    {
      key: 'hot_wallet_max_balance',
      label: 'Hot Wallet max balans',
      hint: 'Xavfsizlik chegarasi; oshganda Dashboard ogohlantiradi',
      suffix: 'TON',
      kind: 'money',
    },
    {
      key: 'human_matchmaking_wait_min_sec',
      label: 'Odam kutish min',
      hint: 'Bot ulashdan oldin haqiqiy raqibni kutish (min, 0–300)',
      suffix: 'son',
      kind: 'int',
    },
    {
      key: 'human_matchmaking_wait_max_sec',
      label: 'Odam kutish max',
      hint: 'Bot ulashdan oldin haqiqiy raqibni kutish (max, 0–300)',
      suffix: 'son',
      kind: 'int',
    },
    {
      key: 'bots_min_online_night',
      label: 'Tungi onlayn botlar (min)',
      hint: 'Tungi soatlarda (02:00–07:59 UTC+5) faol botlar soni (0–100)',
      suffix: 'ta',
      kind: 'int',
    },
    {
      key: 'bots_max_online_peak',
      label: 'Pik onlayn botlar (max)',
      hint: 'Kechki pik vaqtda (18:00–01:59 UTC+5) faol botlar soni (0–100)',
      suffix: 'ta',
      kind: 'int',
    },
    {
      key: 'bots_shark_max_apex_wins',
      label: 'Anti-Shark max Apex g‘alaba',
      hint: 'Ketma-ket Apex g‘alabalar sonidan keyin botlardan ajratish',
      suffix: 'ta',
      kind: 'int',
    },
    {
      key: 'bots_shark_max_net_profit',
      label: 'Anti-Shark max sof foyda',
      hint: 'Botlarga qarshi ushbu sof foydadan keyin bloklash (TON)',
      suffix: 'TON',
      kind: 'money',
    },
    {
      key: 'free_daily_games_limit',
      label: 'Kunlik bepul o‘yinlar limiti',
      hint: 'Har bir o‘yinchi uchun kunlik bepul o‘yinlar soni (0–100)',
      suffix: 'ta',
      kind: 'int',
    },
    {
      key: 'story_share_min_poker_win_ton',
      label: 'Story ulashish uchun min Poker yutug‘i (TON)',
      hint: 'Pokerda Story ulashish tugmasi chiqishi uchun minimal yutuq',
      suffix: 'TON',
      kind: 'money',
    },
  ];

  settingsForm: Record<string, string> = this.emptySettingsMap();
  private originalSettings: Record<string, string> = this.emptySettingsMap();
  private originalGames = new Map<number, EditableGameRow>();

  readonly skeletonRows = [1, 2, 3, 4];
  readonly skeletonWidths = ['140px', '84px', '104px', '104px', '68px', '72px'];

  readonly games = signal<EditableGameRow[]>([]);
  readonly settingsLoaded = signal<boolean>(false);
  readonly loading = signal<boolean>(false);
  readonly savingSettings = signal<boolean>(false);
  readonly savingGameId = signal<number | null>(null);
  readonly error = signal<string>('');

  ngOnInit(): void {
    void this.loadAll();
  }

  gameLabel(code: GameCode): string {
    return GAME_LABELS[code] ?? code;
  }

  settingsDirty(): boolean {
    return this.settingFields.some(
      (field) => (this.settingsForm[field.key] ?? '').trim() !== (this.originalSettings[field.key] ?? '').trim(),
    );
  }

  resetSettings(): void {
    this.settingsForm = { ...this.originalSettings };
    this.error.set('');
  }

  isGameDirty(row: EditableGameRow): boolean {
    const snap = this.originalGames.get(row.id);
    if (!snap) {
      return false;
    }
    return (
      row.is_active !== snap.is_active ||
      row.commission_pct.trim() !== snap.commission_pct.trim() ||
      row.min_stake.trim() !== snap.min_stake.trim() ||
      row.max_stake.trim() !== snap.max_stake.trim()
    );
  }

  async loadAll(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const [settings, gamesRes] = await Promise.all([
        firstValueFrom(this.api.get<Record<string, string>>('/api/admin/settings')),
        firstValueFrom(this.api.get<ItemsResponse<GameConfig>>('/api/admin/games')),
      ]);
      const loadedSettings = this.syncSettingsMap(settings);
      this.settingsForm = { ...loadedSettings };
      this.originalSettings = { ...loadedSettings };

      const rows: EditableGameRow[] = (gamesRes.items ?? []).map((item) => ({
        id: item.id,
        code: item.code,
        name: item.name,
        commission_pct: item.commission_pct,
        min_stake: formatEditableDecimal(item.min_stake),
        max_stake: formatEditableDecimal(item.max_stake),
        is_active: item.is_active,
      }));
      this.originalGames.clear();
      for (const row of rows) {
        this.originalGames.set(row.id, { ...row });
      }
      this.games.set(rows);
      this.settingsLoaded.set(true);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Sozlamalarni yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }

  async saveSettings(): Promise<void> {
    this.error.set('');
    const payload: Record<string, string> = {};
    for (const field of this.settingFields) {
      const raw = (this.settingsForm[field.key] ?? '').trim();
      let valid = false;
      if (field.kind === 'pct') {
        valid = isValidDecimalInput(raw, { maxScale: 2, maxInteger: 100n });
      } else if (field.kind === 'int') {
        const parsed = Number(raw);
        valid = /^\d+$/.test(raw) && Number.isInteger(parsed) && parsed >= 0 && parsed <= 10000;
      } else {
        valid = isValidDecimalInput(raw);
      }
      if (!valid) {
        this.error.set(`«${field.label}» qiymati noto‘g‘ri kiritilgan.`);
        return;
      }
      payload[field.key] = raw;
    }

    const minStakeCmp = compareDecimals(payload['min_stake_ton'], '0.1');
    if (minStakeCmp === null || minStakeCmp < 0) {
      this.error.set('Minimal stavka 0.1 TON.');
      return;
    }
    const waitMin = Number(payload['human_matchmaking_wait_min_sec']);
    const waitMax = Number(payload['human_matchmaking_wait_max_sec']);
    if (waitMax < waitMin || waitMax > 300) {
      this.error.set('Odam kutish oralig‘i noto‘g‘ri (0–300, max >= min bo‘lishi kerak).');
      return;
    }
    const botNight = Number(payload['bots_min_online_night']);
    const botPeak = Number(payload['bots_max_online_peak']);
    if (botPeak > 100 || botNight > 100 || botPeak < botNight) {
      this.error.set('Onlayn botlar oralig‘i noto‘g‘ri (0–100, pik >= tun bo‘lishi kerak).');
      return;
    }
    const sharkWins = Number(payload['bots_shark_max_apex_wins']);
    if (sharkWins < 1 || sharkWins > 100) {
      this.error.set('Anti-Shark max Apex g‘alaba 1 dan 100 gacha bo‘lishi kerak.');
      return;
    }
    const freeLimit = Number(payload['free_daily_games_limit']);
    if (freeLimit < 0 || freeLimit > 100) {
      this.error.set('Kunlik bepul o‘yinlar limiti 0 dan 100 gacha bo‘lishi kerak.');
      return;
    }

    this.savingSettings.set(true);
    try {
      const updated = await firstValueFrom(this.api.patch<Record<string, string>>('/api/admin/settings', payload));
      const synced = this.syncSettingsMap(updated);
      this.settingsForm = { ...synced };
      this.originalSettings = { ...synced };
      this.toast.success('Tizim sozlamalari saqlandi.');
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Sozlamalarni saqlab bo‘lmadi.'));
    } finally {
      this.savingSettings.set(false);
    }
  }

  async saveGame(row: EditableGameRow): Promise<void> {
    this.error.set('');
    const commission = row.commission_pct.trim();
    const minStake = row.min_stake.trim();
    const maxStake = row.max_stake.trim();
    if (!isValidDecimalInput(commission, { maxScale: 2, maxInteger: 100n })) {
      this.error.set(`${this.gameLabel(row.code)}: komissiya 0–100% oralig‘ida bo‘lishi kerak.`);
      return;
    }
    if (!isValidDecimalInput(minStake, { positive: true }) || !isValidDecimalInput(maxStake, { positive: true })) {
      this.error.set(`${this.gameLabel(row.code)}: stavka qiymatlari musbat son bo‘lishi kerak.`);
      return;
    }
    const minFloor = compareDecimals(minStake, '0.1');
    if (minFloor === null || minFloor < 0) {
      this.error.set(`${this.gameLabel(row.code)}: minimal stavka 0.1 TON.`);
      return;
    }
    const maxVsMin = compareDecimals(maxStake, minStake);
    if (maxVsMin === null || maxVsMin < 0) {
      this.error.set(`${this.gameLabel(row.code)}: max stavka min stavkadan kichik bo‘lmasligi kerak.`);
      return;
    }

    this.savingGameId.set(row.id);
    try {
      const updated = await firstValueFrom(
        this.api.patch<GameConfig>(`/api/admin/games/${row.id}`, {
          is_active: row.is_active,
          commission_pct: commission,
          min_stake: minStake,
          max_stake: maxStake,
        }),
      );
      const normalized: EditableGameRow = {
        id: updated.id,
        code: updated.code,
        name: updated.name,
        commission_pct: updated.commission_pct,
        min_stake: formatEditableDecimal(updated.min_stake),
        max_stake: formatEditableDecimal(updated.max_stake),
        is_active: updated.is_active,
      };
      this.originalGames.set(normalized.id, { ...normalized });
      this.games.update((list) => list.map((item) => (item.id === normalized.id ? normalized : item)));
      this.toast.success(`${this.gameLabel(updated.code)} sozlamalari yangilandi.`);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'O‘yin sozlamalarini yangilab bo‘lmadi.'));
    } finally {
      this.savingGameId.set(null);
    }
  }

  private syncSettingsMap(source: Record<string, string>): Record<string, string> {
    const mapped = this.emptySettingsMap();
    for (const field of this.settingFields) {
      const raw = source[field.key] ?? '';
      mapped[field.key] = field.kind === 'money' ? formatEditableDecimal(raw) : raw;
    }
    return mapped;
  }

  private emptySettingsMap(): Record<string, string> {
    return {
      min_deposit: '',
      min_withdraw: '',
      min_stake_ton: '',
      human_matchmaking_wait_min_sec: '',
      human_matchmaking_wait_max_sec: '',
      referral_pct: '',
      cashback_pct: '',
      auto_withdraw_limit: '',
      hot_wallet_max_balance: '',
      bots_min_online_night: '',
      bots_max_online_peak: '',
      bots_shark_max_apex_wins: '',
      bots_shark_max_net_profit: '',
      free_daily_games_limit: '',
      story_share_min_poker_win_ton: '',
    };
  }
}
