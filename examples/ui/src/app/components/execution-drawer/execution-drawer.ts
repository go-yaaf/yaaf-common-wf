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
import { MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { CheckboxModule } from 'primeng/checkbox';
import { TabsModule } from 'primeng/tabs';
import { TagModule } from 'primeng/tag';
import { TextareaModule } from 'primeng/textarea';
import { TooltipModule } from 'primeng/tooltip';

import {
  DebugPausedStep,
  DebugSnapshot,
  DebugStepRequest,
  StepInstance,
  WORKFLOW_STATUS,
  WorkflowDefinition,
  WorkflowInstance,
  WorkflowStatusCode,
  statusLabel,
  stepTypeLabel,
} from '../../models/workflow.models';

export interface DrawerJsonModalRequest {
  title: string;
  value: string;
  rootObjectOnly: boolean;
  onSave: (formatted: string) => void;
}

@Component({
  selector: 'app-execution-drawer',
  imports: [
    FormsModule,
    ButtonModule,
    CheckboxModule,
    TabsModule,
    TagModule,
    TextareaModule,
    TooltipModule,
  ],
  templateUrl: './execution-drawer.html',
  styleUrl: './execution-drawer.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ExecutionDrawerComponent {
  private readonly messageService = inject(MessageService);

  readonly workflow = input.required<WorkflowDefinition>();
  readonly runInputText = input.required<string>();
  readonly running = input.required<boolean>();
  readonly debugBusy = input.required<boolean>();
  readonly lastInstance = input<WorkflowInstance | null>(null);
  readonly debugSession = input<DebugSnapshot | null>(null);
  readonly breakpoints = input<string[]>([]);
  readonly selectedCanvasStepId = input<string | null>(null);
  readonly drawerHeight = input<number>(480);

  readonly runInputTextChange = output<string>();
  readonly closeDrawer = output<void>();
  readonly executeWorkflow = output<void>();
  readonly startDebug = output<void>();
  readonly stepDebug = output<DebugStepRequest>();
  readonly continueDebug = output<void>();
  readonly stopDebug = output<void>();
  readonly selectCanvasStep = output<string>();
  readonly openJsonModal = output<DrawerJsonModalRequest>();
  readonly resizeHeight = output<number>();
  readonly resizingChange = output<boolean>();
  readonly resetHeight = output<void>();

  protected readonly WORKFLOW_STATUS = WORKFLOW_STATUS;
  protected readonly statusLabel = statusLabel;
  protected readonly stepTypeLabel = stepTypeLabel;

  protected readonly leftMode = signal<'input' | 'steps'>('input');
  protected readonly selectedTraceKey = signal<'paused' | 'summary' | number>('paused');
  protected readonly activeTab = signal<string>('io');
  protected readonly resizing = signal<boolean>(false);

  // Live paused-step editor state
  protected readonly editedStepInput = signal<string>('{}');
  protected readonly inputDirty = signal<boolean>(false);
  protected readonly editedContext = signal<string>('{}');
  protected readonly contextDirty = signal<boolean>(false);
  protected readonly mockEnabled = signal<boolean>(false);
  protected readonly mockOutputText = signal<string>('{}');

  private lastPausedSignature = '';
  private lastWorkflowId = '';
  private lastInstanceSignature = '';
  private dragStartY = 0;
  private dragStartHeight = 0;

  protected readonly activeInstance = computed<WorkflowInstance | null>(
    () => this.debugSession()?.instance ?? this.lastInstance(),
  );

  protected readonly isPaused = computed<boolean>(
    () =>
      this.debugSession()?.status === WORKFLOW_STATUS.PAUSED &&
      Boolean(this.debugSession()?.pausedStep),
  );

  protected readonly isSessionActive = computed<boolean>(() => {
    const st = this.debugSession()?.status;
    return st === WORKFLOW_STATUS.PAUSED || st === WORKFLOW_STATUS.RUNNING;
  });

  protected readonly pausedStep = computed<DebugPausedStep | null>(() => {
    const dbg = this.debugSession();
    if (!dbg || dbg.status !== WORKFLOW_STATUS.PAUSED) return null;
    return dbg.pausedStep ?? null;
  });

  protected readonly inspectedHistoricalStep = computed<StepInstance | null>(() => {
    const key = this.selectedTraceKey();
    if (typeof key !== 'number') return null;
    const steps = this.activeInstance()?.steps ?? [];
    return steps[key] ?? null;
  });

  protected readonly inspectingPaused = computed<boolean>(
    () => this.selectedTraceKey() === 'paused' && Boolean(this.pausedStep()),
  );

  protected readonly inspectedSummary = computed<boolean>(
    () => this.selectedTraceKey() === 'summary' || (!this.pausedStep() && this.inspectedHistoricalStep() === null),
  );

  protected readonly currentMergedConfig = computed<unknown>(() => {
    const p = this.pausedStep();
    if (this.inspectingPaused() && p) {
      return p.mergedConfig ?? {};
    }
    const h = this.inspectedHistoricalStep();
    if (h) {
      return h.variables?.['mergedConfig'] ?? {};
    }
    return {};
  });

  protected readonly currentWorkflowConfig = computed<unknown>(() => {
    const p = this.pausedStep();
    if (this.inspectingPaused() && p) {
      return p.workflowConfig ?? {};
    }
    const h = this.inspectedHistoricalStep();
    if (h) {
      return h.variables?.['workflowConfig'] ?? {};
    }
    return {};
  });

  protected readonly currentStepConfig = computed<unknown>(() => {
    const p = this.pausedStep();
    if (this.inspectingPaused() && p) {
      return p.stepConfig ?? {};
    }
    const h = this.inspectedHistoricalStep();
    if (h) {
      return h.variables?.['stepConfig'] ?? {};
    }
    return {};
  });

  protected readonly currentResolvedPreview = computed<unknown>(() => {
    const p = this.pausedStep();
    if (this.inspectingPaused() && p) {
      return p.resolvedPreview ?? null;
    }
    const h = this.inspectedHistoricalStep();
    if (h) {
      return h.variables?.['resolvedPreview'] ?? null;
    }
    return null;
  });

  protected readonly unresolvedPlaceholders = computed<string[]>(() =>
    collectPlaceholders(this.currentResolvedPreview()),
  );

  protected readonly contextDiffTags = computed<{ key: string; kind: 'added' | 'changed' }[]>(() => {
    const h = this.inspectedHistoricalStep();
    if (!h) return [];
    const before = h.contextBefore ?? {};
    const after = h.context ?? {};
    const diffs: { key: string; kind: 'added' | 'changed' }[] = [];
    for (const [k, v] of Object.entries(after)) {
      if (!(k in before)) {
        diffs.push({ key: k, kind: 'added' });
      } else if (JSON.stringify(before[k]) !== JSON.stringify(v)) {
        diffs.push({ key: k, kind: 'changed' });
      }
    }
    return diffs;
  });

  constructor() {
    effect(() => {
      const wfId = this.workflow().id;
      const dbg = this.debugSession();
      const inst = this.activeInstance();

      untracked(() => {
        if (wfId !== this.lastWorkflowId) {
          this.lastWorkflowId = wfId;
          this.lastPausedSignature = '';
          this.lastInstanceSignature = '';
          if (!inst && !dbg) {
            this.leftMode.set('input');
            this.selectedTraceKey.set('summary');
          }
        }

        if (dbg?.status === WORKFLOW_STATUS.PAUSED && dbg.pausedStep) {
          const sig = `${dbg.sessionId}:${dbg.pausedStep.stepId}:${dbg.instance?.steps?.length ?? 0}`;
          if (sig !== this.lastPausedSignature) {
            this.lastPausedSignature = sig;
            this.leftMode.set('steps');
            this.selectedTraceKey.set('paused');
            this.resetPausedEditors(dbg.pausedStep);
          }
          return;
        }

        if (inst) {
          const instSig = `${inst.id}:${inst.status}:${inst.steps?.length ?? 0}`;
          if (instSig !== this.lastInstanceSignature) {
            this.lastInstanceSignature = instSig;
            this.leftMode.set('steps');
            if (inst.status === WORKFLOW_STATUS.FAILED && (inst.steps?.length ?? 0) > 0) {
              this.selectedTraceKey.set(inst.steps.length - 1);
            } else {
              this.selectedTraceKey.set('summary');
            }
          }
        }
      });
    });

    // When user clicks a step node on the canvas while inspecting trace, select its latest executed/paused row.
    effect(() => {
      const canvasStepId = this.selectedCanvasStepId();
      if (!canvasStepId) return;
      untracked(() => {
        const p = this.pausedStep();
        if (p && p.stepId === canvasStepId) {
          this.selectedTraceKey.set('paused');
          return;
        }
        const steps = this.activeInstance()?.steps ?? [];
        for (let i = steps.length - 1; i >= 0; i--) {
          if (steps[i].stepId === canvasStepId) {
            this.selectedTraceKey.set(i);
            return;
          }
        }
      });
    });
  }

  private resetPausedEditors(paused: DebugPausedStep): void {
    this.editedStepInput.set(this.formatJSON(paused.input ?? {}));
    this.inputDirty.set(false);
    this.editedContext.set(this.formatJSON(paused.context ?? {}));
    this.contextDirty.set(false);
    this.mockEnabled.set(false);
    this.mockOutputText.set(this.formatJSON(paused.input ?? {}));
  }

  protected onResizePointerDown(event: PointerEvent): void {
    if (event.button !== 0) return;
    event.preventDefault();
    const target = event.currentTarget as HTMLElement | null;
    target?.setPointerCapture(event.pointerId);
    this.dragStartY = event.clientY;
    this.dragStartHeight = this.drawerHeight();
    this.resizing.set(true);
    this.resizingChange.emit(true);
  }

  protected onResizePointerMove(event: PointerEvent): void {
    if (!this.resizing()) return;
    const next = Math.round(this.dragStartHeight + (this.dragStartY - event.clientY));
    this.resizeHeight.emit(next);
  }

  protected onResizePointerUp(event: PointerEvent): void {
    if (!this.resizing()) return;
    const target = event.currentTarget as HTMLElement | null;
    if (target?.hasPointerCapture(event.pointerId)) {
      target.releasePointerCapture(event.pointerId);
    }
    this.resizing.set(false);
    this.resizingChange.emit(false);
  }

  protected onResizeDoubleClick(): void {
    this.resetHeight.emit();
  }

  protected selectTraceItem(key: 'paused' | 'summary' | number, stepId?: string): void {
    this.selectedTraceKey.set(key);
    if (stepId) {
      this.selectCanvasStep.emit(stepId);
    }
  }

  protected onTabChange(val: string | number | undefined): void {
    if (val !== undefined && val !== null) {
      this.activeTab.set(String(val));
    }
  }

  protected resetEditedInput(): void {
    const p = this.pausedStep();
    if (!p) return;
    this.editedStepInput.set(this.formatJSON(p.input ?? {}));
    this.inputDirty.set(false);
  }

  protected resetEditedContext(): void {
    const p = this.pausedStep();
    if (!p) return;
    this.editedContext.set(this.formatJSON(p.context ?? {}));
    this.contextDirty.set(false);
  }

  protected onStepInputChanged(raw: string): void {
    this.editedStepInput.set(raw);
    this.inputDirty.set(true);
  }

  protected onContextChanged(raw: string): void {
    this.editedContext.set(raw);
    this.contextDirty.set(true);
  }

  protected onStepClick(): void {
    const req: DebugStepRequest = {};

    if (this.inputDirty()) {
      try {
        req.input = this.editedStepInput().trim() ? JSON.parse(this.editedStepInput()) : {};
      } catch {
        this.messageService.add({
          severity: 'error',
          summary: 'Invalid Step Input',
          detail: 'Edited step input is not valid JSON.',
          life: 3200,
        });
        this.activeTab.set('io');
        return;
      }
    }

    if (this.contextDirty()) {
      try {
        const parsedCtx = this.editedContext().trim() ? JSON.parse(this.editedContext()) : {};
        if (!parsedCtx || typeof parsedCtx !== 'object' || Array.isArray(parsedCtx)) {
          this.messageService.add({
            severity: 'error',
            summary: 'Invalid Context',
            detail: 'Global Context must be a JSON object.',
            life: 3200,
          });
          this.activeTab.set('ctx');
          return;
        }
        req.context = parsedCtx as Record<string, unknown>;
      } catch {
        this.messageService.add({
          severity: 'error',
          summary: 'Invalid Context',
          detail: 'Edited Global Context is not valid JSON.',
          life: 3200,
        });
        this.activeTab.set('ctx');
        return;
      }
    }

    if (this.mockEnabled()) {
      try {
        req.mockOutput = this.mockOutputText().trim() ? JSON.parse(this.mockOutputText()) : {};
        req.hasMock = true;
      } catch {
        this.messageService.add({
          severity: 'error',
          summary: 'Invalid Mock Output',
          detail: 'Mock step output is not valid JSON.',
          life: 3200,
        });
        this.activeTab.set('io');
        return;
      }
    }

    this.stepDebug.emit(req);
  }

  protected openRunInputModal(): void {
    this.openJsonModal.emit({
      title: 'Workflow Run Input JSON',
      value: this.runInputText(),
      rootObjectOnly: false,
      onSave: (formatted) => this.runInputTextChange.emit(formatted),
    });
  }

  protected openStepInputModal(): void {
    const p = this.pausedStep();
    if (!p) return;
    this.openJsonModal.emit({
      title: `Edit Step Input: ${p.stepId}`,
      value: this.editedStepInput(),
      rootObjectOnly: false,
      onSave: (formatted) => {
        this.editedStepInput.set(formatted);
        this.inputDirty.set(true);
      },
    });
  }

  protected openMockOutputModal(): void {
    const p = this.pausedStep();
    if (!p) return;
    this.openJsonModal.emit({
      title: `Mock Step Output: ${p.stepId}`,
      value: this.mockOutputText(),
      rootObjectOnly: false,
      onSave: (formatted) => this.mockOutputText.set(formatted),
    });
  }

  protected openContextModal(): void {
    this.openJsonModal.emit({
      title: 'Edit Live Global Context (ctx.XXX)',
      value: this.editedContext(),
      rootObjectOnly: true,
      onSave: (formatted) => {
        this.editedContext.set(formatted);
        this.contextDirty.set(true);
      },
    });
  }

  protected statusSeverity(
    status: WorkflowStatusCode,
  ): 'success' | 'danger' | 'info' | 'warn' | 'secondary' {
    switch (status) {
      case WORKFLOW_STATUS.COMPLETED:
        return 'success';
      case WORKFLOW_STATUS.FAILED:
        return 'danger';
      case WORKFLOW_STATUS.RUNNING:
        return 'info';
      case WORKFLOW_STATUS.PAUSED:
      case WORKFLOW_STATUS.CANCELED:
        return 'warn';
      default:
        return 'secondary';
    }
  }

  protected formatJSON(val: unknown): string {
    if (val === undefined || val === null) return '';
    try {
      return JSON.stringify(val, null, 2);
    } catch {
      return String(val);
    }
  }
}

function collectPlaceholders(val: unknown): string[] {
  const found = new Set<string>();
  const re = /\{\{\s*([^{}\s]+)\s*\}\}/g;
  const walk = (node: unknown): void => {
    if (typeof node === 'string') {
      let m: RegExpExecArray | null;
      re.lastIndex = 0;
      while ((m = re.exec(node)) !== null) {
        found.add(m[0]);
      }
      return;
    }
    if (Array.isArray(node)) {
      for (const item of node) walk(item);
      return;
    }
    if (node && typeof node === 'object') {
      for (const v of Object.values(node as Record<string, unknown>)) walk(v);
    }
  };
  walk(val);
  return Array.from(found);
}
