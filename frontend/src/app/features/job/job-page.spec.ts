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
    expect(q('status-list')?.textContent).toContain('rendered');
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

  it('shows results when done: counts, XML link and only available thumbnails', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.detectChanges();
    const cards = [
      makeCard({ index: 0, name: 'Sol Ring', status: 'rendered', imageUrl: '/api/jobs/j1/cards/0/image', thumbnailUrl: '/api/jobs/j1/cards/0/thumbnail' }),
      makeCard({ index: 1, name: 'Broken', status: 'failed', error: 'boom' }),
      makeCard({ index: 2, name: 'Old', status: 'skipped', imageUrl: '/api/jobs/j1/cards/2/image', thumbnailUrl: '/api/jobs/j1/cards/2/thumbnail' }),
    ];
    sources[0].emit(
      'done',
      makeJob({
        state: 'done',
        interrupted: true,
        cards,
        total: 3,
        summary: { rendered: 1, skipped: 1, failed: 1, notProcessed: 0, pending: 0 },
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
    const links = el.querySelectorAll('a.thumb');
    expect(links.length).toBe(2);
    expect(links[0].getAttribute('href')).toBe('/api/jobs/j1/cards/0/image');
    expect(links[0].getAttribute('target')).toBe('_blank');
    const img = links[0].querySelector('img')!;
    expect(img.getAttribute('src')).toBe('/api/jobs/j1/cards/0/thumbnail');
    expect(img.getAttribute('loading')).toBe('lazy');
    expect(links[0].textContent).toContain('Sol Ring');
    expect(q('new-run')?.getAttribute('href')).toBe('/');
  });

  it('shows the XML error and no download link', () => {
    http.expectOne('/api/jobs/j1').flush(
      makeJob({ state: 'done', xml: { written: false, url: null, error: 'disk full' } }),
    );
    fixture.detectChanges();
    expect(q('download-xml')).toBeNull();
    expect(q('xml-error')?.textContent).toContain('disk full');
  });

  it('closes the event source on destroy', () => {
    http.expectOne('/api/jobs/j1').flush(makeJob());
    fixture.destroy();
    expect(sources[0].closed).toBeTrue();
  });
});
