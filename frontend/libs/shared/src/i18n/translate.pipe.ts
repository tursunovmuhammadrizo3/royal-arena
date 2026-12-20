import { Pipe, PipeTransform, inject } from '@angular/core';
import type { TranslationParams } from './i18n.types';
import { TranslateService } from './translate.service';

@Pipe({
  name: 't',
  standalone: true,
  pure: false,
})
export class TranslatePipe implements PipeTransform {
  private readonly i18n = inject(TranslateService);

  transform(key: string, params?: TranslationParams): string {
    this.i18n.lang();
    return this.i18n.t(key, params);
  }
}
