import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ButtonModule } from 'primeng/button';
import { DataViewModule } from 'primeng/dataview';
import { DialogModule } from 'primeng/dialog';
import { InputTextModule } from 'primeng/inputtext';
import { SelectModule } from 'primeng/select';
import { SelectButtonModule } from 'primeng/selectbutton';
import { TagModule } from 'primeng/tag';

import {
  STEP_TYPE,
  TEMPLATE_CATEGORIES,
  TRIGGER_TYPE,
  WorkflowTemplate,
} from '../../models/workflow.models';
import { WorkflowApiService } from '../../services/workflow-api.service';

@Component({
  selector: 'app-template-gallery-dialog',
  imports: [
    FormsModule,
    DialogModule,
    DataViewModule,
    ButtonModule,
    InputTextModule,
    SelectModule,
    SelectButtonModule,
    TagModule,
  ],
  templateUrl: './template-gallery-dialog.html',
  styleUrl: './template-gallery-dialog.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TemplateGalleryDialogComponent {
  private readonly api = inject(WorkflowApiService);

  readonly visible = input<boolean>(false);

  readonly visibleChange = output<boolean>();
  readonly selectTemplate = output<WorkflowTemplate>();

  protected readonly templates = signal<WorkflowTemplate[]>([]);
  protected readonly loading = signal<boolean>(false);
  protected readonly errorMsg = signal<string>('');
  protected readonly searchQuery = signal<string>('');
  protected readonly selectedCategory = signal<string>('ALL');
  protected readonly layout = signal<'grid' | 'list'>('grid');
  protected readonly missingImages = signal<Record<string, boolean>>({});

  protected readonly layoutOptions = [
    { label: 'Grid', value: 'grid' as const },
    { label: 'List', value: 'list' as const },
  ];

  protected readonly categoryOptions = [
    { label: 'All Categories', value: 'ALL' },
    ...TEMPLATE_CATEGORIES.map((c) => ({ label: c, value: c })),
  ];

  constructor() {
    effect(() => {
      const isOpen = this.visible();
      if (isOpen) {
        untracked(() => this.refresh());
      }
    });
  }

  protected refresh(): void {
    this.loading.set(true);
    this.errorMsg.set('');
    this.missingImages.set({});
    this.api.listTemplates().subscribe({
      next: (list) => {
        this.templates.set(list ?? []);
        this.loading.set(false);
      },
      error: (err) => {
        this.loading.set(false);
        this.errorMsg.set(err?.error?.error ?? err.message ?? 'Failed to load workflow templates');
      },
    });
  }

  protected readonly filteredTemplates = computed<WorkflowTemplate[]>(() => {
    const cat = this.selectedCategory();
    const q = this.searchQuery().trim().toLowerCase();

    return this.templates().filter((tpl) => {
      if (cat !== 'ALL' && tpl.category !== cat) {
        return false;
      }
      if (!q) {
        return true;
      }
      const haystack = [
        tpl.name,
        tpl.category,
        tpl.description ?? '',
        tpl.vendor ?? '',
        ...(tpl.config ?? []).map((c) => c.key),
      ]
        .join(' ')
        .toLowerCase();
      return haystack.includes(q);
    });
  });

  protected categorySeverity(
    category?: string,
  ): 'success' | 'info' | 'warn' | 'danger' | 'secondary' {
    switch (category) {
      case 'Event':
        return 'info';
      case 'Alert':
        return 'danger';
      case 'Insight':
        return 'warn';
      case 'Action':
        return 'success';
      default:
        return 'secondary';
    }
  }

  protected triggerLabel(tpl: WorkflowTemplate): string {
    const init = (tpl.steps ?? []).find((s) => s.type === STEP_TYPE.INITIAL);
    switch (init?.trigger) {
      case TRIGGER_TYPE.ENTITY_CHANGE:
        return 'Change';
      case TRIGGER_TYPE.TIME:
        return 'Time';
      case TRIGGER_TYPE.MANUAL:
      default:
        return 'Manual';
    }
  }

  protected templateImageUrl(id: string): string {
    return this.api.getTemplateImageUrl(id);
  }

  protected hasImageError(id: string): boolean {
    return Boolean(this.missingImages()[id]);
  }

  protected markImageMissing(id: string): void {
    this.missingImages.update((cur) => (cur[id] ? cur : { ...cur, [id]: true }));
  }

  protected onUseTemplate(tpl: WorkflowTemplate): void {
    this.selectTemplate.emit(tpl);
    this.visibleChange.emit(false);
  }

  protected onDialogVisibleChange(vis: boolean): void {
    if (!vis) {
      this.visibleChange.emit(false);
    }
  }

  protected onClose(): void {
    this.visibleChange.emit(false);
  }
}
