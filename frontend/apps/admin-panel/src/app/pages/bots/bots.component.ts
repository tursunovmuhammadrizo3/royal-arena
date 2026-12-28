import { DatePipe } from '@angular/common';
import { Component, OnDestroy, OnInit, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { firstValueFrom } from 'rxjs';
import {
  ApiService,
  BotConfigPayload,
  BotListPage,
  BotListRow,
  BotRecoverResponse,
  BotStatsResponse,
  BotSyncResponse,
  ToastService,
  TonPipe,
  UnblockSharkResponse,
} from '@shared';
import { compareDecimals, extractErrorMessage, formatInteger, isGreaterThanZero, isValidDecimalInput } from '../../core/format';
import { AdminResetCardComponent } from '../../shared/admin-reset-card.component';

@Component({
  selector: 'app-bots',
  standalone: true,
  imports: [DatePipe, FormsModule, TonPipe, AdminResetCardComponent],
  template: `
    <section class="admin-page">
      <div class="admin-page-head">
        <div>
          <h2 class="admin-title">Bot Tizimi</h2>
          <p class="admin-subtitle">
            Botlar boshqaruvi, qaytarish zaxirasi, moliyaviy jurnal va anti-shark nazorati
          </p>
        </div>
        <div class="admin-head-actions">
          <button
            type="button"
            [disabled]="loading()"
            (click)="loadStats()"
            class="admin-btn admin-btn-secondary"
          >
            {{ loading() ? 'Yangilanmoqda...' : 'Yangilash' }}
          </button>
          @if (stats(); as data) {
            <button
              type="button"
              [disabled]="toggling()"
              (click)="toggleBotsEnabled(!data.bots_enabled)"
              class="admin-btn"
              [class]="data.bots_enabled ? 'admin-btn-danger' : 'admin-btn-primary'"
            >
              {{
                toggling()
                  ? 'Saqlanmoqda...'
                  : data.bots_enabled
                    ? 'Bot tizimini o‘chirish'
                    : 'Bot tizimini yoqish'
              }}
            </button>
          }
        </div>
      </div>

      @if (error()) {
        <div class="admin-alert admin-alert-danger" role="alert">
          <span>{{ error() }}</span>
        </div>
      }

      @if (stats(); as health) {
        <div class="admin-panel flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
          <div class="flex flex-wrap items-center gap-3 text-xs">
            <span class="pill" [class]="health.scheduler_alive ? 'pill-emerald' : 'pill-danger'">
              Scheduler holati: {{ health.scheduler_alive ? 'Ishlayapti' : 'Qotgan' }}
            </span>
            <span class="text-[var(--text-secondary)] num">
              Oxirgi bot yurishi:
              <strong class="text-[var(--text-primary)]">{{ formatRelativeSeconds(health.last_bot_move_at) }}</strong>
            </span>
            <span class="text-[var(--text-secondary)] num">
              Oxirgi 5 daqiqadagi yurishlar:
              <strong class="text-[var(--text-primary)]">{{ formatInteger(health.moves_last_5m ?? 0) }}</strong>
            </span>
            <span class="text-[var(--text-secondary)] num">
              Watchdog tiklashlari:
              <strong class="text-[var(--text-primary)]">{{ formatInteger(health.watchdog_recoveries_today ?? 0) }}</strong>
            </span>
          </div>
          <button
            type="button"
            [disabled]="recovering()"
            (click)="recoverStuckGames()"
            class="admin-btn admin-btn-secondary admin-btn-sm"
          >
            {{ recovering() ? 'Tozalanmoqda...' : "Qotgan o'yinlarni tozalash" }}
          </button>
        </div>
      }

      <div class="flex flex-wrap gap-2 border-b border-[var(--border-subtle)] pb-3">
        <button
          type="button"
          (click)="switchTab('overview')"
          class="admin-btn"
          [class]="activeTab() === 'overview' ? 'admin-btn-primary' : 'admin-btn-secondary'"
        >
          Umumiy holat va Zaxira
        </button>
        <button
          type="button"
          (click)="switchTab('list')"
          class="admin-btn"
          [class]="activeTab() === 'list' ? 'admin-btn-primary' : 'admin-btn-secondary'"
        >
          Botlar ro'yxati ({{ formatInteger(stats()?.total_bots ?? 100) }})
        </button>
      </div>

      @if (activeTab() === 'overview' && stats(); as data) {
        <div class="admin-panel flex flex-wrap items-center justify-between gap-4 px-5 py-4">
          <div class="flex flex-wrap items-center gap-3">
            <span class="pill" [class]="data.bots_enabled ? 'pill-emerald' : 'pill-danger'">
              {{ data.bots_enabled ? 'Bot tizimi yoqilgan' : 'Bot tizimi o‘chirilgan' }}
            </span>
            <span class="pill" [class]="isRecoveryMode(data) ? 'pill-gold' : 'pill-emerald'">
              Zaxira holati: {{ isRecoveryMode(data) ? 'Qarz qoplanmoqda' : 'Barqaror' }}
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-4 text-xs text-[var(--text-secondary)] num">
            <span>Poker o‘rinlari: <strong class="text-[var(--text-primary)]">{{ formatInteger(data.active_bot_poker_seats) }}</strong></span>
            <span>1v1 (Odam vs Bot): <strong class="text-[var(--text-primary)]">{{ formatInteger(data.active_bot_vs_human_matches) }}</strong></span>
            <span>Jonli fon o‘yinlari: <strong class="text-[var(--text-primary)]">{{ formatInteger(data.active_ambient_matches) }}</strong></span>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-5">
          <article class="admin-panel p-5">
            <p class="text-xs font-medium text-[var(--text-secondary)]">Qulflangan sof foyda (TON)</p>
            <p class="mt-3 text-2xl font-bold tracking-tight text-[var(--accent-emerald)] num leading-none">
              {{ data.locked_house_profit | ton:'grouped' }}
              <span class="ml-1 text-xs font-semibold text-[var(--text-muted)]">TON</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Platformaga ajratilgan sof foyda</p>
          </article>

          <article class="admin-panel p-5">
            <p class="text-xs font-medium text-[var(--text-secondary)]">Qaytarish zaxirasi (TON)</p>
            <p class="mt-3 text-2xl font-bold tracking-tight text-[#60A5FA] num leading-none">
              {{ data.available_giveback_pool | ton:'grouped' }}
              <span class="ml-1 text-xs font-semibold text-[var(--text-muted)]">TON</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)] num">
              Bron qilingan: {{ data.reserved_giveback_pool | ton:'grouped' }} TON
            </p>
          </article>

          <article class="admin-panel p-5">
            <p class="text-xs font-medium text-[var(--text-secondary)]">Qoplash qarzi (TON)</p>
            <p
              class="mt-3 text-2xl font-bold tracking-tight num leading-none"
              [class]="isRecoveryMode(data) ? 'text-[var(--accent-danger)]' : 'text-[var(--text-primary)]'"
            >
              {{ data.recovery_debt | ton:'grouped' }}
              <span class="ml-1 text-xs font-semibold text-[var(--text-muted)]">TON</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">
              {{ isRecoveryMode(data) ? 'Qaytarish vaqtincha bloklangan' : 'Qarz mavjud emas' }}
            </p>
          </article>

          <article class="admin-panel p-5">
            <p class="text-xs font-medium text-[var(--text-secondary)]">Onlayn botlar</p>
            <p class="mt-3 text-2xl font-bold tracking-tight text-[var(--text-primary)] num leading-none">
              {{ formatInteger(data.currently_online_bots) }}
              <span class="text-sm font-semibold text-[var(--text-muted)]">/ {{ formatInteger(data.total_bots) }}</span>
            </p>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Faol o‘yin va poker stollarida</p>
          </article>

          <article class="admin-panel p-5">
            <p class="text-xs font-medium text-[var(--text-secondary)]">Jami yutuq / qaytarish (TON)</p>
            <div class="mt-3 space-y-1 num">
              <p class="text-lg font-bold text-[var(--accent-emerald)] leading-none">
                +{{ data.total_bot_wins | ton:'grouped' }}
              </p>
              <p class="text-sm font-semibold text-[var(--accent-gold)] leading-none">
                -{{ data.total_bot_losses | ton:'grouped' }}
              </p>
            </div>
            <p class="mt-2 text-xs text-[var(--text-muted)]">Ulush: {{ data.giveback_share_pct }}%</p>
          </article>
        </div>

        <form (ngSubmit)="saveConfig()" class="admin-panel p-5 space-y-5">
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h3 class="text-base font-semibold text-[var(--text-primary)]">Jonli sozlamalar</h3>
              <p class="text-xs text-[var(--text-muted)]">O‘zgarishlar serverni qayta ishga tushirmasdan darhol kuchga kiradi</p>
            </div>
            <button
              type="submit"
              [disabled]="savingConfig()"
              class="admin-btn admin-btn-primary"
            >
              {{ savingConfig() ? 'Saqlanmoqda...' : 'Sozlamalarni saqlash' }}
            </button>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <div>
              <label class="admin-label" for="cfgGivebackPct">Qaytarish ulushi % (50–95)</label>
              <input
                id="cfgGivebackPct"
                name="cfgGivebackPct"
                type="number"
                step="0.5"
                min="50"
                max="95"
                required
                [(ngModel)]="form.bots_giveback_share_pct"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMaxSinglePct">Bitta o‘yinchiga max ulush % (5–50)</label>
              <input
                id="cfgMaxSinglePct"
                name="cfgMaxSinglePct"
                type="number"
                step="0.5"
                min="5"
                max="50"
                required
                [(ngModel)]="form.bots_max_single_giveback_share_pct"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMaxGiveback24h">24s ichida max giveback soni</label>
              <input
                id="cfgMaxGiveback24h"
                name="cfgMaxGiveback24h"
                type="number"
                step="1"
                min="0"
                max="100"
                required
                [(ngModel)]="form.bots_max_giveback_per_user_24h"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgBootstrapStake">Start stavka limiti (TON)</label>
              <input
                id="cfgBootstrapStake"
                name="cfgBootstrapStake"
                type="number"
                step="0.01"
                min="0"
                required
                [(ngModel)]="form.bots_bootstrap_max_stake"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMax1v1Stake">Maks 1v1 stavka (TON)</label>
              <input
                id="cfgMax1v1Stake"
                name="cfgMax1v1Stake"
                type="number"
                step="0.1"
                min="0"
                required
                [(ngModel)]="form.bots_max_1v1_stake"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMaxPokerBB">Maks Poker BB (TON)</label>
              <input
                id="cfgMaxPokerBB"
                name="cfgMaxPokerBB"
                type="number"
                step="0.01"
                min="0"
                required
                [(ngModel)]="form.bots_max_poker_bb"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgTargetOnline">Onlayn botlar (maqsad)</label>
              <input
                id="cfgTargetOnline"
                name="cfgTargetOnline"
                type="number"
                step="1"
                min="0"
                max="100"
                required
                [(ngModel)]="form.bots_target_online"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgAmbientMatches">Jonli fon o‘yinlari</label>
              <input
                id="cfgAmbientMatches"
                name="cfgAmbientMatches"
                type="number"
                step="1"
                min="0"
                max="50"
                required
                [(ngModel)]="form.bots_ambient_live_matches"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMinOnlineNight">Tun onlayn min (0–100)</label>
              <input
                id="cfgMinOnlineNight"
                name="cfgMinOnlineNight"
                type="number"
                step="1"
                min="0"
                max="100"
                required
                [(ngModel)]="form.bots_min_online_night"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMaxOnlinePeak">Pik onlayn max (0–100)</label>
              <input
                id="cfgMaxOnlinePeak"
                name="cfgMaxOnlinePeak"
                type="number"
                step="1"
                min="0"
                max="100"
                required
                [(ngModel)]="form.bots_max_online_peak"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgSharkWins">Anti-Shark max Apex g‘alaba</label>
              <input
                id="cfgSharkWins"
                name="cfgSharkWins"
                type="number"
                step="1"
                min="1"
                max="100"
                required
                [(ngModel)]="form.bots_shark_max_apex_wins"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgSharkProfit">Anti-Shark max sof foyda (TON)</label>
              <input
                id="cfgSharkProfit"
                name="cfgSharkProfit"
                type="number"
                step="0.1"
                min="0"
                required
                [(ngModel)]="form.bots_shark_max_net_profit"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgMinStake">Minimal stavka (TON)</label>
              <input
                id="cfgMinStake"
                name="cfgMinStake"
                type="number"
                step="0.05"
                min="0.1"
                required
                [(ngModel)]="form.min_stake_ton"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgWaitMinSec">Odam kutish min (soniya)</label>
              <input
                id="cfgWaitMinSec"
                name="cfgWaitMinSec"
                type="number"
                step="1"
                min="0"
                max="300"
                required
                [(ngModel)]="form.human_matchmaking_wait_min_sec"
                class="admin-input w-full num"
              />
            </div>

            <div>
              <label class="admin-label" for="cfgWaitMaxSec">Odam kutish max (soniya)</label>
              <input
                id="cfgWaitMaxSec"
                name="cfgWaitMaxSec"
                type="number"
                step="1"
                min="0"
                max="300"
                required
                [(ngModel)]="form.human_matchmaking_wait_max_sec"
                class="admin-input w-full num"
              />
            </div>
          </div>
        </form>

        <div class="admin-panel overflow-hidden">
          <div class="border-b border-[var(--border-subtle)] px-5 py-4">
            <h3 class="text-base font-semibold text-[var(--text-primary)]">Botlardan ajratilgan o‘yinchilar (Anti-Shark)</h3>
            <p class="text-xs text-[var(--text-muted)]">Apex botlarga qarshi ketma-ket g‘alaba qozongan yoki shubhali faollik ko‘rsatgan hisoblar</p>
          </div>
          <div class="admin-table-wrap">
            <table class="admin-table">
              <thead>
                <tr>
                  <th>O‘yinchi</th>
                  <th>O‘yinlar / G‘alabalar</th>
                  <th>Ketma-ket Apex g‘alaba</th>
                  <th>Sof natija (TON)</th>
                  <th>Blok tugash vaqti</th>
                  <th class="is-right">Amal</th>
                </tr>
              </thead>
              <tbody>
                @for (item of data.shark_blocked_users; track item.user_id) {
                  <tr>
                    <td>
                      <p class="font-semibold text-[var(--text-primary)]">{{ item.username }}</p>
                      <p class="admin-mono text-[11px] text-[var(--text-muted)]">#{{ item.user_id }}</p>
                    </td>
                    <td class="num text-[var(--text-secondary)]">
                      {{ item.matches_vs_bots }} / {{ item.wins_vs_bots }}
                    </td>
                    <td class="num font-semibold text-[var(--accent-gold)]">
                      {{ item.consecutive_wins_vs_apex }}
                    </td>
                    <td class="num font-semibold text-[var(--accent-emerald)]">
                      {{ item.net_profit_vs_bots | ton:'grouped' }}
                    </td>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ item.shark_blocked_until | date: 'dd.MM.yyyy HH:mm' }}
                    </td>
                    <td class="is-right">
                      <button
                        type="button"
                        [disabled]="unblockingId() === item.user_id"
                        (click)="unblockShark(item.user_id)"
                        class="admin-btn admin-btn-success-soft admin-btn-sm"
                      >
                        {{ unblockingId() === item.user_id ? 'Bajarilmoqda...' : 'Ruxsat berish' }}
                      </button>
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="6" class="admin-empty">
                      Hozirda botlardan ajratilgan o‘yinchilar yo‘q.
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        </div>

        <div class="admin-panel overflow-hidden">
          <div class="border-b border-[var(--border-subtle)] px-5 py-4">
            <h3 class="text-base font-semibold text-[var(--text-primary)]">So‘nggi Odam vs Bot moliyaviy jurnali</h3>
            <p class="text-xs text-[var(--text-muted)]">Oxirgi 50 ta haqiqiy hisob-kitob operatsiyasi (bot va sinov akkauntlarsiz)</p>
          </div>
          <div class="admin-table-wrap">
            <table class="admin-table">
              <thead>
                <tr>
                  <th>Sana</th>
                  <th>O‘yin</th>
                  <th>O‘yinchi</th>
                  <th>Bot</th>
                  <th>Stavka</th>
                  <th>To‘lov</th>
                  <th>Qulflangan foyda</th>
                  <th>Zaxira +/-</th>
                  <th>Rejim</th>
                </tr>
              </thead>
              <tbody>
                @for (row of data.recent_ledger; track row.id) {
                  <tr>
                    <td class="num text-xs text-[var(--text-secondary)] whitespace-nowrap">
                      {{ row.created_at | date: 'dd.MM HH:mm' }}
                    </td>
                    <td>
                      <span class="pill pill-ton uppercase">{{ row.game_code }}</span>
                    </td>
                    <td>
                      <span class="font-medium text-[var(--text-primary)]">{{ row.human_username }}</span>
                      <span class="ml-1 admin-mono text-[11px] text-[var(--text-muted)]">#{{ row.human_user_id }}</span>
                    </td>
                    <td class="text-[var(--text-secondary)]">{{ row.bot_username }}</td>
                    <td class="num whitespace-nowrap">{{ row.human_bet | ton:'grouped' }}</td>
                    <td class="num whitespace-nowrap">{{ row.human_payout | ton:'grouped' }}</td>
                    <td class="num whitespace-nowrap text-[var(--accent-emerald)]">
                      {{ row.locked_profit_delta | ton:'grouped' }}
                    </td>
                    <td
                      class="num whitespace-nowrap font-medium"
                      [class]="isNegative(row.giveback_pool_delta) ? 'text-[var(--accent-danger)]' : 'text-[#60A5FA]'"
                    >
                      {{ row.giveback_pool_delta | ton:'grouped' }}
                    </td>
                    <td>
                      <span class="pill" [class]="modePillClass(row.skill_mode_used)">
                        {{ modeLabel(row.skill_mode_used) }}
                      </span>
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="9" class="admin-empty">
                      Hozircha moliyaviy jurnal yozuvlari mavjud emas.
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        </div>

        <app-admin-reset-card (resetCompleted)="onSystemReset()" />
      }

      @if (activeTab() === 'list') {
        <div class="admin-panel overflow-hidden">
          <div class="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border-subtle)] px-5 py-4">
            <div class="flex flex-wrap items-center gap-2">
              <input
                type="text"
                [(ngModel)]="botSearch"
                (keyup.enter)="searchBots()"
                placeholder="Username, ism yoki ID bo'yicha qidirish..."
                class="admin-input w-72"
              />
              <button
                type="button"
                [disabled]="listLoading()"
                (click)="searchBots()"
                class="admin-btn admin-btn-secondary"
              >
                Qidirish
              </button>
            </div>
            <button
              type="button"
              [disabled]="syncing()"
              (click)="syncBots()"
              class="admin-btn admin-btn-primary"
            >
              {{ syncing() ? 'Sinxronlanmoqda...' : 'Botlarni qayta sinxronlash' }}
            </button>
          </div>

          <div class="admin-table-wrap">
            <table class="admin-table">
              <thead>
                <tr>
                  <th>ID</th>
                  <th>Bot</th>
                  <th>Daraja</th>
                  <th>ELO</th>
                  <th>Faol soatlar</th>
                  <th>O'yinlar</th>
                  <th>Holat</th>
                  <th>Bugungi o'yinlar</th>
                  <th>Odamlar vs (G'/M)</th>
                </tr>
              </thead>
              <tbody>
                @for (bot of botList(); track bot.user_id) {
                  <tr>
                    <td class="num text-[var(--text-muted)]">#{{ bot.user_id }}</td>
                    <td>
                      <div class="font-medium text-[var(--text-primary)]">{{ bot.first_name }}</div>
                      <div class="text-xs text-[var(--text-muted)]">&#64;{{ bot.username }}</div>
                    </td>
                    <td>
                      <span class="pill" [class]="bot.persona_tier === 'apex' ? 'pill-danger' : 'pill-muted'">
                        {{ bot.persona_tier === 'apex' ? 'Apex' : 'Kuchli' }}
                      </span>
                    </td>
                    <td class="num">{{ formatInteger(bot.elo) }}</td>
                    <td class="num text-xs text-[var(--text-secondary)]">
                      {{ formatHour(bot.active_hour_start) }} - {{ formatHour(bot.active_hour_end) }}
                    </td>
                    <td class="text-xs text-[var(--text-secondary)]">
                      {{ bot.preferred_games.join(', ') }}
                    </td>
                    <td>
                      <span class="pill" [class]="activityPillClass(bot)">
                        {{ bot.current_activity }}
                      </span>
                    </td>
                    <td class="num">{{ formatInteger(bot.matches_today) }}</td>
                    <td class="num">
                      <span class="text-[var(--accent-emerald)]">{{ formatInteger(bot.wins_vs_humans) }}</span>
                      /
                      <span class="text-[var(--accent-danger)]">{{ formatInteger(bot.losses_vs_humans) }}</span>
                    </td>
                  </tr>
                } @empty {
                  <tr>
                    <td colspan="9" class="admin-empty">
                      {{ listLoading() ? 'Botlar yuklanmoqda...' : 'Botlar topilmadi.' }}
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--border-subtle)] px-5 py-3 text-xs text-[var(--text-secondary)]">
            <span class="num">Jami: {{ formatInteger(botTotal()) }} ta bot</span>
            <div class="flex items-center gap-2">
              <button
                type="button"
                [disabled]="listLoading() || botOffset() === 0"
                (click)="prevBotsPage()"
                class="admin-btn admin-btn-secondary"
              >
                Oldingi
              </button>
              <button
                type="button"
                [disabled]="listLoading() || botOffset() + botLimit >= botTotal()"
                (click)="nextBotsPage()"
                class="admin-btn admin-btn-secondary"
              >
                Keyingi
              </button>
            </div>
          </div>
        </div>
      }
    </section>
  `,
})
export class BotsComponent implements OnInit, OnDestroy {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  private tickTimer: ReturnType<typeof setInterval> | null = null;

  readonly nowMs = signal<number>(Date.now());
  readonly activeTab = signal<'overview' | 'list'>('overview');
  readonly stats = signal<BotStatsResponse | null>(null);
  readonly loading = signal<boolean>(false);
  readonly toggling = signal<boolean>(false);
  readonly recovering = signal<boolean>(false);
  readonly savingConfig = signal<boolean>(false);
  readonly unblockingId = signal<number | null>(null);
  readonly botList = signal<BotListRow[]>([]);
  readonly botTotal = signal<number>(0);
  readonly botOffset = signal<number>(0);
  readonly botLimit = 25;
  readonly listLoading = signal<boolean>(false);
  readonly syncing = signal<boolean>(false);
  readonly error = signal<string>('');
  botSearch = '';

  form: BotConfigPayload = {
    bots_enabled: true,
    bots_target_online: 18,
    bots_min_online_night: 12,
    bots_max_online_peak: 46,
    bots_giveback_share_pct: '80.00',
    bots_max_single_giveback_share_pct: '25.00',
    bots_max_giveback_per_user_24h: 2,
    bots_bootstrap_max_stake: '0.25',
    bots_max_1v1_stake: '5.00',
    bots_max_poker_bb: '0.20',
    bots_ambient_live_matches: 3,
    bots_shark_max_apex_wins: 2,
    bots_shark_max_net_profit: '1.00',
    min_stake_ton: '0.10',
    human_matchmaking_wait_min_sec: 8,
    human_matchmaking_wait_max_sec: 18,
  };

  ngOnInit(): void {
    void this.loadStats();
    this.tickTimer = setInterval(() => {
      this.nowMs.set(Date.now());
    }, 1000);
  }

  ngOnDestroy(): void {
    if (this.tickTimer !== null) {
      clearInterval(this.tickTimer);
      this.tickTimer = null;
    }
  }

  formatRelativeSeconds(raw?: string): string {
    if (!raw) {
      return "Hali yo'q";
    }
    const ts = Date.parse(raw);
    if (!Number.isFinite(ts)) {
      return "Hali yo'q";
    }
    const diffSec = Math.max(0, Math.floor((this.nowMs() - ts) / 1000));
    if (diffSec < 60) {
      return `${diffSec} soniya oldin`;
    }
    const mins = Math.floor(diffSec / 60);
    if (mins < 60) {
      return `${mins} daqiqa oldin`;
    }
    const hours = Math.floor(mins / 60);
    return `${hours} soat oldin`;
  }

  async recoverStuckGames(): Promise<void> {
    this.recovering.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(
        this.api.post<BotRecoverResponse>('/api/admin/bots/recover', {}),
      );
      this.toast.success(
        `Tozalandi: ${this.formatInteger(res.cleaned_matches)} ta o'yin, tiklandi: ${this.formatInteger(res.recovered_poker_tables)} ta poker stoli, faol: ${this.formatInteger(res.active_tables_after)} ta.`,
      );
      await this.loadStats();
    } catch (err) {
      this.error.set(extractErrorMessage(err, "Qotgan o'yinlarni tozalashda xatolik yuz berdi."));
    } finally {
      this.recovering.set(false);
    }
  }

  switchTab(tab: 'overview' | 'list'): void {
    this.activeTab.set(tab);
    if (tab === 'list' && this.botList().length === 0) {
      void this.loadBotList();
    }
  }

  formatHour(hour: number): string {
    return `${String(hour).padStart(2, '0')}:00`;
  }

  activityPillClass(bot: BotListRow): string {
    if (!bot.is_currently_online) {
      return 'pill-muted';
    }
    if (bot.current_activity === 'Pokerda' || bot.current_activity === "O'yinda") {
      return 'pill-emerald';
    }
    return 'pill-gold';
  }

  async loadBotList(): Promise<void> {
    this.listLoading.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(
        this.api.get<BotListPage>('/api/admin/bots/list', {
          q: this.botSearch.trim(),
          limit: this.botLimit,
          offset: this.botOffset(),
        }),
      );
      this.botList.set(res.items ?? []);
      this.botTotal.set(res.total ?? 0);
    } catch (err) {
      this.error.set(extractErrorMessage(err, "Botlar ro'yxatini yuklab bo'lmadi."));
    } finally {
      this.listLoading.set(false);
    }
  }

  searchBots(): void {
    this.botOffset.set(0);
    void this.loadBotList();
  }

  prevBotsPage(): void {
    const next = Math.max(0, this.botOffset() - this.botLimit);
    this.botOffset.set(next);
    void this.loadBotList();
  }

  nextBotsPage(): void {
    if (this.botOffset() + this.botLimit < this.botTotal()) {
      this.botOffset.set(this.botOffset() + this.botLimit);
      void this.loadBotList();
    }
  }

  async syncBots(): Promise<void> {
    this.syncing.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(this.api.post<BotSyncResponse>('/api/admin/bots/sync', {}));
      this.toast.success(`${this.formatInteger(res.synced)} ta bot muvaffaqiyatli sinxronlandi.`);
      await Promise.all([this.loadStats(), this.loadBotList()]);
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Botlarni sinxronlashda xatolik yuz berdi.'));
    } finally {
      this.syncing.set(false);
    }
  }

  formatInteger(value: number): string {
    return formatInteger(value);
  }

  isRecoveryMode(data: BotStatsResponse): boolean {
    return isGreaterThanZero(data.recovery_debt);
  }

  isNegative(value: string): boolean {
    const parsed = Number(value);
    return Number.isFinite(parsed) && parsed < 0;
  }

  modeLabel(mode: string): string {
    switch (mode) {
      case 'apex':
        return 'Apex';
      case 'strong':
        return 'Kuchli';
      case 'giveback':
        return 'Qaytarish';
      default:
        return mode;
    }
  }

  modePillClass(mode: string): string {
    switch (mode) {
      case 'apex':
        return 'pill-danger';
      case 'giveback':
        return 'pill-emerald';
      default:
        return 'pill-muted';
    }
  }

  async loadStats(): Promise<void> {
    this.loading.set(true);
    this.error.set('');
    try {
      const res = await firstValueFrom(this.api.get<BotStatsResponse>('/api/admin/bots/stats'));
      this.stats.set(res);
      if (res.config) {
        this.form = { ...res.config };
      }
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Bot tizimi ma’lumotlarini yuklab bo‘lmadi.'));
    } finally {
      this.loading.set(false);
    }
  }

  async toggleBotsEnabled(enabled: boolean): Promise<void> {
    this.toggling.set(true);
    this.error.set('');
    try {
      await firstValueFrom(
        this.api.patch<BotConfigPayload>('/api/admin/bots/config', {
          bots_enabled: enabled,
        }),
      );
      this.toast.success(enabled ? 'Bot tizimi yoqildi.' : 'Bot tizimi o‘chirildi.');
      await this.loadStats();
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Bot holatini o‘zgartirib bo‘lmadi.'));
    } finally {
      this.toggling.set(false);
    }
  }

  async saveConfig(): Promise<void> {
    this.error.set('');
    const minStakeStr = String(this.form.min_stake_ton ?? '').trim();
    if (!isValidDecimalInput(minStakeStr, { positive: true })) {
      this.error.set('Minimal stavka musbat son bo‘lishi kerak.');
      return;
    }
    const minStakeCmp = compareDecimals(minStakeStr, '0.1');
    if (minStakeCmp === null || minStakeCmp < 0) {
      this.error.set('Minimal stavka 0.1 TON.');
      return;
    }
    const nightMin = Number(this.form.bots_min_online_night);
    const peakMax = Number(this.form.bots_max_online_peak);
    if (!Number.isInteger(nightMin) || !Number.isInteger(peakMax) || nightMin < 0 || peakMax > 100 || peakMax < nightMin) {
      this.error.set('Onlayn botlar oralig‘i noto‘g‘ri (0–100, pik >= tun bo‘lishi kerak).');
      return;
    }
    const waitMin = Number(this.form.human_matchmaking_wait_min_sec);
    const waitMax = Number(this.form.human_matchmaking_wait_max_sec);
    if (!Number.isInteger(waitMin) || !Number.isInteger(waitMax) || waitMin < 0 || waitMax > 300 || waitMax < waitMin) {
      this.error.set('Odam kutish oralig‘i noto‘g‘ri (0–300, max >= min bo‘lishi kerak).');
      return;
    }

    this.savingConfig.set(true);
    try {
      const updated = await firstValueFrom(
        this.api.patch<BotConfigPayload>('/api/admin/bots/config', {
          bots_target_online: Number(this.form.bots_target_online),
          bots_min_online_night: nightMin,
          bots_max_online_peak: peakMax,
          bots_giveback_share_pct: String(this.form.bots_giveback_share_pct),
          bots_max_single_giveback_share_pct: String(this.form.bots_max_single_giveback_share_pct),
          bots_max_giveback_per_user_24h: Number(this.form.bots_max_giveback_per_user_24h),
          bots_bootstrap_max_stake: String(this.form.bots_bootstrap_max_stake),
          bots_max_1v1_stake: String(this.form.bots_max_1v1_stake),
          bots_max_poker_bb: String(this.form.bots_max_poker_bb),
          bots_ambient_live_matches: Number(this.form.bots_ambient_live_matches),
          bots_shark_max_apex_wins: Number(this.form.bots_shark_max_apex_wins),
          bots_shark_max_net_profit: String(this.form.bots_shark_max_net_profit),
          min_stake_ton: minStakeStr,
          human_matchmaking_wait_min_sec: waitMin,
          human_matchmaking_wait_max_sec: waitMax,
        }),
      );
      this.form = { ...updated };
      this.toast.success('Bot sozlamalari saqlandi va jonli qo‘llanildi.');
      await this.loadStats();
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Sozlamalarni saqlab bo‘lmadi.'));
    } finally {
      this.savingConfig.set(false);
    }
  }

  onSystemReset(): void {
    this.botList.set([]);
    this.botOffset.set(0);
    void this.loadStats();
  }

  async unblockShark(userId: number): Promise<void> {
    this.unblockingId.set(userId);
    this.error.set('');
    try {
      await firstValueFrom(
        this.api.post<UnblockSharkResponse>(`/api/admin/bots/unblock-shark/${userId}`, {}),
      );
      this.toast.success(`O‘yinchi #${userId} uchun botlarga ruxsat berildi.`);
      await this.loadStats();
    } catch (err) {
      this.error.set(extractErrorMessage(err, 'Ruxsat berishda xatolik yuz berdi.'));
    } finally {
      this.unblockingId.set(null);
    }
  }
}
