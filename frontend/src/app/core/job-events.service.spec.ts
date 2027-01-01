import { TestBed } from '@angular/core/testing';
import { EVENT_SOURCE_FACTORY, JobEvent, JobEventsService } from './job-events.service';
import { FakeEventSource, makeJob } from './api/testing';

describe('JobEventsService', () => {
  let sources: FakeEventSource[];
  let service: JobEventsService;

  beforeEach(() => {
    sources = [];
    TestBed.configureTestingModule({
      providers: [
        {
          provide: EVENT_SOURCE_FACTORY,
          useValue: (url: string) => {
            const s = new FakeEventSource(url);
            sources.push(s);
            return s as unknown as EventSource;
          },
        },
      ],
    });
    service = TestBed.inject(JobEventsService);
  });

  it('parses snapshot, card and done, then closes and completes', () => {
    const got: JobEvent[] = [];
    let completed = false;
    service.watch('j1').subscribe({ next: (e) => got.push(e), complete: () => (completed = true) });
    expect(sources[0].url).toBe('/api/jobs/j1/events');
    const job = makeJob();
    sources[0].emit('snapshot', job);
    sources[0].emit('card', { card: job.cards[0], summary: job.summary, state: 'running' });
    expect(sources[0].closed).toBeFalse();
    sources[0].emit('done', { ...job, state: 'done' });
    expect(got.map((e) => e.type)).toEqual(['snapshot', 'card', 'done']);
    expect(sources[0].closed).toBeTrue();
    expect(completed).toBeTrue();
  });

  it('parses the resolved event with the full job and keeps the stream open', () => {
    const got: JobEvent[] = [];
    service.watch('j1').subscribe((e) => got.push(e));
    const job = makeJob({ decklistFormat: 'names', resolving: false });
    sources[0].emit('resolved', job);
    expect(got).toEqual([{ type: 'resolved', job }]);
    expect(sources[0].closed).toBeFalse();
  });

  it('emits a terminal closed event and completes when the browser gives up', () => {
    const got: JobEvent[] = [];
    let completed = false;
    service.watch('j1').subscribe({ next: (e) => got.push(e), complete: () => (completed = true) });
    sources[0].readyState = EventSource.CLOSED;
    sources[0].emit('error');
    expect(got).toEqual([{ type: 'closed' }]);
    expect(completed).toBeTrue();
    expect(sources[0].closed).toBeTrue();
  });

  it('emits error events and closes on unsubscribe', () => {
    const got: JobEvent[] = [];
    const sub = service.watch('j1').subscribe((e) => got.push(e));
    sources[0].emit('error');
    expect(got).toEqual([{ type: 'error' }]);
    sub.unsubscribe();
    expect(sources[0].closed).toBeTrue();
  });
});
