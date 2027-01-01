import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, TestRequest, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TestbedHarnessEnvironment } from '@angular/cdk/testing/testbed';
import { MatCheckboxHarness } from '@angular/material/checkbox/testing';
import { MatSelectHarness } from '@angular/material/select/testing';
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

  const PROJECTS = [
    { name: 'zeta', modifiedAt: '2027-01-02T10:00:00Z' },
    { name: 'alpha', modifiedAt: '2026-12-01T10:00:00Z' },
  ];

  function flushProjects(projects = PROJECTS): void {
    http.expectOne('/api/projects').flush({ projects });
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
    flushProjects();
  });
  afterEach(() => http.verify());

  it('keeps the default bottom text when the defaults request fails', () => {
    const fx = TestBed.createComponent(NewRun);
    fx.detectChanges();
    http.expectOne('/api/projects').flush({ projects: [] });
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
    expect(el.querySelector('form mat-label')?.textContent).toContain('Project name');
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

  it('sends artistLine false by default', async () => {
    spyOn(router, 'navigate').and.resolveTo(true);
    type('project', 'deck');
    type('decklist-text', 'x');
    const box = await TestbedHarnessEnvironment.loader(fixture).getHarness(
      MatCheckboxHarness.with({ label: 'Artist line' }),
    );
    expect(await box.isChecked()).toBeFalse();
    const req = submit();
    expect((req.request.body as FormData).get('artistLine')).toBe('false');
    req.flush(makeJob(), { status: 202, statusText: 'Accepted' });
  });

  it('sends artistLine true when the checkbox is checked', async () => {
    spyOn(router, 'navigate').and.resolveTo(true);
    type('project', 'deck');
    type('decklist-text', 'x');
    const box = await TestbedHarnessEnvironment.loader(fixture).getHarness(
      MatCheckboxHarness.with({ label: 'Artist line' }),
    );
    await box.check();
    const req = submit();
    expect((req.request.body as FormData).get('artistLine')).toBe('true');
    req.flush(makeJob(), { status: 202, statusText: 'Accepted' });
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

  describe('open project', () => {
    const select = () => TestbedHarnessEnvironment.loader(fixture).getHarness(MatSelectHarness);

    function fresh(): void {
      fixture = TestBed.createComponent(NewRun);
      el = fixture.nativeElement;
      fixture.detectChanges();
      http.expectOne('/api/defaults').flush({ workers: 4, maxWorkers: 8, bottomText: 'Proxy' });
    }

    it('lists projects in server order with name and date', async () => {
      const s = await select();
      expect(await s.isDisabled()).toBeFalse();
      await s.open();
      const opts = await s.getOptions();
      expect(opts.length).toBe(2);
      const first = await opts[0].getText();
      expect(first).toContain('zeta');
      expect(first).toContain('2027');
      expect(await opts[1].getText()).toContain('alpha');
    });

    it('opens the selected project, disables the select while in flight and navigates', async () => {
      const nav = spyOn(router, 'navigate').and.resolveTo(true);
      const s = await select();
      await s.clickOptions({ text: /alpha/ });
      const req = http.expectOne('/api/projects/alpha/open');
      expect(req.request.method).toBe('POST');
      expect(await s.isDisabled()).toBeTrue();
      expect(q('open-spinner')).not.toBeNull();
      req.flush(makeJob({ id: 'pj1' }), { status: 202, statusText: 'Accepted' });
      expect(nav).toHaveBeenCalledWith(['/jobs', 'pj1']);
    });

    it('shows the running-job link on job_running and resets the selection', async () => {
      const s = await select();
      await s.clickOptions({ text: /zeta/ });
      http.expectOne('/api/projects/zeta/open').flush(
        { error: { code: 'job_running', message: 'Another job is running', jobId: 'j9' } },
        { status: 409, statusText: 'Conflict' },
      );
      fixture.detectChanges();
      expect(q('open-error')?.textContent).toContain('Another job is running');
      expect(q<HTMLAnchorElement>('open-running-link')!.getAttribute('href')).toBe('/jobs/j9');
      expect(await s.isDisabled()).toBeFalse();
      expect(await s.getValueText()).toBe('');
    });

    it('can select the same project again after an error', async () => {
      const nav = spyOn(router, 'navigate').and.resolveTo(true);
      const s = await select();
      await s.clickOptions({ text: /zeta/ });
      http.expectOne('/api/projects/zeta/open').flush(
        { error: { code: 'invalid_decklist', message: 'Bad decklist', jobId: null } },
        { status: 422, statusText: 'Unprocessable' },
      );
      fixture.detectChanges();
      expect(await s.getValueText()).toBe('');
      await s.clickOptions({ text: /zeta/ });
      const req = http.expectOne('/api/projects/zeta/open');
      req.flush(makeJob({ id: 'again' }), { status: 202, statusText: 'Accepted' });
      expect(nav).toHaveBeenCalledWith(['/jobs', 'again']);
    });

    it('shows other open errors', async () => {
      const s = await select();
      await s.clickOptions({ text: /zeta/ });
      http.expectOne('/api/projects/zeta/open').flush(
        { error: { code: 'invalid_decklist', message: 'Bad decklist', jobId: null } },
        { status: 422, statusText: 'Unprocessable' },
      );
      fixture.detectChanges();
      expect(q('open-error')?.textContent).toContain('Bad decklist');
      expect(q('open-running-link')).toBeNull();
    });

    it('reloads the list on not_found and keeps the error shown', async () => {
      const s = await select();
      await s.clickOptions({ text: /zeta/ });
      http.expectOne('/api/projects/zeta/open').flush(
        { error: { code: 'not_found', message: 'Project not found', jobId: null } },
        { status: 404, statusText: 'Not Found' },
      );
      http.expectOne('/api/projects').flush({ projects: [PROJECTS[1]] });
      fixture.detectChanges();
      expect(q('open-error')?.textContent).toContain('Project not found');
      await s.open();
      const opts = await s.getOptions();
      expect(opts.length).toBe(1);
      expect(await opts[0].getText()).toContain('alpha');
    });

    it('shows a hint and a disabled select when there are no projects', async () => {
      fresh();
      http.expectOne('/api/projects').flush({ projects: [] });
      fixture.detectChanges();
      expect(q('projects-empty')?.textContent).toContain('No projects yet');
      expect(await (await select()).isDisabled()).toBeTrue();
    });

    it('shows a load error with Retry, and the form still submits', async () => {
      const nav = spyOn(router, 'navigate').and.resolveTo(true);
      fresh();
      http.expectOne('/api/projects').flush(
        { error: { code: 'internal', message: 'List failed', jobId: null } },
        { status: 500, statusText: 'Server Error' },
      );
      fixture.detectChanges();
      expect(q('projects-error')?.textContent).toContain('List failed');
      expect(await (await select()).isDisabled()).toBeTrue();

      type('project', 'deck');
      type('decklist-text', 'x');
      submit().flush(makeJob({ id: 'n1' }), { status: 202, statusText: 'Accepted' });
      expect(nav).toHaveBeenCalledWith(['/jobs', 'n1']);

      q<HTMLButtonElement>('projects-retry')!.click();
      fixture.detectChanges();
      http.expectOne('/api/projects').flush({ projects: PROJECTS });
      fixture.detectChanges();
      expect(q('projects-error')).toBeNull();
      expect(await (await select()).isDisabled()).toBeFalse();
    });
  });
});
