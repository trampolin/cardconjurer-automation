import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, TestRequest, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { makeJob } from '../../core/api/testing';
import { NewRun } from './new-run';

describe('NewRun', () => {
  let fixture: ComponentFixture<NewRun>;
  let http: HttpTestingController;
  let el: HTMLElement;
  let router: Router;

  const q = <T extends HTMLElement>(id: string) => el.querySelector(`[data-testid="${id}"]`) as T | null;

  function type(id: string, value: string): void {
    const input = q<HTMLInputElement>(id)!;
    input.value = value;
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  function pickFile(id: string, file: File): void {
    const input = q<HTMLInputElement>(id)!;
    const dt = new DataTransfer();
    dt.items.add(file);
    input.files = dt.files;
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
  }

  function flushDefaults(): void {
    http.expectOne('/api/defaults').flush({ workers: 4, maxWorkers: 8, bottomText: 'Proxy' });
    fixture.detectChanges();
  }

  const runButton = () => q<HTMLButtonElement>('run')!;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [NewRun],
      providers: [provideHttpClient(), provideHttpClientTesting(), provideRouter([])],
    });
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    fixture = TestBed.createComponent(NewRun);
    el = fixture.nativeElement;
    fixture.detectChanges();
    flushDefaults();
  });
  afterEach(() => http.verify());

  it('keeps the default bottom text when the defaults request fails', () => {
    const fx = TestBed.createComponent(NewRun);
    fx.detectChanges();
    http.expectOne('/api/defaults').flush(
      { error: { code: 'internal', message: 'boom', jobId: null } },
      { status: 500, statusText: 'Server Error' },
    );
    fx.detectChanges();
    expect((fx.nativeElement as HTMLElement).querySelector<HTMLInputElement>('[data-testid="bottom-text"]')!.value).toBe(
      'Proxy - not for sale',
    );
  });

  it('prefills workers and bottom text from defaults', () => {
    expect(q<HTMLInputElement>('workers')!.value).toBe('4');
    expect(q<HTMLInputElement>('bottom-text')!.value).toBe('Proxy');
  });

  it('disables RUN until project and exactly one decklist source are given', () => {
    expect(runButton().disabled).toBeTrue();
    type('project', 'deck');
    expect(runButton().disabled).toBeTrue();
    type('decklist-text', '1,Sol Ring,c21,263');
    expect(runButton().disabled).toBeFalse();
    pickFile('decklist-file', new File(['x'], 'other.csv'));
    expect(q('decklist-problem')?.textContent).toContain('not both');
    expect(runButton().disabled).toBeTrue();
  });

  it('labels the decklist field, hints both formats and accepts .csv and .txt', () => {
    expect(el.querySelector('mat-label')?.textContent).toContain('Project name');
    expect(el.textContent).toContain('Decklist');
    expect(el.textContent).not.toContain('Decklist (CSV)');
    expect(el.textContent).toContain('oldest printing');
    expect(el.textContent).toContain('Upload file');
    const accept = q<HTMLInputElement>('decklist-file')!.getAttribute('accept')!;
    expect(accept).toContain('.csv');
    expect(accept).toContain('.txt');
    expect(accept).toContain('text/plain');
  });

  it('rejects workers outside 1..maxWorkers', () => {
    type('project', 'deck');
    type('decklist-text', 'x');
    type('workers', '9');
    expect(runButton().disabled).toBeTrue();
    type('workers', '0');
    expect(runButton().disabled).toBeTrue();
    type('workers', '8');
    expect(runButton().disabled).toBeFalse();
  });

  it('prefills the project from the file name only when empty and allows clearing', () => {
    pickFile('decklist-file', new File(['x'], 'My Deck.csv'));
    expect(q<HTMLInputElement>('project')!.value).toBe('My Deck');
    expect(q('decklist-file-name')?.textContent).toContain('My Deck.csv');
    pickFile('decklist-file', new File(['x'], 'second.csv'));
    expect(q<HTMLInputElement>('project')!.value).toBe('My Deck');
    (el.querySelector('button[aria-label="Remove decklist file"]') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(q('decklist-file-name')).toBeNull();
  });

  function submit(): TestRequest {
    runButton().click();
    fixture.detectChanges();
    return http.expectOne('/api/jobs');
  }

  it('submits the file as decklist and navigates to the job', () => {
    const nav = spyOn(router, 'navigate').and.resolveTo(true);
    pickFile('decklist-file', new File(['x'], 'deck.csv'));
    pickFile('cardback-file', new File(['y'], 'back.png'));
    const req = submit();
    const body = req.request.body as FormData;
    expect(body.has('decklist')).toBeTrue();
    expect(body.has('decklistText')).toBeFalse();
    expect(body.get('bottomText')).toBe('Proxy');
    expect(body.get('workers')).toBe('4');
    expect(body.has('cardback')).toBeTrue();
    expect(runButton().disabled).toBeTrue();
    req.flush(makeJob({ id: 'abc' }), { status: 202, statusText: 'Accepted' });
    expect(nav).toHaveBeenCalledWith(['/jobs', 'abc']);
  });

  it('submits the text as decklistText', () => {
    spyOn(router, 'navigate').and.resolveTo(true);
    type('project', 'deck');
    type('decklist-text', '1,Sol Ring,c21,263');
    const body = submit().request.body as FormData;
    expect(body.get('decklistText')).toBe('1,Sol Ring,c21,263');
    expect(body.has('decklist')).toBeFalse();
  });

  it('shows the job_running message with a link to the running job', () => {
    type('project', 'deck');
    type('decklist-text', 'x');
    submit().flush(
      { error: { code: 'job_running', message: 'Another job is running', jobId: 'j7' } },
      { status: 409, statusText: 'Conflict' },
    );
    fixture.detectChanges();
    expect(q('error')?.textContent).toContain('Another job is running');
    expect(q<HTMLAnchorElement>('running-link')!.getAttribute('href')).toBe('/jobs/j7');
    expect(runButton().disabled).toBeFalse();
  });
});
