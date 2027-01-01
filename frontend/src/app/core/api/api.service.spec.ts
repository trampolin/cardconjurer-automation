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
    artistLine: false,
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

  it('lists projects and unwraps them in server order', () => {
    let got: unknown;
    api.listProjects().subscribe((p) => (got = p));
    const req = http.expectOne('/api/projects');
    expect(req.request.method).toBe('GET');
    const projects = [
      { name: 'b', modifiedAt: '2027-01-02T00:00:00Z' },
      { name: 'a', modifiedAt: '2027-01-01T00:00:00Z' },
    ];
    req.flush({ projects });
    expect(got).toEqual(projects);
  });

  it('opens a project with an encoded name and no body', () => {
    let got: unknown;
    api.openProject('My Deck/é').subscribe((j) => (got = j));
    const req = http.expectOne('/api/projects/My%20Deck%2F%C3%A9/open');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toBeNull();
    const job = makeJob({ id: 'p1' });
    req.flush(job, { status: 202, statusText: 'Accepted' });
    expect(got).toEqual(job);
  });

  it('maps an open error', () => {
    let err: ApiError | undefined;
    api.openProject('x').subscribe({ error: (e: ApiError) => (err = e) });
    http.expectOne('/api/projects/x/open').flush(
      { error: { code: 'job_running', message: 'busy', jobId: 'j1' } },
      { status: 409, statusText: 'Conflict' },
    );
    expect(err?.code).toBe('job_running');
    expect(err?.jobId).toBe('j1');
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
    expect(body.get('artistLine')).toBe('false');
    expect(body.has('bottomText')).toBeTrue();
    expect(body.get('bottomText')).toBe('');
    expect(body.get('cardsFilter')).toBe('A, B');
    expect(body.get('workers')).toBe('3');
    expect(body.has('cardback')).toBeFalse();
    req.flush(makeJob(), { status: 202, statusText: 'Accepted' });
  });

  it('posts artistLine true when checked', () => {
    api.createJob({ ...base, artistLine: true }).subscribe();
    const req = http.expectOne('/api/jobs');
    expect((req.request.body as FormData).get('artistLine')).toBe('true');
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

  it('gets the artwork of a card', () => {
    let got: unknown;
    api.getArtwork('j1', 2).subscribe((a) => (got = a));
    const req = http.expectOne('/api/jobs/j1/cards/2/artwork');
    expect(req.request.method).toBe('GET');
    req.flush({ faces: [{ face: 0, name: 'A', customArtwork: null }] });
    expect(got).toEqual({ faces: [{ face: 0, name: 'A', customArtwork: null }] });
  });

  it('uploads artwork as multipart field artwork', () => {
    let got: unknown;
    api.uploadArtwork('j1', 2, 1, new File(['x'], 'a.png')).subscribe((j) => (got = j));
    const req = http.expectOne('/api/jobs/j1/cards/2/artwork/1');
    expect(req.request.method).toBe('PUT');
    expect((req.request.body as FormData).get('artwork')).toBeInstanceOf(File);
    req.flush(makeJob());
    expect(got).toEqual(makeJob());
  });

  it('clears artwork', () => {
    api.clearArtwork('j1', 2, 0).subscribe();
    const req = http.expectOne('/api/jobs/j1/cards/2/artwork/0');
    expect(req.request.method).toBe('DELETE');
    req.flush(makeJob());
  });

  it('unwraps the printings list', () => {
    let got: unknown;
    api.getPrintings('j1', 0).subscribe((p) => (got = p));
    const req = http.expectOne('/api/jobs/j1/cards/0/printings');
    expect(req.request.method).toBe('GET');
    req.flush({ printings: [] });
    expect(got).toEqual([]);
  });

  it('puts the chosen printing as JSON', () => {
    api.setPrinting('j1', 0, 'm10', '146').subscribe();
    const req = http.expectOne('/api/jobs/j1/cards/0/printing');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ set: 'm10', collectorNumber: '146' });
    req.flush(makeJob());
  });

  it('maps edit errors', () => {
    let err: ApiError | undefined;
    api.setPrinting('j1', 0, 'm10', '1').subscribe({ error: (e) => (err = e) });
    http.expectOne('/api/jobs/j1/cards/0/printing').flush(
      { error: { code: 'busy', message: 'edit in progress', jobId: null } },
      { status: 409, statusText: 'Conflict' },
    );
    expect(err?.code).toBe('busy');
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
