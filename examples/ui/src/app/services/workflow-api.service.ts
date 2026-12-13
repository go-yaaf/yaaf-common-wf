import { Injectable, inject } from '@angular/core';
import { HttpClient, HttpParams } from '@angular/common/http';
import { Observable, map } from 'rxjs';

import {
  ActionResponse,
  EntitiesResponse,
  EntityResponse,
  TaskCatalog,
  WorkflowDefinition,
  WorkflowInstance,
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
      .pipe(map((res) => res.entities ?? []));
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
      .pipe(map((res) => res.entities ?? []));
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
}
