import { Pipe, PipeTransform } from '@angular/core';
import { formatSignedTon, formatTon } from './ton.utils';

export type TonPipeMode = 'plain' | 'signed' | 'unit' | 'signed-unit' | 'grouped';

@Pipe({
  name: 'ton',
  standalone: true,
})
export class TonPipe implements PipeTransform {
  transform(
    value: string | number | undefined | null,
    mode: TonPipeMode = 'plain',
    decimals = 2,
  ): string {
    switch (mode) {
      case 'signed':
        return formatSignedTon(value, decimals);
      case 'unit':
        return `${formatTon(value, decimals)} TON`;
      case 'signed-unit':
        return `${formatSignedTon(value, decimals)} TON`;
      case 'grouped':
        return formatTon(value, decimals, true);
      default:
        return formatTon(value, decimals);
    }
  }
}
