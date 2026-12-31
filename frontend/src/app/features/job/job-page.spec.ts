import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { EVENT_SOURCE_FACTORY } from '../../core/job-events.service';
import { FakeEventSource, makeCard, makeJob } from '../../core/api/testing';
import { JobPage } from './job-page';

describe('JobPage', () => {
  let fixture: ComponentFixture<JobPage>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let sources: FakeEventSource[];

  const q = (id: string) => el.querySelector(`[data-testid="${id}"]`);

  beforeEach(() => {
    sources = [];
    TestBed.configureTestingModule({
      imports: [JobPage],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { paramMap: convertToParamMap({ id: 'j1' }) } } },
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
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(JobPage);
    el = fixture.nativeElement;
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  it('shows job not found for an unknown id', () => {
    http.expectOne('/api/jobs/j1').flush(
      { error: { code: 'not_found', message: 'no job', jobId: null } },
      { status: 404, statusText: 'Not Found' },
    );
    fixture.detectChanges();
    expect(q('not-found')).not.toBeNull();
    expect(el.querySelector('a[href="/"]')).not.toBeNull();
    expect(sources.length).toBe(0);
  });

  it('shows progress from snapshot and card events', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    expect(sources[0].url).toBe('/api/jobs/j1/events');
    expect(q('progress-text')?.textContent).toContain('0 of 2');

    const job = makeJob();
    const card = makeCard({
      index: 0,
      status: 'rendered',
      imageUrl: '/api/jobs/j1/cards/0/image',
      thumbnailUrl: '/api/jobs/j1/cards/0/thumbnail',
    });
    sources[0].emit('card', {
      card,
      summary: { ...job.summary, rendered: 1, pending: 1 },
      state: 'running',
    });
    fixture.detectChanges();
    expect(q('progress-text')?.textContent).toContain('1 of 2');
    expect(q('status-list')).toBeNull();
    const tiles = el.querySelectorAll('[data-testid="card-tile"]');
    expect(tiles.length).toBe(2);
    expect(tiles[0].getAttribute('data-status')).toBe('rendered');
    expect(tiles[0].querySelector('img')).not.toBeNull();
    expect(tiles[1].getAttribute('data-status')).toBe('pending');
    expect(tiles[1].querySelector('[data-testid="spinner"]')).not.toBeNull();
  });

  it('shows one pending tile with a spinner per card while running', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    const tiles = el.querySelectorAll('[data-testid="card-tile"]');
    expect(tiles.length).toBe(2);
    tiles.forEach((t) => {
      expect(t.getAttribute('data-status')).toBe('pending');
      expect(t.querySelector('[data-testid="spinner"]')).not.toBeNull();
      expect(t.querySelector('img')).toBeNull();
    });
    expect(q('status-list')).toBeNull();
  });

  it('renders each final status with its badge and keeps the grid when done', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    const cards = [
      makeCard({ index: 0, name: 'Sol Ring', status: 'rendered', imageUrl: '/api/jobs/j1/cards/0/image', thumbnailUrl: '/api/jobs/j1/cards/0/thumbnail' }),
      makeCard({ index: 1, name: 'Broken', status: 'failed', error: 'boom' }),
      makeCard({ index: 2, name: 'Old', status: 'skipped', imageUrl: '/api/jobs/j1/cards/2/image', thumbnailUrl: '/api/jobs/j1/cards/2/thumbnail' }),
      makeCard({ index: 3, name: 'Later', status: 'not_processed' }),
    ];
    sources[0].emit(
      'done',
      makeJob({
        state: 'done',
        interrupted: true,
        cards,
        total: 4,
        summary: { rendered: 1, skipped: 1, failed: 1, notProcessed: 1, pending: 0 },
        xml: { written: true, url: '/api/jobs/j1/order.xml', error: null },
      }),
    );
    fixture.detectChanges();
    expect(sources[0].closed).toBeTrue();
    const summary = q('summary')!.textContent!;
    expect(summary).toContain('1 rendered');
    expect(summary).toContain('1 failed');
    expect(summary).toContain('stopped');
    expect(q('download-xml')?.getAttribute('href')).toBe('/api/jobs/j1/order.xml');
    expect(q('new-run')?.getAttribute('href')).toBe('/');
    expect(q('status-list')).toBeNull();

    const tiles = el.querySelectorAll('[data-testid="card-tile"]');
    expect(tiles.length).toBe(4);
    const badge = (i: number) => tiles[i].querySelector('[data-testid="badge"]')?.getAttribute('aria-label');
    expect(badge(0)).toBe('Rendered');
    expect(badge(1)).toBe('Failed');
    expect(badge(2)).toBe('Skipped (already rendered)');
    expect(badge(3)).toBe('Not processed');

    const link = tiles[0].querySelector('a')!;
    expect(link.getAttribute('href')).toBe('/api/jobs/j1/cards/0/image');
    expect(link.getAttribute('target')).toBe('_blank');
    const img = link.querySelector('img')!;
    expect(img.getAttribute('src')).toBe('/api/jobs/j1/cards/0/thumbnail');
    expect(img.getAttribute('loading')).toBe('lazy');
    expect(tiles[0].textContent).toContain('Sol Ring');

    expect(tiles[1].querySelector('[data-testid="card-error"]')?.textContent).toContain('boom');
    expect(tiles[1].querySelector('[data-testid="spinner"]')).toBeNull();
    expect(tiles[3].querySelector('[data-testid="spinner"]')).toBeNull();
    expect(tiles[3].querySelector('.dim')).not.toBeNull();
  });

  it('calls stop', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    (q('stop') as HTMLButtonElement).click();
    const req = http.expectOne('/api/jobs/j1/stop');
    expect(req.request.method).toBe('POST');
    req.flush(makeJob({ state: 'stopping' }), { status: 202, statusText: 'Accepted' });
    fixture.detectChanges();
    expect(q('progress-text')?.textContent).toContain('stopping');
    expect((q('stop') as HTMLButtonElement).disabled).toBeTrue();
  });

  it('keeps the done view when done arrives before the stop response', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    (q('stop') as HTMLButtonElement).click();
    const req = http.expectOne('/api/jobs/j1/stop');
    sources[0].emit('done', makeJob({ state: 'done', total: 2, summary: { rendered: 2, skipped: 0, failed: 0, notProcessed: 0, pending: 0 } }));
    req.flush(makeJob({ state: 'stopping' }), { status: 202, statusText: 'Accepted' });
    fixture.detectChanges();
    expect(q('summary')?.textContent).toContain('2 rendered');
    expect(q('stop')).toBeNull();
  });

  it('shows a terminal message when the event stream is closed for good', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    sources[0].readyState = EventSource.CLOSED;
    sources[0].emit('error');
    fixture.detectChanges();
    expect(q('gone')?.textContent).toContain('no longer known to the server');
    expect(el.querySelector('a[href="/"]')).not.toBeNull();
    expect(el.textContent).not.toContain('trying to reconnect');
  });

  it('shows the XML error and no download link', () => {
    http.expectOne('/api/jobs/j1').flush(
      makeJob({ state: 'done', xml: { written: false, url: null, error: 'disk full' } }),
    );
    fixture.detectChanges();
    expect(q('download-xml')).toBeNull();
    expect(q('xml-error')?.textContent).toContain('disk full');
  });

  describe('grid edge cases', () => {
    const tiles = () => el.querySelectorAll('[data-testid="card-tile"]');
    const load = (job = makeJob()) => {
      http.expectOne('/api/jobs/j1').flush(job);
      fixture.detectChanges();
    };

    it('replaces the tiles on a snapshot after a reconnect', () => {
      load();
      sources[0].emit('snapshot', makeJob({
        total: 3,
        cards: [
          makeCard({ index: 0, name: 'A', status: 'rendered', imageUrl: '/i/0', thumbnailUrl: '/t/0' }),
          makeCard({ index: 1, name: 'B', status: 'failed', error: 'x' }),
          makeCard({ index: 2, name: 'C', status: 'pending' }),
        ],
        summary: { rendered: 1, skipped: 0, failed: 1, notProcessed: 0, pending: 1 },
      }));
      fixture.detectChanges();
      expect(tiles().length).toBe(3);
      expect(Array.from(tiles()).map((t) => t.getAttribute('data-status'))).toEqual(['rendered', 'failed', 'pending']);
      expect(q('progress-text')?.textContent).toContain('2 of 3');
    });

    it('keeps the grid with spinners while stopping', () => {
      load(makeJob({ state: 'stopping' }));
      expect(q('progress-text')?.textContent).toContain('stopping');
      expect(tiles().length).toBe(2);
      tiles().forEach((t) => expect(t.querySelector('[data-testid="spinner"]')).not.toBeNull());
    });

    it('shows no error text for a not_processed card without an error', () => {
      load(makeJob({
        state: 'done',
        cards: [makeCard({ index: 0, status: 'not_processed', error: null })],
        total: 1,
        summary: { rendered: 0, skipped: 0, failed: 0, notProcessed: 1, pending: 0 },
      }));
      expect(q('card-error')).toBeNull();
      expect(q('spinner')).toBeNull();
      expect(q('badge')?.getAttribute('aria-label')).toBe('Not processed');
    });

    it('keeps a long error message in full in the title', () => {
      const msg = 'x'.repeat(500);
      load(makeJob({
        state: 'done',
        cards: [makeCard({ index: 0, status: 'failed', error: msg })],
        total: 1,
        summary: { rendered: 0, skipped: 0, failed: 1, notProcessed: 0, pending: 0 },
      }));
      expect(q('card-error')?.getAttribute('title')).toBe(msg);
      expect(q('card-error')?.textContent).toContain(msg);
    });

    it('turns remaining pending tiles into their final state on done', () => {
      load();
      sources[0].emit('done', makeJob({
        state: 'done',
        interrupted: true,
        cards: [
          makeCard({ index: 0, status: 'rendered', imageUrl: '/i/0', thumbnailUrl: '/t/0' }),
          makeCard({ index: 1, status: 'not_processed' }),
        ],
        summary: { rendered: 1, skipped: 0, failed: 0, notProcessed: 1, pending: 0 },
      }));
      fixture.detectChanges();
      expect(Array.from(tiles()).map((t) => t.getAttribute('data-status'))).toEqual(['rendered', 'not_processed']);
      expect(q('spinner')).toBeNull();
    });

    it('handles an empty cards list', () => {
      load(makeJob({ cards: [], total: 0, state: 'done', summary: { rendered: 0, skipped: 0, failed: 0, notProcessed: 0, pending: 0 } }));
      expect(tiles().length).toBe(0);
      expect(q('summary')).not.toBeNull();
    });

    it('hides the spinner from assistive tech and adds Pending text', () => {
      load(makeJob({
        cards: [
          makeCard({ index: 0, status: 'pending' }),
          makeCard({ index: 1, status: 'failed', error: 'e' }),
        ],
      }));
      expect(q('spinner')?.getAttribute('aria-hidden')).toBe('true');
      expect(q('pending-text')?.textContent).toContain('Pending');
      expect(el.querySelector('[data-testid="grid"] [role="progressbar"]')).toBeNull();
      const badge = q('badge')!;
      expect(badge.getAttribute('role')).toBe('img');
      expect(badge.getAttribute('aria-label')).toBe('Failed');
    });

    it('labels skipped, link and image for assistive tech', () => {
      load(makeJob({
        cards: [
          makeCard({ index: 0, name: 'Sol Ring', status: 'skipped', imageUrl: '/i', thumbnailUrl: '/t' }),
        ],
      }));
      expect(q('badge')?.getAttribute('aria-label')).toBe('Skipped (already rendered)');
      expect(el.querySelector('a.tile')?.getAttribute('aria-label')).toBe('Sol Ring, opens full image in a new tab');
      expect(el.querySelector('a.tile img')?.getAttribute('alt')).toBe('');
    });

    it('shows a placeholder with the checkmark for a rendered card without URLs', () => {
      load(makeJob({ cards: [makeCard({ index: 0, status: 'rendered' })] }));
      expect(el.querySelector('[data-testid="card-tile"] a')).toBeNull();
      expect(el.querySelector('.tile.placeholder')).not.toBeNull();
      expect(q('badge')?.getAttribute('aria-label')).toBe('Rendered');
      expect(q('spinner')).toBeNull();
    });
  });

  it('closes the event source on destroy', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.destroy();
    expect(sources[0].closed).toBeTrue();
  });
});
