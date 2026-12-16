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
import { DialogModule } from 'primeng/dialog';
import { InputTextModule } from 'primeng/inputtext';
import { TableModule } from 'primeng/table';
import { TagModule } from 'primeng/tag';

import { STEP_TYPE, TRIGGER_TYPE, WorkflowDefinition } from '../../models/workflow.models';
import { WorkflowApiService } from '../../services/workflow-api.service';

@Component({
  selector: 'app-open-workflow-dialog',
  imports: [
    FormsModule,
    DialogModule,
    TableModule,
    ButtonModule,
    InputTextModule,
    TagModule,
  ],
  templateUrl: './open-workflow-dialog.html',
  styleUrl: './open-workflow-dialog.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OpenWorkflowDialogComponent {
  private readonly api = inject(WorkflowApiService);

  readonly visible = input<boolean>(false);
  readonly activeWorkflowId = input<string>('');

  readonly visibleChange = output<boolean>();
  readonly selectWorkflow = output<WorkflowDefinition>();

  protected readonly workflows = signal<WorkflowDefinition[]>([]);
  protected readonly loading = signal<boolean>(false);
  protected readonly errorMsg = signal<string>('');
  protected readonly searchQuery = signal<string>('');

  protected readonly filteredWorkflows = computed<WorkflowDefinition[]>(() => {
    const q = this.searchQuery().trim().toLowerCase();
    const list = this.workflows();
    if (!q) {
      return list;
    }
    return list.filter((wf) => {
      const hay = `${wf.name ?? ''} ${wf.id ?? ''} ${wf.description ?? ''}`.toLowerCase();
      return hay.includes(q);
    });
  });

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
    this.api.listWorkflows().subscribe({
      next: (list) => {
        this.workflows.set(list ?? []);
        this.loading.set(false);
      },
      error: (err) => {
        this.loading.set(false);
        this.errorMsg.set(err?.error?.error ?? err.message ?? 'Failed to load workflows');
      },
    });
  }

  protected triggerLabel(wf: WorkflowDefinition): string {
    const init = (wf.steps ?? []).find((s) => s.type === STEP_TYPE.INITIAL);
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

  protected formatTimestamp(ts?: number): string {
    if (!ts || ts <= 0) return '—';
    try {
      return new Date(ts).toLocaleString();
    } catch {
      return '—';
    }
  }

  protected onOpen(wf: WorkflowDefinition, event?: Event): void {
    event?.stopPropagation();
    this.selectWorkflow.emit(wf);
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
