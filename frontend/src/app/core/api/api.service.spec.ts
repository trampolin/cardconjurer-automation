import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { ApiError, ApiService } from './api.service';
import { CreateJobRequest } from './api.models';
import { makeJob } from './testing';

describe('ApiService', () => {
  let api: ApiService;
  let http: HttpTestingController;

  const base: CreateJobRequest = {
    project: 'deck',
    decklistText: '1,Sol Ring,c21,263',
    skipExisting: true,
    darkTextOnWhite: false,
    modernTap: false,
    bottomText: '',
    cardsFilter: 'A, B',
    workers: 3,
  };

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    api = TestBed.inject(ApiService);
    http = TestBed.inject(HttpTestingController);
  });
  afterEach(() => http.verify());

  it('gets defaults', () => {
    let got: unknown;
    api.defaults().subscribe((d) => (got = d));
    const req = http.expectOne('/api/defaults');
    expect(req.request.method).toBe('GET');
    req.flush({ workers: 8, maxWorkers: 64, bottomText: 'b' });
    expect(got).toEqual({ workers: 8, maxWorkers: 64, bottomText: 'b' });
  });

  it('posts text decklist as multipart with string booleans and empty bottomText', () => {
    api.createJob(base).subscribe();
    const req = http.expectOne('/api/jobs');
    expect(req.request.method).toBe('POST');
    const body = req.request.body as FormData;
    expect(body.get('project')).toBe('deck');
    expect(body.get('decklistText')).toBe('1,Sol Ring,c21,263');
    expect(body.has('decklist')).toBeFalse();
    expect(body.get('skipExisting')).toBe('true');
    expect(body.get('darkTextOnWhite')).toBe('false');
    expect(body.get('modernTap')).toBe('false');
    expect(body.has('bottomText')).toBeTrue();
    expect(body.get('bottomText')).toBe('');
    expect(body.get('cardsFilter')).toBe('A, B');
    expect(body.get('workers')).toBe('3');
    expect(body.has('cardback')).toBeFalse();
    req.flush(makeJob(), { status: 202, statusText: 'Accepted' });
  });

  it('posts a file decklist and cardback, without decklistText', () => {
    const deck = new File(['x'], 'deck.csv');
    const back = new File(['y'], 'back.png');
    api.createJob({ ...base, decklistText: null, decklistFile: deck, cardback: back }).subscribe();
    const body = http.expectOne('/api/jobs').request.body as FormData;
    expect((body.get('decklist') as File).name).toBe('deck.csv');
    expect(body.has('decklistText')).toBeFalse();
    expect((body.get('cardback') as File).name).toBe('back.png');
  });

  it('gets and stops a job', () => {
    api.getJob('a b').subscribe();
    expect(http.expectOne('/api/jobs/a%20b').request.method).toBe('GET');
    api.stopJob('j1').subscribe();
    const req = http.expectOne('/api/jobs/j1/stop');
    expect(req.request.method).toBe('POST');
  });

  it('maps the contract error shape', () => {
    let err: ApiError | undefined;
    api.createJob(base).subscribe({ error: (e) => (err = e) });
    http.expectOne('/api/jobs').flush(
      { error: { code: 'job_running', message: 'busy', jobId: 'j9' } },
      { status: 409, statusText: 'Conflict' },
    );
    expect(err?.code).toBe('job_running');
    expect(err?.message).toBe('busy');
    expect(err?.jobId).toBe('j9');
  });

  it('maps network failures', () => {
    let err: ApiError | undefined;
    api.getJob('x').subscribe({ error: (e) => (err = e) });
    http.expectOne('/api/jobs/x').error(new ProgressEvent('error'));
    expect(err?.code).toBe('network');
  });
});
