import { Component, computed, input } from '@angular/core';

@Component({
  selector: 'tr[appAdminSkeletonRow]',
  standalone: true,
  template: `
    @for (width of resolvedWidths(); track $index) {
      <td>
        <div class="admin-skeleton h-4" [style.width]="width"></div>
      </td>
    }
  `,
})
export class AdminSkeletonRowComponent {
  readonly columns = input<number>(6);
  readonly widths = input<readonly string[]>([]);

  readonly resolvedWidths = computed(() => {
    const custom = this.widths();
    if (custom.length > 0) {
      return custom;
    }
    return Array.from({ length: Math.max(1, this.columns()) }, (_, idx) =>
      idx === 0 ? '40px' : idx % 2 === 1 ? '72%' : '56%',
    );
  });
}
