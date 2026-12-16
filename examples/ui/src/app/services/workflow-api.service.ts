import { Injectable, inject } from '@angular/core';
import { HttpClient, HttpParams } from '@angular/common/http';
import { Observable, map } from 'rxjs';

import {
  ActionResponse,
  DebugSnapshot,
  DebugStepRequest,
  EntitiesResponse,
  EntityResponse,
  StartDebugRequest,
  TaskCatalog,
  WorkflowDefinition,
  WorkflowInstance,
  WorkflowTemplate,
} from '../models/workflow.models';

@Injectable({ providedIn: 'root' })
export class WorkflowApiService {
  private readonly http = inject(HttpClient);
  private readonly baseUrl =
    typeof window !== 'undefined' && window.location.port === '4200'
      ? 'http://localhost:8080/api/v1'
      : '/api/v1';

  getCatalog(): Observable<TaskCatalog> {
    return this.http.get<TaskCatalog>(`${this.baseUrl}/tasks`);
  }

  listWorkflows(search = ''): Observable<WorkflowDefinition[]> {
    let params = new HttpParams();
    if (search) {
      params = params.set('search', search);
    }
    return this.http
      .get<EntitiesResponse<WorkflowDefinition>>(`${this.baseUrl}/workflows`, { params })
      .pipe(map((res) => res.list ?? res.entities ?? []));
  }

  getWorkflow(id: string): Observable<WorkflowDefinition> {
    return this.http
      .get<EntityResponse<WorkflowDefinition>>(`${this.baseUrl}/workflows/${encodeURIComponent(id)}`)
      .pipe(
        map((res) => {
          if (!res.entity) {
            throw new Error(res.error || 'Workflow not found');
          }
          return res.entity;
        }),
      );
  }

  createWorkflow(def: WorkflowDefinition): Observable<WorkflowDefinition> {
    return this.http
      .post<EntityResponse<WorkflowDefinition>>(`${this.baseUrl}/workflows`, def)
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Failed to create workflow');
          }
          return res.entity;
        }),
      );
  }

  updateWorkflow(id: string, def: WorkflowDefinition): Observable<WorkflowDefinition> {
    return this.http
      .put<EntityResponse<WorkflowDefinition>>(
        `${this.baseUrl}/workflows/${encodeURIComponent(id)}`,
        def,
      )
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Failed to update workflow');
          }
          return res.entity;
        }),
      );
  }

  deleteWorkflow(id: string): Observable<ActionResponse> {
    return this.http.delete<ActionResponse>(
      `${this.baseUrl}/workflows/${encodeURIComponent(id)}`,
    );
  }

  validateWorkflow(def: WorkflowDefinition): Observable<ActionResponse> {
    return this.http.post<ActionResponse>(`${this.baseUrl}/workflows/validate`, def);
  }

  runWorkflow(id: string, input: unknown): Observable<WorkflowInstance> {
    return this.http
      .post<EntityResponse<WorkflowInstance>>(
        `${this.baseUrl}/workflows/${encodeURIComponent(id)}/run`,
        input ?? {},
      )
      .pipe(
        map((res) => {
          if (!res.entity) {
            throw new Error(res.error || 'Workflow run failed');
          }
          return res.entity;
        }),
      );
  }

  listInstances(workflowId = ''): Observable<WorkflowInstance[]> {
    let params = new HttpParams();
    if (workflowId) {
      params = params.set('workflowId', workflowId);
    }
    return this.http
      .get<EntitiesResponse<WorkflowInstance>>(`${this.baseUrl}/instances`, { params })
      .pipe(map((res) => res.list ?? res.entities ?? []));
  }

  getInstance(id: string): Observable<WorkflowInstance> {
    return this.http
      .get<EntityResponse<WorkflowInstance>>(`${this.baseUrl}/instances/${encodeURIComponent(id)}`)
      .pipe(
        map((res) => {
          if (!res.entity) {
            throw new Error(res.error || 'Instance not found');
          }
          return res.entity;
        }),
      );
  }

  startDebug(req: StartDebugRequest): Observable<DebugSnapshot> {
    return this.http
      .post<EntityResponse<DebugSnapshot>>(`${this.baseUrl}/debug`, req)
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Failed to start debug session');
          }
          return res.entity;
        }),
      );
  }

  getDebugSession(id: string): Observable<DebugSnapshot> {
    return this.http
      .get<EntityResponse<DebugSnapshot>>(`${this.baseUrl}/debug/${encodeURIComponent(id)}`)
      .pipe(
        map((res) => {
          if (!res.entity) {
            throw new Error(res.error || 'Debug session not found');
          }
          return res.entity;
        }),
      );
  }

  stepDebug(id: string, req: DebugStepRequest = {}): Observable<DebugSnapshot> {
    return this.http
      .post<EntityResponse<DebugSnapshot>>(
        `${this.baseUrl}/debug/${encodeURIComponent(id)}/step`,
        req,
      )
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Debug step failed');
          }
          return res.entity;
        }),
      );
  }

  continueDebug(id: string): Observable<DebugSnapshot> {
    return this.http
      .post<EntityResponse<DebugSnapshot>>(
        `${this.baseUrl}/debug/${encodeURIComponent(id)}/continue`,
        {},
      )
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Debug continue failed');
          }
          return res.entity;
        }),
      );
  }

  updateDebugBreakpoints(id: string, breakpoints: string[]): Observable<DebugSnapshot> {
    return this.http
      .put<EntityResponse<DebugSnapshot>>(
        `${this.baseUrl}/debug/${encodeURIComponent(id)}/breakpoints`,
        { breakpoints },
      )
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Update breakpoints failed');
          }
          return res.entity;
        }),
      );
  }

  stopDebug(id: string): Observable<DebugSnapshot> {
    return this.http
      .delete<EntityResponse<DebugSnapshot>>(`${this.baseUrl}/debug/${encodeURIComponent(id)}`)
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Stop debug failed');
          }
          return res.entity;
        }),
      );
  }

  listTemplates(category = '', vendor = '', search = ''): Observable<WorkflowTemplate[]> {
    let params = new HttpParams();
    if (category) {
      params = params.set('category', category);
    }
    if (vendor) {
      params = params.set('vendor', vendor);
    }
    if (search) {
      params = params.set('search', search);
    }
    return this.http
      .get<EntitiesResponse<WorkflowTemplate>>(`${this.baseUrl}/templates`, { params })
      .pipe(map((res) => res.list ?? res.entities ?? []));
  }

  getTemplate(id: string): Observable<WorkflowTemplate> {
    return this.http
      .get<EntityResponse<WorkflowTemplate>>(`${this.baseUrl}/templates/${encodeURIComponent(id)}`)
      .pipe(
        map((res) => {
          if (!res.entity) {
            throw new Error(res.error || 'Template not found');
          }
          return res.entity;
        }),
      );
  }

  createTemplate(tmpl: WorkflowTemplate): Observable<WorkflowTemplate> {
    return this.http
      .post<EntityResponse<WorkflowTemplate>>(`${this.baseUrl}/templates`, tmpl)
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Failed to create template');
          }
          return res.entity;
        }),
      );
  }

  updateTemplate(id: string, tmpl: WorkflowTemplate): Observable<WorkflowTemplate> {
    return this.http
      .put<EntityResponse<WorkflowTemplate>>(
        `${this.baseUrl}/templates/${encodeURIComponent(id)}`,
        tmpl,
      )
      .pipe(
        map((res) => {
          if (res.error || !res.entity) {
            throw new Error(res.error || 'Failed to update template');
          }
          return res.entity;
        }),
      );
  }

  deleteTemplate(id: string): Observable<ActionResponse> {
    return this.http.delete<ActionResponse>(
      `${this.baseUrl}/templates/${encodeURIComponent(id)}`,
    );
  }

  getTemplateImageUrl(id: string): string {
    return `${this.baseUrl}/templates/${encodeURIComponent(id)}/image`;
  }
}
