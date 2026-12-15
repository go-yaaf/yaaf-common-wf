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
  stepType: StepTypeCode;
  branch?: string;
  task?: string;
  status: WorkflowStatusCode;
  input?: unknown;
  output?: unknown;
  error?: string;
  retryCount?: number;
  startedOn?: number;
  completedOn?: number;
  durationMs?: number;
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

export interface TaskCatalog {
  tasks: string[];
  stepTypes: Record<string, number>;
  triggerTypes?: Record<string, number>;
  statusCodes: Record<string, number>;
}

export interface EntityResponse<T> {
  code?: number;
  error?: string;
  entity?: T;
}

export interface EntitiesResponse<T> {
  code?: number;
  error?: string;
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
    default:
      return 'UNKNOWN';
  }
}
