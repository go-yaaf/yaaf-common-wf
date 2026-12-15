import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ButtonModule } from 'primeng/button';
import { DataViewModule } from 'primeng/dataview';
import { DialogModule } from 'primeng/dialog';
import { InputTextModule } from 'primeng/inputtext';
import { SelectModule } from 'primeng/select';
import { SelectButtonModule } from 'primeng/selectbutton';
import { TagModule } from 'primeng/tag';

import { WORKFLOW_TEMPLATES, WorkflowTemplate } from '../../data/workflow-templates';
import { STEP_TYPE, TRIGGER_TYPE } from '../../models/workflow.models';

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
  readonly visible = input<boolean>(false);

  readonly visibleChange = output<boolean>();
  readonly selectTemplate = output<WorkflowTemplate>();

  protected readonly templates = WORKFLOW_TEMPLATES;
  protected readonly searchQuery = signal<string>('');
  protected readonly selectedCategory = signal<string>('ALL');
  protected readonly layout = signal<'grid' | 'list'>('grid');

  protected readonly layoutOptions = [
    { label: 'Grid', value: 'grid' as const },
    { label: 'List', value: 'list' as const },
  ];

  protected readonly categoryOptions = computed(() => {
    const categories = Array.from(new Set(this.templates.map((t) => t.category)));
    return [
      { label: 'All Categories', value: 'ALL' },
      ...categories.map((c) => ({ label: c, value: c })),
    ];
  });

  protected readonly filteredTemplates = computed<WorkflowTemplate[]>(() => {
    const cat = this.selectedCategory();
    const q = this.searchQuery().trim().toLowerCase();

    return this.templates.filter((tpl) => {
      if (cat !== 'ALL' && tpl.category !== cat) {
        return false;
      }
      if (!q) {
        return true;
      }
      const haystack = [
        tpl.name,
        tpl.category,
        tpl.summary,
        ...tpl.integrations,
        ...(tpl.definition.config ?? []).map((c) => c.key),
      ]
        .join(' ')
        .toLowerCase();
      return haystack.includes(q);
    });
  });

  protected triggerLabel(tpl: WorkflowTemplate): string {
    const init = tpl.definition.steps.find((s) => s.type === STEP_TYPE.INITIAL);
    switch (init?.trigger) {
      case TRIGGER_TYPE.ENTITY_CHANGE:
        return 'On Change';
      case TRIGGER_TYPE.TIME:
        return 'Scheduled';
      case TRIGGER_TYPE.MANUAL:
      default:
        return 'Manual';
    }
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
