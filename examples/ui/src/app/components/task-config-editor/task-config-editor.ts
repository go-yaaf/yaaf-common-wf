import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  input,
  output,
  signal,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ButtonModule } from 'primeng/button';
import { CheckboxModule } from 'primeng/checkbox';
import { InputNumberModule } from 'primeng/inputnumber';
import { InputTextModule } from 'primeng/inputtext';
import { PasswordModule } from 'primeng/password';
import { SelectModule } from 'primeng/select';
import { SelectButtonModule } from 'primeng/selectbutton';
import { TextareaModule } from 'primeng/textarea';
import { TooltipModule } from 'primeng/tooltip';

import {
  AiProvider,
  AiTaskConfig,
  CacheOperation,
  CacheTaskConfig,
  DbDriver,
  DbOperation,
  DbTaskConfig,
  MessagingPattern,
  MessagingTaskConfig,
  StepDefinition,
} from '../../models/workflow.models';

export interface TaskConfigJsonModalRequest {
  title: string;
  value: string;
  rootObjectOnly: boolean;
  allowUnquoted: boolean;
  onSave: (val: string) => void;
}

@Component({
  selector: 'app-task-config-editor',
  imports: [
    FormsModule,
    ButtonModule,
    CheckboxModule,
    InputNumberModule,
    InputTextModule,
    PasswordModule,
    SelectModule,
    SelectButtonModule,
    TextareaModule,
    TooltipModule,
  ],
  templateUrl: './task-config-editor.html',
  styleUrl: './task-config-editor.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TaskConfigEditorComponent {
  readonly step = input.required<StepDefinition>();

  readonly stepPatch = output<Partial<StepDefinition>>();
  readonly openJsonModal = output<TaskConfigJsonModalRequest>();

  protected readonly patternOptions: { label: string; value: MessagingPattern }[] = [
    { label: 'Publish (Topic)', value: 'PUBLISH' },
    { label: 'Push (Queue)', value: 'PUSH' },
  ];

  protected readonly dbOperationOptions: { label: string; value: DbOperation }[] = [
    { label: 'QUERY', value: 'QUERY' },
    { label: 'EXEC', value: 'EXEC' },
  ];

  protected readonly dbDriverOptions: { label: string; value: DbDriver }[] = [
    { label: 'Default / Injected (yaaf)', value: 'yaaf' },
    { label: 'PostgreSQL (pgx)', value: 'postgres' },
    { label: 'SQLite', value: 'sqlite' },
  ];

  protected readonly cacheOperationOptions: { label: string; value: CacheOperation }[] = [
    { label: 'GET', value: 'GET' },
    { label: 'SET', value: 'SET' },
    { label: 'SETNX (Lock / If Absent)', value: 'SETNX' },
    { label: 'DELETE', value: 'DELETE' },
    { label: 'EXISTS', value: 'EXISTS' },
    { label: 'HGET (Hash Get)', value: 'HGET' },
    { label: 'HSET (Hash Set)', value: 'HSET' },
    { label: 'HDEL (Hash Delete)', value: 'HDEL' },
  ];

  protected readonly aiProviderOptions: { label: string; value: AiProvider }[] = [
    { label: 'OpenAI (ChatGPT)', value: 'openai' },
    { label: 'Google Gemini', value: 'gemini' },
    { label: 'Anthropic Claude', value: 'anthropic' },
    { label: 'Ollama (Local)', value: 'ollama' },
  ];

  protected readonly templateFormatOptions: { label: string; value: 'text' | 'html' }[] = [
    { label: 'Text', value: 'text' },
    { label: 'HTML', value: 'html' },
  ];

  protected readonly messagingHeaders = computed<{ key: string; value: string }[]>(() => {
    const hdrs = this.step().messagingConfig?.headers ?? {};
    return Object.entries(hdrs).map(([key, value]) => ({ key, value }));
  });

  protected readonly mapRows = signal<{ key: string; value: string }[]>([]);
  private lastMapStepId = '';
  private lastSerializedMapping = '';

  constructor() {
    effect(() => {
      const s = this.step();
      if (s.task !== 'json.map') {
        this.lastMapStepId = s.id;
        this.lastSerializedMapping = '';
        return;
      }
      const mappingObj = this.extractMappingObject(s.config?.['mapping']);
      const serialized = JSON.stringify(mappingObj);
      if (s.id !== this.lastMapStepId || serialized !== this.lastSerializedMapping) {
        this.lastMapStepId = s.id;
        this.lastSerializedMapping = serialized;
        this.mapRows.set(
          Object.entries(mappingObj).map(([key, val]) => ({
            key,
            value: this.formatMapValue(val),
          })),
        );
      }
    });
  }

  // region Messaging Config ----------------------------------------------------------------------

  protected updateMessagingConfig(patch: Partial<MessagingTaskConfig>): void {
    const cur: MessagingTaskConfig = this.step().messagingConfig ?? {
      pattern: 'PUBLISH',
      topic: '',
      headers: {},
      payload: '',
    };
    this.stepPatch.emit({ messagingConfig: { ...cur, ...patch } });
  }

  protected addMessagingHeader(): void {
    const next = [...this.messagingHeaders(), { key: '', value: '' }];
    this.syncMessagingHeaders(next);
  }

  protected updateMessagingHeader(index: number, field: 'key' | 'value', val: string): void {
    const next = this.messagingHeaders().map((row, i) =>
      i === index ? { ...row, [field]: val } : row,
    );
    this.syncMessagingHeaders(next);
  }

  protected removeMessagingHeader(index: number): void {
    const next = this.messagingHeaders().filter((_, i) => i !== index);
    this.syncMessagingHeaders(next);
  }

  private syncMessagingHeaders(rows: { key: string; value: string }[]): void {
    const headers: Record<string, string> = {};
    for (const row of rows) {
      const k = row.key.trim();
      if (k) {
        headers[k] = row.value;
      }
    }
    this.updateMessagingConfig({ headers });
  }

  protected openMessagingPayloadEditor(): void {
    const s = this.step();
    this.openJsonModal.emit({
      title: `Message Payload — ${s.id}`,
      value: s.messagingConfig?.payload || '{}',
      rootObjectOnly: false,
      allowUnquoted: true,
      onSave: (val) => this.updateMessagingConfig({ payload: val }),
    });
  }

  // endregion

  // region Database Config -----------------------------------------------------------------------

  protected updateDbConfig(patch: Partial<DbTaskConfig>): void {
    const cur: DbTaskConfig = this.step().dbConfig ?? {
      driver: 'yaaf',
      operation: 'QUERY',
      query: '',
      params: [],
      timeoutSec: 30,
    };
    this.stepPatch.emit({ dbConfig: { ...cur, ...patch } });
  }

  protected addDbParam(): void {
    const cur = this.step().dbConfig?.params ?? [];
    this.updateDbConfig({ params: [...cur, ''] });
  }

  protected updateDbParam(index: number, val: string): void {
    const cur = [...(this.step().dbConfig?.params ?? [])];
    cur[index] = val;
    this.updateDbConfig({ params: cur });
  }

  protected removeDbParam(index: number): void {
    const cur = (this.step().dbConfig?.params ?? []).filter((_, i) => i !== index);
    this.updateDbConfig({ params: cur });
  }

  // endregion

  // region Cache Config --------------------------------------------------------------------------

  protected updateCacheConfig(patch: Partial<CacheTaskConfig>): void {
    const cur: CacheTaskConfig = this.step().cacheConfig ?? {
      operation: 'GET',
      key: '',
    };
    this.stepPatch.emit({ cacheConfig: { ...cur, ...patch } });
  }

  protected isCacheHashOp(op?: CacheOperation): boolean {
    return op === 'HGET' || op === 'HSET' || op === 'HDEL';
  }

  protected isCacheWriteOp(op?: CacheOperation): boolean {
    return op === 'SET' || op === 'SETNX' || op === 'HSET';
  }

  protected isCacheReadOp(op?: CacheOperation): boolean {
    return !op || op === 'GET' || op === 'HGET';
  }

  protected openCacheValueEditor(): void {
    const s = this.step();
    this.openJsonModal.emit({
      title: `Cache Value — ${s.id}`,
      value: s.cacheConfig?.value || '{}',
      rootObjectOnly: false,
      allowUnquoted: true,
      onSave: (val) => this.updateCacheConfig({ value: val }),
    });
  }

  // endregion

  // region AI / LLM Config -----------------------------------------------------------------------

  protected updateAiConfig(patch: Partial<AiTaskConfig>): void {
    const cur: AiTaskConfig = this.step().aiConfig ?? {
      provider: 'openai',
      model: 'gpt-4o-mini',
      userPrompt: '',
      timeoutSec: 60,
    };
    this.stepPatch.emit({ aiConfig: { ...cur, ...patch } });
  }

  protected defaultModelHint(provider?: AiProvider): string {
    switch (provider) {
      case 'gemini':
        return 'gemini-2.5-flash';
      case 'anthropic':
        return 'claude-sonnet-4-5';
      case 'ollama':
        return 'llama3.2';
      default:
        return 'gpt-4o-mini';
    }
  }

  // endregion

  // region JSON MAP Config -----------------------------------------------------------------------

  protected isMapIncludeUnmapped(): boolean {
    return Boolean(this.step().config?.['includeUnmapped']);
  }

  protected updateMapIncludeUnmapped(checked: boolean): void {
    this.stepPatch.emit({
      config: {
        ...(this.step().config ?? {}),
        mapping: this.currentMappingObject(),
        includeUnmapped: checked,
      },
    });
  }

  protected addMapRow(): void {
    this.mapRows.update((rows) => [...rows, { key: '', value: '' }]);
  }

  protected updateMapRow(index: number, field: 'key' | 'value', val: string): void {
    const nextRows = this.mapRows().map((row, i) =>
      i === index ? { ...row, [field]: val } : row,
    );
    this.mapRows.set(nextRows);
    this.syncMapRows(nextRows);
  }

  protected removeMapRow(index: number): void {
    const nextRows = this.mapRows().filter((_, i) => i !== index);
    this.mapRows.set(nextRows);
    this.syncMapRows(nextRows);
  }

  protected openMapJsonEditor(): void {
    const s = this.step();
    this.openJsonModal.emit({
      title: `Field Mappings — ${s.id}`,
      value: JSON.stringify(this.currentMappingObject(), null, 2),
      rootObjectOnly: true,
      allowUnquoted: true,
      onSave: (val) => {
        try {
          const parsed = val.trim() ? JSON.parse(val) : {};
          if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
            const mappingObj = parsed as Record<string, unknown>;
            this.lastSerializedMapping = JSON.stringify(mappingObj);
            this.mapRows.set(
              Object.entries(mappingObj).map(([key, v]) => ({
                key,
                value: this.formatMapValue(v),
              })),
            );
            this.stepPatch.emit({
              config: {
                ...(this.step().config ?? {}),
                mapping: mappingObj,
              },
            });
          }
        } catch {
          // Ignore invalid JSON; dialog validates before save
        }
      },
    });
  }

  private extractMappingObject(raw: unknown): Record<string, unknown> {
    if (raw && typeof raw === 'object' && !Array.isArray(raw)) {
      return raw as Record<string, unknown>;
    }
    return {};
  }

  private currentMappingObject(): Record<string, unknown> {
    return this.extractMappingObject(this.step().config?.['mapping']);
  }

  private syncMapRows(rows: { key: string; value: string }[]): void {
    const mapping: Record<string, unknown> = {};
    for (const row of rows) {
      const k = row.key.trim();
      if (k) {
        mapping[k] = this.parseMapValue(row.value);
      }
    }
    this.lastSerializedMapping = JSON.stringify(mapping);
    this.stepPatch.emit({
      config: {
        ...(this.step().config ?? {}),
        mapping,
      },
    });
  }

  private formatMapValue(val: unknown): string {
    if (typeof val === 'string') return val;
    if (val === undefined) return '';
    return JSON.stringify(val);
  }

  private parseMapValue(raw: string): unknown {
    const trimmed = raw.trim();
    if (trimmed === 'true') return true;
    if (trimmed === 'false') return false;
    if (trimmed === 'null') return null;
    if (/^-?(?:0|[1-9]\d*)(?:\.\d+)?$/.test(trimmed)) {
      return Number(trimmed);
    }
    if (
      (trimmed.startsWith('{') && trimmed.endsWith('}')) ||
      (trimmed.startsWith('[') && trimmed.endsWith(']'))
    ) {
      try {
        return JSON.parse(trimmed);
      } catch {
        return raw;
      }
    }
    return raw;
  }

  // endregion

  // region Template Render Config ----------------------------------------------------------------

  protected getTemplateFormat(): 'text' | 'html' {
    return String(this.step().config?.['format'] ?? '').toLowerCase() === 'html' ? 'html' : 'text';
  }

  protected getTemplateOutputField(): string {
    const val = this.step().config?.['outputField'];
    return typeof val === 'string' ? val : 'rendered';
  }

  protected isTemplateParseJson(): boolean {
    return Boolean(this.step().config?.['parseJson']);
  }

  protected getTemplateBody(): string {
    const val = this.step().config?.['template'];
    return typeof val === 'string' ? val : '';
  }

  protected updateTemplateConfigField(
    key: 'template' | 'format' | 'parseJson' | 'outputField',
    value: unknown,
  ): void {
    this.stepPatch.emit({
      config: {
        ...(this.step().config ?? {}),
        [key]: value,
      },
    });
  }

  protected openTemplateJsonEditor(): void {
    const s = this.step();
    this.openJsonModal.emit({
      title: `Template JSON — ${s.id}`,
      value: this.getTemplateBody() || '{}',
      rootObjectOnly: false,
      allowUnquoted: true,
      onSave: (val) => this.updateTemplateConfigField('template', val),
    });
  }

  // endregion
}
