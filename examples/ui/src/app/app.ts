import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  OnInit,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import {
  FCanvasComponent,
  FCreateConnectionEvent,
  FCreateNodeEvent,
  FFlowModule,
  FSelectionChangeEvent,
  IPoint,
  PointExtensions,
} from '@foblex/flow';
import { MenuItem, MessageService } from 'primeng/api';
import { ButtonModule } from 'primeng/button';
import { CheckboxModule } from 'primeng/checkbox';
import { DividerModule } from 'primeng/divider';
import { DrawerModule } from 'primeng/drawer';
import { InputNumberModule } from 'primeng/inputnumber';
import { InputTextModule } from 'primeng/inputtext';
import { MenuModule } from 'primeng/menu';
import { MessageModule } from 'primeng/message';
import { PasswordModule } from 'primeng/password';
import { SelectModule } from 'primeng/select';
import { SelectButtonModule } from 'primeng/selectbutton';
import { TagModule } from 'primeng/tag';
import { TextareaModule } from 'primeng/textarea';
import { ToastModule } from 'primeng/toast';
import { TooltipModule } from 'primeng/tooltip';

import {
  AiTaskConfig,
  CacheTaskConfig,
  DbTaskConfig,
  DebugSnapshot,
  DebugStepRequest,
  HttpTaskConfig,
  HttpVerb,
  JoinMode,
  MessagingTaskConfig,
  NodePosition,
  PaletteItem,
  STEP_TYPE,
  SmtpTaskConfig,
  StepDefinition,
  StepTypeCode,
  StringTuple,
  TRIGGER_TYPE,
  Transition,
  TriggerTypeCode,
  WORKFLOW_STATUS,
  WorkflowDefinition,
  WorkflowInstance,
  WorkflowStatusCode,
  WorkflowTemplate,
  statusLabel,
  stepTypeLabel,
  triggerTypeLabel,
} from './models/workflow.models';
import {
  DrawerJsonModalRequest,
  ExecutionDrawerComponent,
} from './components/execution-drawer/execution-drawer';
import { JsonEditorDialogComponent } from './components/json-editor-dialog/json-editor-dialog';
import { OpenWorkflowDialogComponent } from './components/open-workflow-dialog/open-workflow-dialog';
import {
  TaskConfigEditorComponent,
  TaskConfigJsonModalRequest,
} from './components/task-config-editor/task-config-editor';
import { TemplateGalleryDialogComponent } from './components/template-gallery-dialog/template-gallery-dialog';
import { WorkflowApiService } from './services/workflow-api.service';

export interface DesignerNode {
  step: StepDefinition;
  position: NodePosition;
}

export interface DesignerEdge {
  id: string;
  transition: Transition;
  index: number;
}

@Component({
  selector: 'app-root',
  imports: [
    FFlowModule,
    FormsModule,
    ButtonModule,
    CheckboxModule,
    DividerModule,
    DrawerModule,
    InputNumberModule,
    InputTextModule,
    MenuModule,
    MessageModule,
    PasswordModule,
    SelectModule,
    SelectButtonModule,
    TagModule,
    TextareaModule,
    ToastModule,
    TooltipModule,
    ExecutionDrawerComponent,
    JsonEditorDialogComponent,
    OpenWorkflowDialogComponent,
    TaskConfigEditorComponent,
    TemplateGalleryDialogComponent,
  ],
  templateUrl: './app.html',
  styleUrl: './app.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '(window:resize)': 'onWindowResize()',
    '(window:pointerup)': 'onGlobalPointerEnd()',
    '(window:pointercancel)': 'onGlobalPointerEnd()',
  },
})
export class App implements OnInit {
  private static readonly TASK_ORDER: readonly string[] = [
    'http.request',
    'smtp.send',
    'mq.publish',
    'db.query',
    'cache.op',
    'ai.prompt',
    'json.map',
    'template.render',
  ];

  private readonly api = inject(WorkflowApiService);
  private readonly messageService = inject(MessageService);
  protected readonly canvas = viewChild(FCanvasComponent);
  protected readonly importFileInput = viewChild<ElementRef<HTMLInputElement>>('importFileInput');

  protected readonly STEP_TYPE = STEP_TYPE;
  protected readonly TRIGGER_TYPE = TRIGGER_TYPE;
  protected readonly WORKFLOW_STATUS = WORKFLOW_STATUS;
  protected readonly stepTypeLabel = stepTypeLabel;
  protected readonly triggerTypeLabel = triggerTypeLabel;
  protected readonly statusLabel = statusLabel;

  // Catalog & workflow list
  protected readonly workflows = signal<WorkflowDefinition[]>([]);
  protected readonly availableTasks = signal<string[]>([]);
  protected readonly paletteItems = computed<PaletteItem[]>(() => {
    const lifecycle: PaletteItem[] = [
      {
        label: 'Start',
        type: STEP_TYPE.INITIAL,
        trigger: TRIGGER_TYPE.MANUAL,
        category: 'lifecycle',
        badge: 'START',
      },
      {
        label: 'Change',
        type: STEP_TYPE.INITIAL,
        trigger: TRIGGER_TYPE.ENTITY_CHANGE,
        category: 'lifecycle',
        badge: 'START',
      },
      {
        label: 'Time',
        type: STEP_TYPE.INITIAL,
        trigger: TRIGGER_TYPE.TIME,
        category: 'lifecycle',
        badge: 'START',
      },
      { label: 'End', type: STEP_TYPE.FINAL, category: 'lifecycle', badge: 'END' },
    ];
    const controls: PaletteItem[] = [
      { label: 'Fork', type: STEP_TYPE.FORK, category: 'control', badge: 'FORK' },
      { label: 'Join', type: STEP_TYPE.JOIN, category: 'control', badge: 'JOIN' },
    ];
    const taskItems: PaletteItem[] = this.sortTaskNames(
      this.availableTasks().filter((name) => !name.startsWith('demo.') && !name.startsWith('notify.')),
    ).map((name) => ({
      label: this.taskDisplayLabel(name),
      type: STEP_TYPE.TASK,
      task: name,
      category: 'builtin',
      badge: 'TASK',
    }));
    return [...lifecycle, ...controls, ...taskItems];
  });

  protected readonly lifecyclePalette = computed(() =>
    this.paletteItems().filter((p) => p.category === 'lifecycle'),
  );

  protected readonly controlPalette = computed(() =>
    this.paletteItems().filter((p) => p.category === 'control'),
  );
  protected readonly builtinPalette = computed(() =>
    this.paletteItems().filter((p) => p.category === 'builtin'),
  );

  // Component dock expanded/minimized state (minimized icon rail by default, Call-Center style)
  protected readonly paletteExpanded = signal<boolean>(false);
  protected readonly paletteDragging = signal<boolean>(false);

  // Active workflow state
  protected readonly workflow = signal<WorkflowDefinition>(this.createBlankWorkflow());
  protected readonly isNewWorkflow = signal<boolean>(true);
  protected readonly positions = signal<Record<string, NodePosition>>({});

  protected readonly nodes = computed<DesignerNode[]>(() => {
    const wf = this.workflow();
    const pos = this.positions();
    return wf.steps.map((step, idx) => ({
      step,
      position: pos[step.id] ?? { x: 400, y: 90 + idx * 144 },
    }));
  });

  protected readonly edges = computed<DesignerEdge[]>(() => {
    const transitions = this.workflow().transitions ?? [];
    return transitions.map((transition, index) => ({
      id: `edge-${index}-${transition.from}-${transition.to}`,
      transition,
      index,
    }));
  });

  // Selection state
  protected readonly selectedStepId = signal<string | null>(null);
  protected readonly selectedEdgeIndex = signal<number | null>(null);

  protected readonly selectedStep = computed<StepDefinition | null>(() => {
    const id = this.selectedStepId();
    if (!id) return null;
    return this.workflow().steps.find((s) => s.id === id) ?? null;
  });

  protected readonly selectedEdge = computed<DesignerEdge | null>(() => {
    const idx = this.selectedEdgeIndex();
    if (idx === null) return null;
    return this.edges()[idx] ?? null;
  });

  // Workflow config tuples, workflow context & inspector JSON strings
  protected readonly wfConfigRows = signal<StringTuple[]>([]);
  protected readonly wfContextText = signal<string>('{}');
  protected readonly stepConfigText = signal<string>('{}');
  protected readonly stepSetContextText = signal<string>('{}');
  protected readonly httpHeaderRows = signal<{ key: string; value: string }[]>([]);
  protected readonly httpVerbs: HttpVerb[] = ['GET', 'POST', 'PUT', 'DELETE'];
  protected readonly httpVerbOptions = this.httpVerbs.map((v) => ({ label: v, value: v }));
  protected readonly smtpToText = signal<string>('');
  protected readonly smtpCcText = signal<string>('');
  protected readonly smtpBccText = signal<string>('');
  protected readonly smtpContentTypes: string[] = ['text/plain', 'text/html'];

  // PrimeNG Select / SelectButton options
  protected readonly triggerOptions = [
    { label: 'Start (Manual)', value: TRIGGER_TYPE.MANUAL },
    { label: 'Change (Entity)', value: TRIGGER_TYPE.ENTITY_CHANGE },
    { label: 'Time (Schedule)', value: TRIGGER_TYPE.TIME },
  ];
  protected readonly scheduleModeOptions = [
    { label: 'Cron', value: 'cron' },
    { label: 'Interval', value: 'interval' },
  ];
  protected readonly joinModeOptions = [
    { label: 'ALL (Wait All)', value: 'ALL' },
    { label: 'ANY (First Ready)', value: 'ANY' },
  ];
  protected readonly taskSelectOptions = computed(() => {
    const currentTask = this.selectedStep()?.task;
    const filtered = this.availableTasks().filter(
      (name) => !name.startsWith('demo.') && (!name.startsWith('notify.') || name === currentTask),
    );
    return this.sortTaskNames(filtered).map((t) => ({
      label: this.taskDisplayLabel(t),
      value: t,
    }));
  });
  protected readonly startStepOptions = computed(() =>
    this.workflow().steps.map((s) => ({ label: s.name || s.id, value: s.id })),
  );

  // Open workflow dialog, template gallery dialog & New dropdown menu state
  protected readonly openDialogVisible = signal<boolean>(false);
  protected readonly templateDialogVisible = signal<boolean>(false);
  protected readonly newMenuItems: MenuItem[] = [
    {
      label: 'Blank Workflow',
      icon: 'pi pi-file',
      command: () => this.newWorkflow(),
    },
    {
      label: 'From a Template',
      icon: 'pi pi-th-large',
      command: () => this.openTemplateGallery(),
    },
    {
      label: 'Import...',
      icon: 'pi pi-upload',
      command: () => this.triggerImportWorkflow(),
    },
  ];

  // Advanced JSON editor dialog state
  protected readonly jsonDialogVisible = signal<boolean>(false);
  protected readonly jsonDialogTitle = signal<string>('JSON Editor');
  protected readonly jsonDialogValue = signal<string>('{}');
  protected readonly jsonDialogRootObjectOnly = signal<boolean>(false);
  protected readonly jsonDialogAllowUnquoted = signal<boolean>(false);
  private jsonDialogSaveHandler: ((formatted: string) => void) | null = null;

  // Run & Debug drawer state
  protected readonly runDrawerOpen = signal<boolean>(false);
  protected readonly drawerHeight = signal<number>(this.computeDefaultDrawerHeight());
  protected readonly isResizingDrawer = signal<boolean>(false);
  protected readonly runInputText = signal<string>('{"orderId":"ORD-101","amount":149.99}');
  protected readonly running = signal<boolean>(false);
  protected readonly lastInstance = signal<WorkflowInstance | null>(null);
  protected readonly breakpoints = signal<string[]>([]);
  protected readonly debugSession = signal<DebugSnapshot | null>(null);
  protected readonly debugBusy = signal<boolean>(false);

  protected readonly isDebugging = computed<boolean>(() => {
    const st = this.debugSession()?.status;
    return st === WORKFLOW_STATUS.PAUSED || st === WORKFLOW_STATUS.RUNNING;
  });

  protected readonly stepStatusMap = computed<Record<string, WorkflowStatusCode>>(() => {
    const dbg = this.debugSession();
    const inst = dbg?.instance ?? this.lastInstance();
    const m: Record<string, WorkflowStatusCode> = {};
    if (inst) {
      for (const s of inst.steps ?? []) {
        m[s.stepId] = s.status;
      }
    }
    if (dbg?.status === WORKFLOW_STATUS.PAUSED && dbg.pausedStep?.stepId) {
      m[dbg.pausedStep.stepId] = WORKFLOW_STATUS.PAUSED;
    }
    return m;
  });

  ngOnInit(): void {
    this.loadCatalogAndWorkflows();
  }

  private loadCatalogAndWorkflows(): void {
    this.api.getCatalog().subscribe({
      next: (cat) => this.availableTasks.set(cat.tasks ?? []),
      error: () =>
        this.showToast(
          'err',
          'Could not connect to workflow server at http://localhost:8080 — start it with: go run ./examples/server',
        ),
    });

    this.api.listWorkflows().subscribe({
      next: (list) => {
        this.workflows.set(list);
        if (list.length > 0) {
          const preferred = list.find((w) => w.id === 'sample-order') ?? list[0];
          this.loadWorkflowIntoCanvas(preferred, false);
        }
      },
      error: () => {
        // Already surfaced via catalog toast
      },
    });
  }

  protected openWorkflowModal(): void {
    this.openDialogVisible.set(true);
  }

  protected onOpenWorkflowSelected(wf: WorkflowDefinition): void {
    this.workflows.update((list) => {
      const idx = list.findIndex((item) => item.id === wf.id);
      if (idx >= 0) {
        return list.map((item, i) => (i === idx ? wf : item));
      }
      return [...list, wf];
    });
    this.loadWorkflowIntoCanvas(wf, false);
  }

  protected newWorkflow(): void {
    const blank = this.createBlankWorkflow();
    this.loadWorkflowIntoCanvas(blank, true);
    this.showToast('info', 'Created new draft workflow. Drag steps from the left palette.');
  }

  protected openTemplateGallery(): void {
    this.templateDialogVisible.set(true);
  }

  protected triggerImportWorkflow(): void {
    const input = this.importFileInput()?.nativeElement;
    if (!input) return;
    input.value = '';
    input.click();
  }

  protected async onImportFileSelected(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement | null;
    const file = input?.files?.[0];
    if (!file) return;

    try {
      const text = await file.text();
      const parsedUnknown: unknown = JSON.parse(text);
      if (!parsedUnknown || typeof parsedUnknown !== 'object' || Array.isArray(parsedUnknown)) {
        throw new Error('JSON root must be a workflow definition object.');
      }

      const rawRoot = parsedUnknown as Record<string, unknown>;
      const rawDef =
        rawRoot['entity'] &&
        typeof rawRoot['entity'] === 'object' &&
        !Array.isArray(rawRoot['entity']) &&
        !Array.isArray(rawRoot['steps'])
          ? (rawRoot['entity'] as Record<string, unknown>)
          : rawRoot;

      if (!Array.isArray(rawDef['steps'])) {
        throw new Error('Missing or invalid "steps" array in workflow JSON.');
      }

      const steps = rawDef['steps'] as StepDefinition[];
      for (let i = 0; i < steps.length; i++) {
        const s = steps[i] as unknown as Record<string, unknown> | null;
        if (!s || typeof s !== 'object' || typeof s['id'] !== 'string' || !s['id'].trim() || typeof s['type'] !== 'number') {
          throw new Error(`Invalid step at index ${i}: expected string "id" and numeric "type".`);
        }
      }

      const baseFileName = file.name.replace(/\.json$/i, '').trim();
      const sanitizedBase = baseFileName.replace(/[^a-z0-9_-]+/gi, '-').replace(/^-+|-+$/g, '');
      const rawId = typeof rawDef['id'] === 'string' && rawDef['id'].trim() ? rawDef['id'].trim() : '';
      const id = rawId || sanitizedBase || `wf-${Date.now().toString(36)}`;
      const name =
        typeof rawDef['name'] === 'string' && rawDef['name'].trim()
          ? rawDef['name'].trim()
          : baseFileName || id;
      const initStep = steps.find((s) => s.type === STEP_TYPE.INITIAL);
      const startStepId =
        typeof rawDef['startStepId'] === 'string' && rawDef['startStepId'].trim()
          ? rawDef['startStepId'].trim()
          : initStep?.id ?? steps[0]?.id ?? '';

      const rawConfig = rawDef['config'];
      let config: StringTuple[] = [];
      if (Array.isArray(rawConfig)) {
        config = rawConfig
          .filter(
            (item): item is Record<string, unknown> =>
              Boolean(item && typeof item === 'object' && typeof (item as Record<string, unknown>)['key'] === 'string'),
          )
          .map((item) => ({
            key: String(item['key']),
            value: item['value'] === undefined || item['value'] === null ? '' : String(item['value']),
          }));
      } else if (rawConfig && typeof rawConfig === 'object' && !Array.isArray(rawConfig)) {
        config = Object.entries(rawConfig as Record<string, unknown>).map(([key, value]) => ({
          key,
          value: value === undefined || value === null ? '' : String(value),
        }));
      }

      const rawContext = rawDef['context'];
      const context =
        rawContext && typeof rawContext === 'object' && !Array.isArray(rawContext)
          ? (rawContext as Record<string, unknown>)
          : {};

      const transitions = Array.isArray(rawDef['transitions'])
        ? (rawDef['transitions'] as Transition[])
        : [];

      const props =
        rawDef['props'] && typeof rawDef['props'] === 'object' && !Array.isArray(rawDef['props'])
          ? (rawDef['props'] as Record<string, unknown>)
          : {};

      const imported: WorkflowDefinition = {
        id,
        name,
        version: typeof rawDef['version'] === 'string' && rawDef['version'].trim() ? rawDef['version'].trim() : '1.0',
        description: typeof rawDef['description'] === 'string' ? rawDef['description'] : '',
        startStepId,
        config,
        context,
        steps,
        transitions,
        props,
      };

      this.loadWorkflowIntoCanvas(imported, true);

      const sampleInput = initStep?.config?.['sampleInput'];
      if (typeof sampleInput === 'string' && sampleInput.trim() && sampleInput.trim() !== '{}') {
        try {
          JSON.parse(sampleInput);
          this.runInputText.set(sampleInput);
        } catch {
          // Keep default run input if sampleInput is not valid JSON
        }
      }

      this.showToast('ok', `Imported workflow "${imported.name}" from ${file.name}.`);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Could not parse workflow JSON file.';
      this.showToast('err', `Import failed: ${msg}`);
    } finally {
      input.value = '';
    }
  }

  protected onSelectTemplate(tpl: WorkflowTemplate): void {
    const draft: WorkflowDefinition = {
      id: `${tpl.id.replace(/^tpl-/, '')}-${Date.now().toString(36).slice(-4)}`,
      name: tpl.name,
      version: '1.0',
      description: tpl.description ?? '',
      startStepId: tpl.startStepId,
      config: structuredClone(tpl.config ?? []),
      context: structuredClone(tpl.context ?? {}),
      steps: structuredClone(tpl.steps ?? []),
      transitions: structuredClone(tpl.transitions ?? []),
      props: tpl.props ? structuredClone(tpl.props) : undefined,
    };
    this.loadWorkflowIntoCanvas(draft, true);
    if (tpl.sampleInput) {
      this.runInputText.set(tpl.sampleInput);
    }
    this.showToast('info', `Loaded template "${tpl.name}". Configure its variables in Workflow Settings.`);
  }

  private loadWorkflowIntoCanvas(def: WorkflowDefinition, isNew: boolean): void {
    const copy: WorkflowDefinition = structuredClone(def);
    copy.version = copy.version?.trim() || '1.0';
    copy.steps = copy.steps ?? [];
    copy.transitions = copy.transitions ?? [];

    const savedLayout = (copy.props?.['layout'] as Record<string, NodePosition> | undefined) ?? {};
    const autoLayout = this.computeAutoLayout(copy);
    const mergedPositions: Record<string, NodePosition> = {};
    for (const s of copy.steps) {
      mergedPositions[s.id] = savedLayout[s.id] ?? autoLayout[s.id] ?? { x: 400, y: 100 };
    }

    const prevSession = this.debugSession();
    if (prevSession && (prevSession.status === WORKFLOW_STATUS.PAUSED || prevSession.status === WORKFLOW_STATUS.RUNNING)) {
      this.api.stopDebug(prevSession.sessionId).subscribe({ error: () => undefined });
    }

    this.workflow.set(copy);
    this.positions.set(mergedPositions);
    this.isNewWorkflow.set(isNew);
    this.selectedStepId.set(null);
    this.selectedEdgeIndex.set(null);
    this.lastInstance.set(null);
    this.debugSession.set(null);
    this.breakpoints.set([]);
    this.wfConfigRows.set((copy.config ?? []).map((t) => ({ key: t.key, value: t.value })));
    this.wfContextText.set(JSON.stringify(copy.context ?? {}, null, 2));

    if (copy.id === 'sample-math') {
      this.runInputText.set('{"value": 7}');
    } else if (copy.id === 'sample-order') {
      this.runInputText.set('{"orderId": "ORD-101", "amount": 149.99}');
    } else {
      this.runInputText.set('{}');
    }

    setTimeout(() => this.fitToScreen(), 50);
  }

  // region Foblex Canvas Events -------------------------------------------------------------------

  protected onCreateNode(event: FCreateNodeEvent<PaletteItem>): void {
    const item = event.data;
    if (!item) return;
    const pos: NodePosition = {
      x: Math.round(event.externalItemRect.x),
      y: Math.round(event.externalItemRect.y),
    };
    this.addStepAtPosition(item, pos);
  }

  protected togglePalette(): void {
    this.paletteExpanded.update((v) => !v);
  }

  protected onPalettePointerDown(event: PointerEvent): void {
    (event.currentTarget as HTMLElement | null)?.dispatchEvent(new MouseEvent('mouseleave'));
    this.paletteDragging.set(true);
  }

  protected onGlobalPointerEnd(): void {
    if (this.paletteDragging()) {
      this.paletteDragging.set(false);
    }
  }

  protected onPaletteClick(item: PaletteItem): void {
    const count = this.workflow().steps.length;
    this.addStepAtPosition(item, { x: 380 + (count % 3) * 280, y: 100 + Math.floor(count / 3) * 144 });
  }

  private addStepAtPosition(item: PaletteItem, pos: NodePosition): void {
    const wf = this.workflow();
    if (item.type === STEP_TYPE.INITIAL) {
      const existingInit = wf.steps.find((s) => s.type === STEP_TYPE.INITIAL);
      if (existingInit) {
        const nextTrigger = item.trigger ?? TRIGGER_TYPE.MANUAL;
        const nextCfg = this.defaultTriggerConfig(nextTrigger);
        this.workflow.update((cur) => ({
          ...cur,
          steps: cur.steps.map((s) =>
            s.id === existingInit.id
              ? { ...s, name: triggerTypeLabel(nextTrigger), trigger: nextTrigger, config: nextCfg }
              : s,
          ),
        }));
        this.positions.update((p) => ({ ...p, [existingInit.id]: pos }));
        this.selectStep(existingInit.id);
        this.showToast('info', `Updated initial step trigger to "${triggerTypeLabel(nextTrigger)}".`);
        return;
      }
    }

    const baseId =
      item.type === STEP_TYPE.INITIAL
        ? 'start'
        : item.type === STEP_TYPE.FINAL
          ? 'end'
          : (item.task ?? stepTypeLabel(item.type).toLowerCase()).replace(/[^a-z0-9]+/gi, '-');
    let id = baseId;
    let n = 1;
    const existing = new Set(wf.steps.map((s) => s.id));
    while (existing.has(id)) {
      n++;
      id = `${baseId}-${n}`;
    }

    const newStep: StepDefinition = {
      id,
      name: item.type === STEP_TYPE.INITIAL ? triggerTypeLabel(item.trigger) : item.label,
      type: item.type,
      ...(item.type === STEP_TYPE.INITIAL
        ? {
            trigger: item.trigger ?? TRIGGER_TYPE.MANUAL,
            config: this.defaultTriggerConfig(item.trigger ?? TRIGGER_TYPE.MANUAL),
          }
        : {}),
      ...(item.type === STEP_TYPE.TASK
        ? {
            task: item.task ?? this.availableTasks()[0] ?? 'json.map',
            ...(item.task === 'http.request'
              ? { httpConfig: this.defaultHttpConfig() }
              : {}),
            ...(item.task === 'smtp.send'
              ? { smtpConfig: this.defaultSmtpConfig() }
              : {}),
            ...(item.task === 'mq.publish'
              ? { messagingConfig: this.defaultMessagingConfig() }
              : {}),
            ...(item.task === 'db.query'
              ? { dbConfig: this.defaultDbConfig() }
              : {}),
            ...(item.task === 'cache.op'
              ? { cacheConfig: this.defaultCacheConfig() }
              : {}),
            ...(item.task === 'ai.prompt'
              ? { aiConfig: this.defaultAiConfig() }
              : {}),
          }
        : {}),
      ...(item.type === STEP_TYPE.FORK ? { failFast: true } : {}),
      ...(item.type === STEP_TYPE.JOIN ? { joinMode: 'ALL' as JoinMode } : {}),
    };

    const nextWf: WorkflowDefinition = {
      ...wf,
      startStepId: item.type === STEP_TYPE.INITIAL ? newStep.id : wf.startStepId || newStep.id,
      steps: [...wf.steps, newStep],
    };
    this.workflow.set(nextWf);
    this.positions.update((p) => ({ ...p, [newStep.id]: pos }));
    this.selectStep(newStep.id);
  }

  protected defaultTriggerConfig(trigger: TriggerTypeCode): Record<string, unknown> {
    switch (trigger) {
      case TRIGGER_TYPE.ENTITY_CHANGE:
        return { entityName: '', table: '', shardKey: '', events: ['create', 'update'], filter: '' };
      case TRIGGER_TYPE.TIME:
        return {
          scheduleMode: 'cron',
          cron: '0 9 * * 1-5',
          intervalSec: 3600,
          timezone: 'UTC',
          enabled: true,
          sampleInput: '{}',
        };
      case TRIGGER_TYPE.MANUAL:
      default:
        return { description: '', allowedRoles: '', sampleInput: '{}' };
    }
  }

  protected updateTriggerType(raw: number): void {
    const trigger = raw as TriggerTypeCode;
    const step = this.selectedStep();
    if (!step) return;
    const nextCfg = this.defaultTriggerConfig(trigger);
    this.updateSelectedStep({ trigger, config: nextCfg });
    this.stepConfigText.set(JSON.stringify(nextCfg, null, 2));
  }

  protected getStepCfgString(step: StepDefinition, key: string, fallback = ''): string {
    const v = step.config?.[key];
    return typeof v === 'string' ? v : fallback;
  }

  protected getStepCfgNumber(step: StepDefinition, key: string, fallback = 0): number {
    const v = step.config?.[key];
    return typeof v === 'number' ? v : fallback;
  }

  protected getStepCfgBool(step: StepDefinition, key: string, fallback = false): boolean {
    const v = step.config?.[key];
    return typeof v === 'boolean' ? v : fallback;
  }

  protected hasEntityEvent(step: StepDefinition, eventName: string): boolean {
    const evs = step.config?.['events'];
    return Array.isArray(evs) && evs.includes(eventName);
  }

  protected toggleEntityEvent(step: StepDefinition, eventName: string, checked: boolean): void {
    const current = Array.isArray(step.config?.['events']) ? [...(step.config!['events'] as string[])] : [];
    const next = checked
      ? Array.from(new Set([...current, eventName]))
      : current.filter((e) => e !== eventName);
    this.updateStepConfigField('events', next);
  }

  protected updateStepConfigField(key: string, value: unknown): void {
    const step = this.selectedStep();
    if (!step) return;
    const nextCfg = { ...(step.config ?? {}), [key]: value };
    this.updateSelectedStep({ config: nextCfg });
    this.stepConfigText.set(JSON.stringify(nextCfg, null, 2));
  }

  protected onNodeMoved(stepId: string, point: IPoint): void {
    this.positions.update((p) => ({
      ...p,
      [stepId]: { x: Math.round(point.x), y: Math.round(point.y) },
    }));
  }

  protected onCreateConnection(event: FCreateConnectionEvent): void {
    if (!event.targetId) return;
    const from = event.sourceId.replace(/^out-/, '');
    const to = event.targetId.replace(/^in-/, '');
    if (!from || !to || from === to) return;

    const wf = this.workflow();
    const transitions = wf.transitions ?? [];
    if (transitions.some((t) => t.from === from && t.to === to)) {
      return;
    }

    const updated: Transition[] = [...transitions, { from, to }];
    this.workflow.set({ ...wf, transitions: updated });
    this.selectEdge(updated.length - 1);
  }

  protected onSelectionChange(event: FSelectionChangeEvent): void {
    if (event.nodeIds.length > 0) {
      this.selectStep(event.nodeIds[0]);
      return;
    }
    if (event.connectionIds.length > 0) {
      const connId = event.connectionIds[0];
      const idx = this.edges().findIndex((e) => e.id === connId);
      if (idx >= 0) {
        this.selectEdge(idx);
        return;
      }
    }
    this.selectedStepId.set(null);
    this.selectedEdgeIndex.set(null);
  }

  protected selectStep(id: string): void {
    this.selectedStepId.set(id);
    this.selectedEdgeIndex.set(null);
    const step = this.workflow().steps.find((s) => s.id === id);
    this.stepConfigText.set(JSON.stringify(step?.config ?? {}, null, 2));
    this.stepSetContextText.set(JSON.stringify(step?.setContext ?? {}, null, 2));
    const headers = step?.httpConfig?.headers ?? {};
    this.httpHeaderRows.set(
      Object.entries(headers).map(([key, value]) => ({ key, value })),
    );
    this.smtpToText.set((step?.smtpConfig?.to ?? []).join(', '));
    this.smtpCcText.set((step?.smtpConfig?.cc ?? []).join(', '));
    this.smtpBccText.set((step?.smtpConfig?.bcc ?? []).join(', '));
  }

  protected hasDedicatedConfig(step: StepDefinition): boolean {
    return (
      step.type === STEP_TYPE.TASK &&
      (step.task === 'http.request' ||
        step.task === 'smtp.send' ||
        step.task === 'mq.publish' ||
        step.task === 'db.query' ||
        step.task === 'cache.op' ||
        step.task === 'ai.prompt')
    );
  }

  protected defaultHttpConfig(): HttpTaskConfig {
    return {
      verb: 'GET',
      endpoint: '',
      headers: {},
      body: '',
      failOnErrorStatus: false,
    };
  }

  protected defaultSmtpConfig(): SmtpTaskConfig {
    return {
      host: '',
      port: 587,
      user: '',
      password: '',
      useTls: false,
      insecureSkipVerify: false,
      from: '',
      to: [],
      cc: [],
      bcc: [],
      subject: '',
      body: '',
      contentType: 'text/plain',
    };
  }

  protected defaultMessagingConfig(): MessagingTaskConfig {
    return {
      pattern: 'PUBLISH',
      topic: '',
      opCode: 0,
      addressee: '',
      sessionId: '',
      headers: {},
      payload: '',
    };
  }

  protected defaultDbConfig(): DbTaskConfig {
    return {
      driver: 'yaaf',
      dsn: '',
      operation: 'QUERY',
      query: '',
      params: [],
      singleRow: false,
      failOnEmpty: false,
      timeoutSec: 30,
    };
  }

  protected defaultCacheConfig(): CacheTaskConfig {
    return {
      operation: 'GET',
      key: '',
      field: '',
      value: '',
      ttlSec: 0,
      failOnMiss: false,
    };
  }

  protected defaultAiConfig(): AiTaskConfig {
    return {
      provider: 'openai',
      endpoint: '',
      apiKey: '',
      model: '',
      systemPrompt: '',
      userPrompt: '',
      temperature: 0,
      maxTokens: 0,
      jsonResponse: false,
      timeoutSec: 60,
    };
  }

  protected onStepTaskChange(taskName: string): void {
    const step = this.selectedStep();
    if (!step) return;
    if (taskName === 'http.request' && !step.httpConfig) {
      this.updateSelectedStep({ task: taskName, httpConfig: this.defaultHttpConfig() });
      this.httpHeaderRows.set([]);
      return;
    }
    if (taskName === 'smtp.send' && !step.smtpConfig) {
      this.updateSelectedStep({ task: taskName, smtpConfig: this.defaultSmtpConfig() });
      this.smtpToText.set('');
      this.smtpCcText.set('');
      this.smtpBccText.set('');
      return;
    }
    if (taskName === 'mq.publish' && !step.messagingConfig) {
      this.updateSelectedStep({ task: taskName, messagingConfig: this.defaultMessagingConfig() });
      return;
    }
    if (taskName === 'db.query' && !step.dbConfig) {
      this.updateSelectedStep({ task: taskName, dbConfig: this.defaultDbConfig() });
      return;
    }
    if (taskName === 'cache.op' && !step.cacheConfig) {
      this.updateSelectedStep({ task: taskName, cacheConfig: this.defaultCacheConfig() });
      return;
    }
    if (taskName === 'ai.prompt' && !step.aiConfig) {
      this.updateSelectedStep({ task: taskName, aiConfig: this.defaultAiConfig() });
      return;
    }
    this.updateSelectedStep({ task: taskName });
  }

  protected onTaskConfigJsonModal(req: TaskConfigJsonModalRequest): void {
    this.openJsonEditor(req.title, req.value, req.rootObjectOnly, req.onSave, req.allowUnquoted);
  }

  protected updateSmtpConfig(patch: Partial<SmtpTaskConfig>): void {
    const step = this.selectedStep();
    if (!step) return;
    const current = step.smtpConfig ?? this.defaultSmtpConfig();
    this.updateSelectedStep({ smtpConfig: { ...current, ...patch } });
  }

  protected updateSmtpAddresses(field: 'to' | 'cc' | 'bcc', raw: string): void {
    if (field === 'to') this.smtpToText.set(raw);
    if (field === 'cc') this.smtpCcText.set(raw);
    if (field === 'bcc') this.smtpBccText.set(raw);
    const parsed = raw
      .split(',')
      .map((s) => s.trim())
      .filter((s) => s.length > 0);
    this.updateSmtpConfig({ [field]: parsed });
  }

  protected updateHttpConfig(patch: Partial<HttpTaskConfig>): void {
    const step = this.selectedStep();
    if (!step) return;
    const current = step.httpConfig ?? this.defaultHttpConfig();
    this.updateSelectedStep({ httpConfig: { ...current, ...patch } });
  }

  protected addHttpHeader(): void {
    this.httpHeaderRows.update((rows) => [...rows, { key: '', value: '' }]);
  }

  protected updateHttpHeader(index: number, field: 'key' | 'value', val: string): void {
    const nextRows = this.httpHeaderRows().map((row, i) =>
      i === index ? { ...row, [field]: val } : row,
    );
    this.httpHeaderRows.set(nextRows);
    this.syncHttpHeaders(nextRows);
  }

  protected removeHttpHeader(index: number): void {
    const nextRows = this.httpHeaderRows().filter((_, i) => i !== index);
    this.httpHeaderRows.set(nextRows);
    this.syncHttpHeaders(nextRows);
  }

  private syncHttpHeaders(rows: { key: string; value: string }[]): void {
    const headers: Record<string, string> = {};
    for (const r of rows) {
      const k = r.key.trim();
      if (k) {
        headers[k] = r.value;
      }
    }
    this.updateHttpConfig({ headers });
  }

  protected selectEdge(index: number): void {
    this.selectedEdgeIndex.set(index);
    this.selectedStepId.set(null);
  }

  // endregion

  // region Inspector Mutations --------------------------------------------------------------------

  protected updateWorkflowField<K extends keyof WorkflowDefinition>(
    key: K,
    value: WorkflowDefinition[K],
  ): void {
    this.workflow.update((wf) => ({ ...wf, [key]: value }));
  }

  protected addWorkflowConfigRow(): void {
    this.wfConfigRows.update((rows) => [...rows, { key: '', value: '' }]);
  }

  protected updateWorkflowConfigRow(index: number, field: 'key' | 'value', val: string): void {
    const nextRows = this.wfConfigRows().map((row, i) =>
      i === index ? { ...row, [field]: val } : row,
    );
    this.wfConfigRows.set(nextRows);
    this.syncWorkflowConfig(nextRows);
  }

  protected removeWorkflowConfigRow(index: number): void {
    const nextRows = this.wfConfigRows().filter((_, i) => i !== index);
    this.wfConfigRows.set(nextRows);
    this.syncWorkflowConfig(nextRows);
  }

  private syncWorkflowConfig(rows: StringTuple[]): void {
    const tuples: StringTuple[] = [];
    for (const r of rows) {
      const k = r.key.trim();
      if (k) {
        tuples.push({ key: k, value: r.value });
      }
    }
    this.workflow.update((wf) => ({ ...wf, config: tuples }));
  }

  protected applyWorkflowContext(raw: string): void {
    this.wfContextText.set(raw);
    try {
      const parsed = raw.trim() ? JSON.parse(raw) : {};
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        this.workflow.update((wf) => ({ ...wf, context: parsed }));
      }
    } catch {
      // Wait for user to finish typing valid JSON
    }
  }

  protected updateSelectedStep(patch: Partial<StepDefinition>): void {
    const id = this.selectedStepId();
    if (!id) return;
    this.workflow.update((wf) => ({
      ...wf,
      steps: wf.steps.map((s) => (s.id === id ? { ...s, ...patch } : s)),
    }));
  }

  protected applyStepConfig(raw: string): void {
    this.stepConfigText.set(raw);
    try {
      const parsed = raw.trim() ? JSON.parse(raw) : {};
      this.updateSelectedStep({ config: parsed });
    } catch {
      // Wait for valid JSON
    }
  }

  protected applyStepSetContext(raw: string): void {
    this.stepSetContextText.set(raw);
    try {
      const parsed = raw.trim() ? JSON.parse(raw) : {};
      this.updateSelectedStep({ setContext: parsed });
    } catch {
      // Wait for valid JSON
    }
  }

  protected openJsonEditor(
    title: string,
    currentText: string,
    rootObjectOnly: boolean,
    onSave: (formatted: string) => void,
    allowUnquotedTemplates = false,
  ): void {
    this.jsonDialogTitle.set(title);
    this.jsonDialogValue.set(currentText);
    this.jsonDialogRootObjectOnly.set(rootObjectOnly);
    this.jsonDialogAllowUnquoted.set(allowUnquotedTemplates);
    this.jsonDialogSaveHandler = onSave;
    this.jsonDialogVisible.set(true);
  }

  protected onJsonEditorSave(formatted: string): void {
    this.jsonDialogSaveHandler?.(formatted);
  }

  protected openSampleInputEditor(step: StepDefinition): void {
    this.openJsonEditor(
      `Default Input Payload: ${step.id}`,
      this.getStepCfgString(step, 'sampleInput', '{}'),
      false,
      (val) => this.updateStepConfigField('sampleInput', val),
    );
  }

  protected openHttpBodyEditor(step: StepDefinition): void {
    this.openJsonEditor(
      `HTTP Request Body: ${step.id}`,
      step.httpConfig?.body ?? '{}',
      false,
      (val) => this.updateHttpConfig({ body: val }),
      true,
    );
  }

  protected openStepConfigEditor(step: StepDefinition): void {
    this.openJsonEditor(
      `Step Config: ${step.id}`,
      this.stepConfigText(),
      true,
      (val) => this.applyStepConfig(val),
    );
  }

  protected openSetContextEditor(step: StepDefinition): void {
    this.openJsonEditor(
      `Set Global Context: ${step.id}`,
      this.stepSetContextText(),
      true,
      (val) => this.applyStepSetContext(val),
    );
  }

  protected openWorkflowContextEditor(): void {
    this.openJsonEditor(
      'Workflow Global Context (ctx.XXX)',
      this.wfContextText(),
      true,
      (val) => this.applyWorkflowContext(val),
    );
  }

  protected openRunInputEditor(): void {
    this.openJsonEditor(
      'Workflow Run Input JSON',
      this.runInputText(),
      false,
      (val) => this.runInputText.set(val),
    );
  }

  protected setAsStartStep(stepId: string): void {
    this.workflow.update((wf) => ({ ...wf, startStepId: stepId }));
    this.showToast('info', `Start step set to "${stepId}".`);
  }

  protected deleteSelectedStep(): void {
    const id = this.selectedStepId();
    if (!id) return;
    const step = this.workflow().steps.find((s) => s.id === id);
    if (step?.type === STEP_TYPE.INITIAL) {
      this.showToast('err', 'The initial step cannot be deleted.');
      return;
    }
    this.workflow.update((wf) => {
      const steps = wf.steps.filter((s) => s.id !== id);
      const transitions = (wf.transitions ?? []).filter((t) => t.from !== id && t.to !== id);
      const startStepId = wf.startStepId === id ? (steps[0]?.id ?? '') : wf.startStepId;
      return { ...wf, steps, transitions, startStepId };
    });
    this.breakpoints.update((bps) => bps.filter((bp) => bp !== id));
    this.selectedStepId.set(null);
  }

  protected updateSelectedEdge(patch: Partial<Transition>): void {
    const idx = this.selectedEdgeIndex();
    if (idx === null) return;
    this.workflow.update((wf) => {
      const transitions = [...(wf.transitions ?? [])];
      if (!transitions[idx]) return wf;
      transitions[idx] = { ...transitions[idx], ...patch };
      return { ...wf, transitions };
    });
  }

  protected deleteSelectedEdge(): void {
    const idx = this.selectedEdgeIndex();
    if (idx === null) return;
    this.workflow.update((wf) => ({
      ...wf,
      transitions: (wf.transitions ?? []).filter((_, i) => i !== idx),
    }));
    this.selectedEdgeIndex.set(null);
  }

  // endregion

  // region Toolbar Actions ------------------------------------------------------------------------

  protected autoLayout(): void {
    const layout = this.computeAutoLayout(this.workflow());
    this.positions.set(layout);
    setTimeout(() => this.fitToScreen(), 50);
  }

  protected fitToScreen(): void {
    this.canvas()?.fitToScreen(PointExtensions.initialize(80, 80), true);
  }

  protected resetZoom(): void {
    this.canvas()?.resetScaleAndCenter(true);
  }

  protected taskDisplayLabel(taskName?: string): string {
    switch (taskName) {
      case 'http.request':
        return 'HTTP';
      case 'smtp.send':
        return 'SMTP';
      case 'mq.publish':
        return 'Messaging';
      case 'db.query':
        return 'Database';
      case 'cache.op':
        return 'Cache';
      case 'ai.prompt':
        return 'AI/LLM';
      case 'json.map':
        return 'MAP';
      case 'template.render':
        return 'Template';
      case 'notify.slack':
        return 'Slack';
      case 'notify.teams':
        return 'Teams';
      case 'notify.webhook':
        return 'Webhook';
      default:
        return taskName ?? '';
    }
  }

  private sortTaskNames(names: string[]): string[] {
    return [...names].sort((a, b) => {
      const ia = App.TASK_ORDER.indexOf(a);
      const ib = App.TASK_ORDER.indexOf(b);
      if (ia !== -1 && ib !== -1) return ia - ib;
      if (ia !== -1) return -1;
      if (ib !== -1) return 1;
      return a.localeCompare(b);
    });
  }

  protected taskCategoryClass(taskName?: string): string {
    switch (taskName) {
      case 'http.request':
        return 'cat-http';
      case 'smtp.send':
        return 'cat-smtp';
      case 'mq.publish':
        return 'cat-mq';
      case 'db.query':
        return 'cat-db';
      case 'cache.op':
        return 'cat-cache';
      case 'ai.prompt':
        return 'cat-ai';
      case 'json.map':
        return 'cat-map';
      case 'template.render':
        return 'cat-template';
      case 'notify.slack':
        return 'cat-slack';
      case 'notify.teams':
        return 'cat-teams';
      case 'notify.webhook':
        return 'cat-notify';
      default:
        if (taskName?.startsWith('notify.')) return 'cat-notify';
        return 'cat-custom';
    }
  }

  protected stepIcon(step: StepDefinition): string {
    switch (step.type) {
      case STEP_TYPE.INITIAL:
        if (step.trigger === TRIGGER_TYPE.ENTITY_CHANGE) return '⚡';
        if (step.trigger === TRIGGER_TYPE.TIME) return '⏱';
        return '▶';
      case STEP_TYPE.FINAL:
        return '●';
      case STEP_TYPE.FORK:
        return '⌢';
      case STEP_TYPE.JOIN:
        return '⌣';
      default:
        if (step.task?.startsWith('http.')) return '⇄';
        if (step.task?.startsWith('smtp.')) return '✉';
        if (step.task?.startsWith('mq.')) return '⇶';
        if (step.task?.startsWith('db.')) return '⛁';
        if (step.task?.startsWith('cache.')) return '⚡';
        if (step.task?.startsWith('ai.')) return '✦';
        if (step.task?.startsWith('json.')) return '{}';
        if (step.task?.startsWith('template.')) return '❖';
        if (step.task?.startsWith('notify.')) return '🔔';
        return '⚡';
    }
  }

  protected paletteIcon(item: PaletteItem): string {
    return this.stepIcon({ id: '', type: item.type, task: item.task, trigger: item.trigger });
  }

  protected triggerRingClass(trigger?: TriggerTypeCode): string {
    switch (trigger) {
      case TRIGGER_TYPE.ENTITY_CHANGE:
        return 'trigger-entity';
      case TRIGGER_TYPE.TIME:
        return 'trigger-time';
      case TRIGGER_TYPE.MANUAL:
      default:
        return 'trigger-manual';
    }
  }

  protected stepConfigCount(step: StepDefinition): number {
    return step.config ? Object.keys(step.config).length : 0;
  }

  protected validate(): void {
    const def = this.buildPayloadForSave();
    this.api.validateWorkflow(def).subscribe({
      next: (res) => {
        if (res.error) {
          this.showToast('err', res.error);
        } else {
          this.showToast('ok', `Workflow "${def.name}" is valid!`);
        }
      },
      error: (err) => this.showToast('err', err?.error?.error ?? err.message ?? 'Validation failed'),
    });
  }

  protected save(afterSave?: () => void): void {
    const def = this.buildPayloadForSave();
    const existsOnServer = this.workflows().some((w) => w.id === def.id);
    const req$ = existsOnServer
      ? this.api.updateWorkflow(def.id, def)
      : this.api.createWorkflow(def);

    req$.subscribe({
      next: (saved) => {
        this.isNewWorkflow.set(false);
        this.workflow.set(saved);
        this.api.listWorkflows().subscribe((list) => this.workflows.set(list));
        this.showToast('ok', `Saved workflow "${saved.id}".`);
        afterSave?.();
      },
      error: (err) => this.showToast('err', err?.error?.error ?? err.message ?? 'Save failed'),
    });
  }

  protected exportJSON(): void {
    const def = this.buildPayloadForSave();
    const blob = new Blob([JSON.stringify(def, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${def.id || 'workflow'}.json`;
    a.click();
    URL.revokeObjectURL(url);
  }

  protected toggleRunDrawer(): void {
    this.runDrawerOpen.update((open) => !open);
  }

  protected onDrawerResize(nextPx: number): void {
    this.drawerHeight.set(this.clampDrawerHeight(nextPx));
  }

  protected onDrawerResizeStateChange(active: boolean): void {
    this.isResizingDrawer.set(active);
  }

  protected resetDrawerHeight(): void {
    this.drawerHeight.set(this.computeDefaultDrawerHeight());
  }

  protected onWindowResize(): void {
    this.drawerHeight.update((h) => this.clampDrawerHeight(h));
  }

  private computeDefaultDrawerHeight(): number {
    const raw = typeof window !== 'undefined' ? Math.round(window.innerHeight * 0.5) : 480;
    return this.clampDrawerHeight(raw);
  }

  private clampDrawerHeight(px: number): number {
    const min = 180;
    const max = typeof window !== 'undefined' ? Math.max(240, window.innerHeight - 84) : 900;
    return Math.min(max, Math.max(min, px));
  }

  protected hasBreakpoint(stepId: string): boolean {
    return this.breakpoints().includes(stepId);
  }

  protected toggleBreakpoint(stepId: string, event?: Event): void {
    event?.stopPropagation();
    const current = this.breakpoints();
    const next = current.includes(stepId)
      ? current.filter((id) => id !== stepId)
      : [...current, stepId];
    this.breakpoints.set(next);

    const dbg = this.debugSession();
    if (dbg && (dbg.status === WORKFLOW_STATUS.PAUSED || dbg.status === WORKFLOW_STATUS.RUNNING)) {
      this.api.updateDebugBreakpoints(dbg.sessionId, next).subscribe({
        next: (snap) => this.debugSession.set(snap),
        error: (err) => this.showToast('err', err?.error?.error ?? err.message ?? 'Failed to update breakpoints'),
      });
    }
  }

  protected openAndDebugWorkflow(): void {
    this.runDrawerOpen.set(true);
    if (!this.isDebugging()) {
      this.startDebug();
    }
  }

  protected startDebug(): void {
    let parsedInput: unknown = {};
    try {
      parsedInput = this.runInputText().trim() ? JSON.parse(this.runInputText()) : {};
    } catch {
      this.showToast('err', 'Run input is not valid JSON.');
      return;
    }

    const existing = this.debugSession();
    if (existing && (existing.status === WORKFLOW_STATUS.PAUSED || existing.status === WORKFLOW_STATUS.RUNNING)) {
      this.api.stopDebug(existing.sessionId).subscribe({ error: () => undefined });
    }

    this.runDrawerOpen.set(true);
    this.debugBusy.set(true);
    const def = this.buildPayloadForSave();

    this.api
      .startDebug({
        definition: def,
        input: parsedInput,
        breakpoints: this.breakpoints(),
        runToBreakpoint: false,
      })
      .subscribe({
        next: (snap) => this.applyDebugSnapshot(snap, 'Debug session started.'),
        error: (err) => {
          this.debugBusy.set(false);
          this.showToast('err', err?.error?.error ?? err.message ?? 'Failed to start debugger');
        },
      });
  }

  protected stepDebug(req: DebugStepRequest): void {
    const dbg = this.debugSession();
    if (!dbg) return;
    this.debugBusy.set(true);
    this.api.stepDebug(dbg.sessionId, req).subscribe({
      next: (snap) => this.applyDebugSnapshot(snap),
      error: (err) => {
        this.debugBusy.set(false);
        this.showToast('err', err?.error?.error ?? err.message ?? 'Debug step failed');
      },
    });
  }

  protected continueDebug(): void {
    const dbg = this.debugSession();
    if (!dbg) return;
    this.debugBusy.set(true);
    this.api.continueDebug(dbg.sessionId).subscribe({
      next: (snap) => this.applyDebugSnapshot(snap),
      error: (err) => {
        this.debugBusy.set(false);
        this.showToast('err', err?.error?.error ?? err.message ?? 'Debug continue failed');
      },
    });
  }

  protected stopDebug(): void {
    const dbg = this.debugSession();
    if (!dbg) return;
    this.debugBusy.set(true);
    this.api.stopDebug(dbg.sessionId).subscribe({
      next: (snap) => {
        this.debugBusy.set(false);
        this.debugSession.set(snap);
        this.lastInstance.set(snap.instance);
        this.showToast('info', 'Debug session stopped.');
      },
      error: (err) => {
        this.debugBusy.set(false);
        this.showToast('err', err?.error?.error ?? err.message ?? 'Failed to stop debug session');
      },
    });
  }

  private applyDebugSnapshot(snap: DebugSnapshot, startMessage?: string): void {
    this.debugBusy.set(false);
    this.debugSession.set(snap);
    this.lastInstance.set(snap.instance);

    if (snap.status === WORKFLOW_STATUS.PAUSED && snap.pausedStep?.stepId) {
      this.selectStep(snap.pausedStep.stepId);
      if (startMessage) {
        this.showToast('info', `${startMessage} Paused at "${snap.pausedStep.stepId}".`);
      }
      return;
    }

    if (snap.status === WORKFLOW_STATUS.COMPLETED) {
      this.showToast('ok', `Debug completed (${snap.instance?.steps?.length ?? 0} steps).`);
    } else if (snap.status === WORKFLOW_STATUS.FAILED) {
      this.showToast('err', `Debug failed: ${snap.instance?.error ?? ''}`);
    } else if (snap.status === WORKFLOW_STATUS.CANCELED) {
      this.showToast('info', 'Debug session canceled.');
    }
  }

  protected onDrawerOpenJsonModal(req: DrawerJsonModalRequest): void {
    this.openJsonEditor(req.title, req.value, req.rootObjectOnly, req.onSave);
  }

  protected runWorkflow(): void {
    let parsedInput: unknown = {};
    try {
      parsedInput = this.runInputText().trim() ? JSON.parse(this.runInputText()) : {};
    } catch {
      this.showToast('err', 'Run input is not valid JSON.');
      return;
    }

    this.debugSession.set(null);
    this.runDrawerOpen.set(true);
    this.running.set(true);

    // Save first so the server executes the latest canvas changes.
    this.save(() => {
      const id = this.workflow().id;
      this.api.runWorkflow(id, parsedInput).subscribe({
        next: (inst) => {
          this.lastInstance.set(inst);
          this.running.set(false);
          if (inst.status === WORKFLOW_STATUS.COMPLETED) {
            this.showToast('ok', `Run completed (${inst.steps?.length ?? 0} steps).`);
          } else {
            this.showToast('err', `Run finished with ${statusLabel(inst.status)}: ${inst.error ?? ''}`);
          }
        },
        error: (err) => {
          this.running.set(false);
          this.showToast('err', err?.error?.error ?? err.message ?? 'Run failed');
        },
      });
    });
  }

  protected formatJSON(val: unknown): string {
    if (val === undefined || val === null) return '';
    try {
      return JSON.stringify(val, null, 2);
    } catch {
      return String(val);
    }
  }

  protected edgeLabel(t: Transition): string {
    if (t.condition) return t.condition;
    if (t.isDefault) return 'default';
    return '';
  }

  protected nodeTypeClass(type: StepTypeCode): string {
    switch (type) {
      case STEP_TYPE.INITIAL:
        return 'node-initial';
      case STEP_TYPE.FINAL:
        return 'node-final';
      case STEP_TYPE.FORK:
        return 'node-fork';
      case STEP_TYPE.JOIN:
        return 'node-join';
      default:
        return 'node-task';
    }
  }

  protected nodeStatusClass(stepId: string): string {
    const st = this.stepStatusMap()[stepId];
    if (st === WORKFLOW_STATUS.PAUSED) return 'status-paused';
    if (st === WORKFLOW_STATUS.COMPLETED) return 'status-completed';
    if (st === WORKFLOW_STATUS.FAILED) return 'status-failed';
    if (st === WORKFLOW_STATUS.RUNNING) return 'status-running';
    return '';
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

  // endregion

  private buildPayloadForSave(): WorkflowDefinition {
    const wf = structuredClone(this.workflow());
    wf.version = wf.version?.trim() || '1.0';
    wf.props = { ...(wf.props ?? {}), layout: this.positions() };
    return wf;
  }

  private createBlankWorkflow(): WorkflowDefinition {
    return {
      id: `wf-${Date.now().toString(36)}`,
      name: 'New Workflow',
      version: '1.0',
      description: '',
      startStepId: '',
      config: [],
      context: {},
      steps: [],
      transitions: [],
    };
  }

  private computeAutoLayout(def: WorkflowDefinition): Record<string, NodePosition> {
    const out: Record<string, NodePosition> = {};
    if (!def.steps.length) return out;

    const adj = new Map<string, string[]>();
    for (const tr of def.transitions ?? []) {
      adj.set(tr.from, [...(adj.get(tr.from) ?? []), tr.to]);
    }

    const level = new Map<string, number>();
    const start = def.startStepId || def.steps[0].id;
    const queue: string[] = [start];
    level.set(start, 0);

    while (queue.length > 0) {
      const cur = queue.shift()!;
      const curLvl = level.get(cur) ?? 0;
      for (const next of adj.get(cur) ?? []) {
        if ((level.get(next) ?? -1) < curLvl + 1) {
          level.set(next, curLvl + 1);
          queue.push(next);
        }
      }
    }

    // Place any disconnected steps at the end.
    for (const s of def.steps) {
      if (!level.has(s.id)) {
        level.set(s.id, 0);
      }
    }

    const byLevel = new Map<number, string[]>();
    for (const s of def.steps) {
      const l = level.get(s.id) ?? 0;
      byLevel.set(l, [...(byLevel.get(l) ?? []), s.id]);
    }

    const stepMap = new Map(def.steps.map((s) => [s.id, s]));
    const stepWidth = (id: string) =>
      stepMap.get(id)?.type === STEP_TYPE.TASK ? 240 : 64;

    const centerXBase = 520;
    const xSpacing = 290;
    const ySpacing = 144;
    for (const [lvl, ids] of byLevel.entries()) {
      const totalSpan = (ids.length - 1) * xSpacing;
      ids.forEach((id, idx) => {
        const cx = centerXBase - totalSpan / 2 + idx * xSpacing;
        out[id] = {
          x: Math.round(cx - stepWidth(id) / 2),
          y: 88 + lvl * ySpacing,
        };
      });
    }
    return out;
  }

  private showToast(kind: 'ok' | 'err' | 'info', message: string): void {
    this.messageService.add({
      severity: kind === 'ok' ? 'success' : kind === 'err' ? 'error' : 'info',
      summary: kind === 'ok' ? 'Success' : kind === 'err' ? 'Error' : 'Info',
      detail: message,
      life: 3500,
    });
  }
}
