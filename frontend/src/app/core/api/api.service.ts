import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, map, throwError } from 'rxjs';
import {
  ApiErrorBody,
  ApiErrorCode,
  CardArtwork,
  Printing,
  PrintingsResponse,
  CreateJobRequest,
  Defaults,
  Job,
  Project,
  ProjectsResponse,
} from './api.models';

/** The contract's error shape, mapped once here. */
export class ApiError extends Error {
  constructor(
    readonly code: ApiErrorCode | 'network',
    message: string,
    readonly jobId: string | null,
    readonly status: number,
  ) {
    super(message);
  }
}

export function toApiError(err: unknown): ApiError {
  if (err instanceof HttpErrorResponse) {
    const body = err.error as Partial<ApiErrorBody> | null;
    if (body && typeof body === 'object' && body.error?.code) {
      return new ApiError(body.error.code, body.error.message, body.error.jobId ?? null, err.status);
    }
    if (err.status === 0) {
      return new ApiError('network', 'Cannot reach the server.', null, 0);
    }
    return new ApiError('internal', `Unexpected server response (${err.status}).`, null, err.status);
  }
  return new ApiError('internal', 'Unexpected error.', null, 0);
}

@Injectable({ providedIn: 'root' })
export class ApiService {
  private readonly http = inject(HttpClient);

  defaults(): Observable<Defaults> {
    return this.http.get<Defaults>('/api/defaults').pipe(this.mapErrors());
  }

  createJob(req: CreateJobRequest): Observable<Job> {
    const form = new FormData();
    form.append('project', req.project);
    if (req.decklistFile) {
      form.append('decklist', req.decklistFile, req.decklistFile.name);
    } else if (req.decklistText != null) {
      form.append('decklistText', req.decklistText);
    }
    form.append('skipExisting', String(req.skipExisting));
    form.append('darkTextOnWhite', String(req.darkTextOnWhite));
    form.append('modernTap', String(req.modernTap));
    form.append('artistLine', String(req.artistLine));
    form.append('bottomText', req.bottomText);
    form.append('cardsFilter', req.cardsFilter);
    form.append('workers', String(req.workers));
    if (req.cardback) {
      form.append('cardback', req.cardback, req.cardback.name);
    }
    return this.http.post<Job>('/api/jobs', form).pipe(this.mapErrors());
  }

  /** Project folders, newest first (server order). */
  listProjects(): Observable<Project[]> {
    return this.http.get<ProjectsResponse>('/api/projects').pipe(
      map((r) => r.projects),
      this.mapErrors(),
    );
  }

  openProject(name: string): Observable<Job> {
    return this.http
      .post<Job>(`/api/projects/${encodeURIComponent(name)}/open`, null)
      .pipe(this.mapErrors());
  }

  getJob(id: string): Observable<Job> {
    return this.http.get<Job>(`/api/jobs/${encodeURIComponent(id)}`).pipe(this.mapErrors());
  }

  stopJob(id: string): Observable<Job> {
    return this.http
      .post<Job>(`/api/jobs/${encodeURIComponent(id)}/stop`, null)
      .pipe(this.mapErrors());
  }

  private cardUrl(jobId: string, index: number): string {
    return `/api/jobs/${encodeURIComponent(jobId)}/cards/${index}`;
  }

  getArtwork(jobId: string, index: number): Observable<CardArtwork> {
    return this.http.get<CardArtwork>(`${this.cardUrl(jobId, index)}/artwork`).pipe(this.mapErrors());
  }

  uploadArtwork(jobId: string, index: number, face: number, file: File): Observable<Job> {
    const form = new FormData();
    form.append('artwork', file, file.name);
    return this.http
      .put<Job>(`${this.cardUrl(jobId, index)}/artwork/${face}`, form)
      .pipe(this.mapErrors());
  }

  clearArtwork(jobId: string, index: number, face: number): Observable<Job> {
    return this.http.delete<Job>(`${this.cardUrl(jobId, index)}/artwork/${face}`).pipe(this.mapErrors());
  }

  getPrintings(jobId: string, index: number): Observable<Printing[]> {
    return this.http.get<PrintingsResponse>(`${this.cardUrl(jobId, index)}/printings`).pipe(
      map((r) => r.printings),
      this.mapErrors(),
    );
  }

  setPrinting(jobId: string, index: number, set: string, collectorNumber: string): Observable<Job> {
    return this.http
      .put<Job>(`${this.cardUrl(jobId, index)}/printing`, { set, collectorNumber })
      .pipe(this.mapErrors());
  }

  private mapErrors<T>() {
    return catchError<T, Observable<never>>((err) => throwError(() => toApiError(err)));
  }
}
