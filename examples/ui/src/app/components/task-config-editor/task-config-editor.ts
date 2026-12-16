import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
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

  protected readonly messagingHeaders = computed<{ key: string; value: string }[]>(() => {
    const hdrs = this.step().messagingConfig?.headers ?? {};
    return Object.entries(hdrs).map(([key, value]) => ({ key, value }));
  });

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
}
