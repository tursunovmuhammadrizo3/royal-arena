import { CommonModule } from '@angular/common';
import { Component, input, output } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { BottomSheetComponent, TranslatePipe } from '@shared';
import { formatNanoTon, formatTon } from '../../core/money';
import { shortHash } from '../../core/social.utils';
import { HAND_RANK_GUIDE, SLIDER_STEPS } from './poker-table.utils';

@Component({
  selector: 'app-poker-sheets',
  standalone: true,
  imports: [CommonModule, FormsModule, RouterLink, BottomSheetComponent, TranslatePipe],
  templateUrl: './poker-sheets.component.html',
  styleUrl: './poker-sheets.component.scss',
})
export class PokerSheetsComponent {
  readonly sliderSteps = SLIDER_STEPS;
  readonly handRankGuide = HAND_RANK_GUIDE;

  readonly isFreeTable = input<boolean>(false);
  readonly tableName = input.required<string>();
  readonly maxSeats = input.required<number>();
  readonly walletBalanceRaw = input.required<string>();
  readonly minBuyInRaw = input.required<string>();
  readonly maxBuyInRaw = input.required<string>();
  readonly heroStackRaw = input<string>('0');
  readonly heroSittingOut = input<boolean>(false);
  readonly heroInActiveHand = input<boolean>(false);
  readonly isHeroSeated = input<boolean>(false);

  readonly menuOpen = input<boolean>(false);
  readonly buyInOpen = input<boolean>(false);
  readonly rebuyOpen = input<boolean>(false);
  readonly cashOutOpen = input<boolean>(false);
  readonly fairPlayOpen = input<boolean>(false);
  readonly helpOpen = input<boolean>(false);

  readonly buyInSeatIndex = input<number>(0);
  readonly buyInAmountNano = input<bigint>(0n);
  readonly buyInFormattedByUnit = input<string>('0.00 TON');
  readonly buyInSliderValue = input<number>(0);
  readonly buyInAutoTopUp = input<boolean>(false);
  readonly canAffordMinBuyIn = input<boolean>(false);
  readonly submittingSit = input<boolean>(false);

  readonly rebuyAmountNano = input<bigint>(0n);
  readonly rebuySliderValue = input<number>(0);
  readonly rebuyMinAllowedNano = input<bigint>(0n);
  readonly rebuyMaxAllowedNano = input<bigint>(0n);
  readonly heroStackNano = input<bigint>(0n);
  readonly isRebuyMaxZero = input<boolean>(true);
  readonly canSubmitRebuy = input<boolean>(false);
  readonly submittingRebuy = input<boolean>(false);

  readonly submittingStand = input<boolean>(false);

  readonly activeRngHash = input<string>('');
  readonly activeRngSeed = input<string>('');
  readonly latestSeedHand = input<number>(0);

  readonly menuClosed = output<void>();
  readonly buyInClosed = output<void>();
  readonly rebuyClosed = output<void>();
  readonly cashOutClosed = output<void>();
  readonly fairPlayClosed = output<void>();
  readonly helpClosed = output<void>();

  readonly toggleSitOutClick = output<void>();
  readonly openRebuyClick = output<void>();
  readonly openCashOutClick = output<void>();
  readonly openFairPlayClick = output<void>();
  readonly openHelpClick = output<void>();
  readonly goLobbyClick = output<void>();

  readonly buyInSliderChange = output<number>();
  readonly buyInPresetClick = output<'min' | 'mid' | 'max'>();
  readonly buyInAutoTopUpChange = output<boolean>();
  readonly confirmSitClick = output<void>();

  readonly rebuySliderChange = output<number>();
  readonly confirmRebuyClick = output<void>();

  readonly confirmCashOutClick = output<void>();
  readonly copyClick = output<{ value: string; label: string }>();

  formatTonValue(raw: string | undefined | null): string {
    return formatTon(raw);
  }

  formatNanoTonValue(value: bigint): string {
    return formatNanoTon(value);
  }

  formatChipsValue(raw: string | undefined | null): string {
    return formatTon(raw, 0);
  }

  formatChipsNano(value: bigint): string {
    return formatNanoTon(value, 0);
  }

  formatHashPreview(value: string): string {
    return shortHash(value, 12, 10);
  }
}
