import { Injectable, InjectionToken, inject } from '@angular/core';
import { Observable } from 'rxjs';
import { CardEvent, Job } from './api/api.models';

export type EventSourceFactory = (url: string) => EventSource;

export const EVENT_SOURCE_FACTORY = new InjectionToken<EventSourceFactory>('EVENT_SOURCE_FACTORY', {
  providedIn: 'root',
  factory: () => (url: string) => new EventSource(url),
});

export type JobEvent =
  | { type: 'snapshot'; job: Job }
  | { type: 'resolved'; job: Job }
  | { type: 'card'; event: CardEvent }
  | { type: 'done'; job: Job }
  | { type: 'error' }
  | { type: 'closed' };

@Injectable({ providedIn: 'root' })
export class JobEventsService {
  private readonly factory = inject(EVENT_SOURCE_FACTORY);

  /**
   * Streams the job events. Completes after `done`; unsubscribing closes the
   * EventSource. A recoverable connection error is emitted as `{type: 'error'}`
   * and the browser's automatic reconnect (which resyncs via `snapshot`) is left
   * alone. If the browser gives up (`readyState === CLOSED`, e.g. 404 after a
   * server restart), a terminal `{type: 'closed'}` is emitted and the stream
   * completes.
   */
  watch(jobId: string): Observable<JobEvent> {
    return new Observable<JobEvent>((subscriber) => {
      const es = this.factory(`/api/jobs/${encodeURIComponent(jobId)}/events`);
      const parse = (e: Event): unknown => JSON.parse((e as MessageEvent<string>).data);
      es.addEventListener('snapshot', (e) =>
        subscriber.next({ type: 'snapshot', job: parse(e) as Job }),
      );
      es.addEventListener('resolved', (e) =>
        subscriber.next({ type: 'resolved', job: parse(e) as Job }),
      );
      es.addEventListener('card', (e) =>
        subscriber.next({ type: 'card', event: parse(e) as CardEvent }),
      );
      es.addEventListener('done', (e) => {
        subscriber.next({ type: 'done', job: parse(e) as Job });
        es.close();
        subscriber.complete();
      });
      es.addEventListener('error', () => {
        if (es.readyState === EventSource.CLOSED) {
          // The browser gave up (e.g. 404 after a server restart): terminal.
          subscriber.next({ type: 'closed' });
          subscriber.complete();
        } else {
          subscriber.next({ type: 'error' });
        }
      });
      return () => es.close();
    });
  }
}
