import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, catchError, throwError } from 'rxjs';
import {
  ApiErrorBody,
  ApiErrorCode,
  CreateJobRequest,
  Defaults,
  Job,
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
    form.append('bottomText', req.bottomText);
    form.append('cardsFilter', req.cardsFilter);
    form.append('workers', String(req.workers));
    if (req.cardback) {
      form.append('cardback', req.cardback, req.cardback.name);
    }
    return this.http.post<Job>('/api/jobs', form).pipe(this.mapErrors());
  }

  getJob(id: string): Observable<Job> {
    return this.http.get<Job>(`/api/jobs/${encodeURIComponent(id)}`).pipe(this.mapErrors());
  }

  stopJob(id: string): Observable<Job> {
    return this.http
      .post<Job>(`/api/jobs/${encodeURIComponent(id)}/stop`, null)
      .pipe(this.mapErrors());
  }

  private mapErrors<T>() {
    return catchError<T, Observable<never>>((err) => throwError(() => toApiError(err)));
  }
}
