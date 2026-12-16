export const STEP_TYPE = {
  UNDEFINED: 0,
  TASK: 1,
  FORK: 2,
  JOIN: 3,
  INITIAL: 4,
  FINAL: 5,
} as const;

export type StepTypeCode = (typeof STEP_TYPE)[keyof typeof STEP_TYPE];

export const TRIGGER_TYPE = {
  UNDEFINED: 0,
  MANUAL: 1,
  ENTITY_CHANGE: 2,
  TIME: 3,
} as const;

export type TriggerTypeCode = (typeof TRIGGER_TYPE)[keyof typeof TRIGGER_TYPE];

export const WORKFLOW_STATUS = {
  UNDEFINED: 0,
  PENDING: 1,
  RUNNING: 2,
  COMPLETED: 3,
  FAILED: 4,
  CANCELED: 5,
  PAUSED: 6,
} as const;

export type WorkflowStatusCode = (typeof WORKFLOW_STATUS)[keyof typeof WORKFLOW_STATUS];

export type HttpVerb = 'GET' | 'POST' | 'PUT' | 'DELETE';

export type JoinMode = 'ALL' | 'ANY';

export interface HttpTaskConfig {
  verb: HttpVerb;
  endpoint: string;
  headers?: Record<string, string>;
  body?: string;
  timeoutSec?: number;
  failOnErrorStatus?: boolean;
}

export interface SmtpTaskConfig {
  host: string;
  port?: number;
  user?: string;
  password?: string;
  useTls?: boolean;
  insecureSkipVerify?: boolean;
  from: string;
  to: string[];
  cc?: string[];
  bcc?: string[];
  subject: string;
  body?: string;
  contentType?: string;
}

export type MessagingPattern = 'PUBLISH' | 'PUSH';

export interface MessagingTaskConfig {
  pattern?: MessagingPattern;
  topic: string;
  opCode?: number;
  addressee?: string;
  sessionId?: string;
  headers?: Record<string, string>;
  payload?: string;
}

export type DbDriver = 'yaaf' | 'postgres' | 'sqlite';
export type DbOperation = 'QUERY' | 'EXEC';

export interface DbTaskConfig {
  driver?: DbDriver;
  dsn?: string;
  operation?: DbOperation;
  query: string;
  params?: string[];
  singleRow?: boolean;
  failOnEmpty?: boolean;
  timeoutSec?: number;
}

export type CacheOperation = 'GET' | 'SET' | 'SETNX' | 'DELETE' | 'EXISTS' | 'HGET' | 'HSET' | 'HDEL';

export interface CacheTaskConfig {
  operation: CacheOperation;
  key: string;
  field?: string;
  value?: string;
  ttlSec?: number;
  failOnMiss?: boolean;
}

export type AiProvider = 'openai' | 'gemini' | 'anthropic' | 'ollama';

export interface AiTaskConfig {
  provider?: AiProvider;
  endpoint?: string;
  apiKey?: string;
  model: string;
  systemPrompt?: string;
  userPrompt: string;
  temperature?: number;
  maxTokens?: number;
  jsonResponse?: boolean;
  timeoutSec?: number;
}

export interface StringTuple {
  key: string;
  value: string;
}

export interface NodePosition {
  x: number;
  y: number;
}

export interface StepDefinition {
  id: string;
  name?: string;
  type: StepTypeCode;
  task?: string;
  trigger?: TriggerTypeCode;
  failFast?: boolean;
  joinMode?: JoinMode;
  delayMs?: number;
  timeoutMs?: number;
  maxRetries?: number;
  retryDelayMs?: number;
  httpConfig?: HttpTaskConfig;
  smtpConfig?: SmtpTaskConfig;
  messagingConfig?: MessagingTaskConfig;
  dbConfig?: DbTaskConfig;
  cacheConfig?: CacheTaskConfig;
  aiConfig?: AiTaskConfig;
  config?: Record<string, unknown>;
  setContext?: Record<string, unknown>;
}

export interface Transition {
  from: string;
  to: string;
  condition?: string;
  isDefault?: boolean;
}

export interface WorkflowDefinition {
  id: string;
  createdOn?: number;
  updatedOn?: number;
  flag?: number;
  props?: Record<string, unknown>;
  name: string;
  version?: string;
  description?: string;
  startStepId: string;
  config?: StringTuple[];
  context?: Record<string, unknown>;
  steps: StepDefinition[];
  transitions?: Transition[];
}

export interface StepInstance {
  stepId: string;
  stepName?: string;
  stepType: StepTypeCode;
  branch?: string;
  task?: string;
  status: WorkflowStatusCode;
  input?: unknown;
  output?: unknown;
  variables?: Record<string, unknown>;
  contextBefore?: Record<string, unknown>;
  context?: Record<string, unknown>;
  nextStepId?: string;
  mocked?: boolean;
  error?: string;
  retryCount?: number;
  startedOn?: number;
  completedOn?: number;
  durationMs?: number;
}

export interface DebugPausedStep {
  stepId: string;
  stepName?: string;
  stepType: StepTypeCode;
  branch?: string;
  task?: string;
  input?: unknown;
  workflowConfig?: Record<string, unknown>;
  stepConfig?: Record<string, unknown>;
  mergedConfig?: Record<string, unknown>;
  resolvedPreview?: Record<string, unknown>;
  context?: Record<string, unknown>;
}

export interface DebugSnapshot {
  sessionId: string;
  workflowId: string;
  status: WorkflowStatusCode;
  breakpoints?: string[];
  pausedStep?: DebugPausedStep;
  waitingCount?: number;
  instance: WorkflowInstance;
}

export interface StartDebugRequest {
  workflowId?: string;
  definition?: WorkflowDefinition;
  input?: unknown;
  breakpoints?: string[];
  runToBreakpoint?: boolean;
}

export interface DebugStepRequest {
  input?: unknown;
  context?: Record<string, unknown>;
  mockOutput?: unknown;
  hasMock?: boolean;
}

export interface WorkflowInstance {
  id: string;
  workflowId: string;
  workflowVersion?: string;
  status: WorkflowStatusCode;
  input?: unknown;
  output?: unknown;
  error?: string;
  context?: Record<string, unknown>;
  steps: StepInstance[];
  startedOn?: number;
  completedOn?: number;
}

export type TemplateCategory = 'Event' | 'Alert' | 'Insight' | 'Action';

export const TEMPLATE_CATEGORIES: readonly TemplateCategory[] = [
  'Event',
  'Alert',
  'Insight',
  'Action',
];

export interface WorkflowTemplate {
  id: string;
  createdOn?: number;
  updatedOn?: number;
  props?: Record<string, unknown>;
  name: string;
  version?: string;
  description?: string;
  category: TemplateCategory;
  vendor?: string;
  sampleInput?: string;
  startStepId: string;
  config?: StringTuple[];
  context?: Record<string, unknown>;
  steps: StepDefinition[];
  transitions?: Transition[];
}

export interface TaskCatalog {
  tasks: string[];
  stepTypes: Record<string, number>;
  triggerTypes?: Record<string, number>;
  statusCodes: Record<string, number>;
  templateCategories?: string[];
}

export interface EntityResponse<T> {
  code?: number;
  error?: string;
  entity?: T;
}

export interface EntitiesResponse<T> {
  code?: number;
  error?: string;
  list?: T[];
  entities?: T[];
  page?: number;
  size?: number;
  total?: number;
}

export interface ActionResponse {
  code?: number;
  error?: string;
  key?: string;
  data?: string;
}

export interface PaletteItem {
  label: string;
  type: StepTypeCode;
  task?: string;
  trigger?: TriggerTypeCode;
  category: 'lifecycle' | 'control' | 'builtin' | 'custom';
  badge: string;
}

export function stepTypeLabel(code: StepTypeCode): string {
  switch (code) {
    case STEP_TYPE.TASK:
      return 'TASK';
    case STEP_TYPE.FORK:
      return 'FORK';
    case STEP_TYPE.JOIN:
      return 'JOIN';
    case STEP_TYPE.INITIAL:
      return 'INITIAL';
    case STEP_TYPE.FINAL:
      return 'FINAL';
    default:
      return 'UNKNOWN';
  }
}

export function triggerTypeLabel(code?: TriggerTypeCode): string {
  switch (code) {
    case TRIGGER_TYPE.ENTITY_CHANGE:
      return 'Change';
    case TRIGGER_TYPE.TIME:
      return 'Time';
    case TRIGGER_TYPE.MANUAL:
    default:
      return 'Start';
  }
}

export function statusLabel(code: WorkflowStatusCode): string {
  switch (code) {
    case WORKFLOW_STATUS.PENDING:
      return 'PENDING';
    case WORKFLOW_STATUS.RUNNING:
      return 'RUNNING';
    case WORKFLOW_STATUS.COMPLETED:
      return 'COMPLETED';
    case WORKFLOW_STATUS.FAILED:
      return 'FAILED';
    case WORKFLOW_STATUS.CANCELED:
      return 'CANCELED';
    case WORKFLOW_STATUS.PAUSED:
      return 'PAUSED';
    default:
      return 'UNKNOWN';
  }
}
