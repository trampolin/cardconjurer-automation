import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal, WritableSignal } from '@angular/core';
import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { MAT_DIALOG_DATA, MatDialogRef } from '@angular/material/dialog';
import { CardArtwork, Job, Printing } from '../../../core/api/api.models';
import { makeCard, makeJob } from '../../../core/api/testing';
import { CardDialog, CardDialogData } from './card-dialog';

const rendered = (i: number, over = {}) =>
  makeCard({ index: i, name: `C${i}`, status: 'rendered', imageUrl: `/i/${i}`, thumbnailUrl: `/t/${i}`, ...over });

const printing = (over: Partial<Printing> = {}): Printing => ({
  set: 'm10',
  setName: 'Magic 2010',
  collectorNumber: '146',
  releasedAt: '2009-07-17',
  artist: 'Rob Alexander',
  imageUrl: 'https://cards.scryfall.io/normal/front/a.jpg',
  backImageUrl: null,
  current: false,
  ...over,
});

describe('CardDialog', () => {
  let fixture: ComponentFixture<CardDialog>;
  let http: HttpTestingController;
  let job: WritableSignal<Job | null>;
  let changed: Job[];
  let el: HTMLElement;

  const q = (id: string) => el.querySelector(`[data-testid="${id}"]`);
  const qa = (id: string) => Array.from(el.querySelectorAll(`[data-testid="${id}"]`));
  const btn = (id: string) => q(id) as HTMLButtonElement;

  function open(j: Job, index: number) {
    job = signal<Job | null>(j);
    changed = [];
    const data: CardDialogData = { job, index, jobChange: (x) => changed.push(x) };
    TestBed.configureTestingModule({
      imports: [CardDialog],
      providers: [
        provideHttpClient(),
        provideHttpClientTesting(),
        { provide: MAT_DIALOG_DATA, useValue: data },
        { provide: MatDialogRef, useValue: { close: () => {} } },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(CardDialog);
    el = fixture.nativeElement;
    fixture.detectChanges();
  }

  function answer(
    index: number,
    artwork: CardArtwork = { faces: [{ face: 0, name: `C${index}`, customArtwork: null }] },
    printings: Printing[] = [printing()],
    debounced = false,
  ) {
    if (debounced) tick(150);
    http.expectOne(`/api/jobs/j1/cards/${index}/artwork`).flush(artwork);
    http.expectOne(`/api/jobs/j1/cards/${index}/printings`).flush({ printings });
    fixture.detectChanges();
  }

  const doneJob = (cards = [rendered(0), rendered(1), rendered(2)]) =>
    makeJob({ state: 'done', cards, total: cards.length });

  afterEach(() => http.verify());

  describe('request cancelling', () => {
    it('cancels superseded requests and sends printings only for the last card', fakeAsync(() => {
      open(doneJob(), 0);
      answer(0);
      btn('next').click();
      fixture.detectChanges();
      const art1 = http.expectOne('/api/jobs/j1/cards/1/artwork');
      btn('next').click();
      fixture.detectChanges();
      expect(art1.cancelled).toBeTrue();
      http.expectNone('/api/jobs/j1/cards/1/printings');
      tick(150);
      http.expectNone('/api/jobs/j1/cards/1/printings');
      http.expectOne('/api/jobs/j1/cards/2/artwork').flush({ faces: [] });
      http.expectOne('/api/jobs/j1/cards/2/printings').flush({ printings: [printing()] });
      fixture.detectChanges();
      expect(qa('version').length).toBe(1);
    }));

    it('cancels a printings request still in flight when navigating on', fakeAsync(() => {
      open(doneJob(), 0);
      http.expectOne('/api/jobs/j1/cards/0/artwork').flush({ faces: [] });
      const p0 = http.expectOne('/api/jobs/j1/cards/0/printings');
      btn('next').click();
      fixture.detectChanges();
      expect(p0.cancelled).toBeTrue();
      answer(1, undefined, undefined, true);
    }));

    it('cancels pending requests when the dialog closes', () => {
      open(doneJob(), 0);
      const a = http.expectOne('/api/jobs/j1/cards/0/artwork');
      const p = http.expectOne('/api/jobs/j1/cards/0/printings');
      fixture.destroy();
      expect(a.cancelled).toBeTrue();
      expect(p.cancelled).toBeTrue();
    });

    it('resets the spinner when navigating to a card without image', fakeAsync(() => {
      open(doneJob(), 0);
      http.expectOne('/api/jobs/j1/cards/0/artwork').flush({ faces: [] });
      http.expectOne('/api/jobs/j1/cards/0/printings');
      fixture.detectChanges();
      expect(q('printings-loading')).not.toBeNull();
      btn('next').click();
      job.set(doneJob([rendered(0), makeCard({ index: 1, status: 'failed' }), rendered(2)]));
      fixture.detectChanges();
      expect(q('printings-loading')).toBeNull();
      expect(q('printings-error')).toBeNull();
      tick(150);
    }));
  });

  describe('navigation', () => {
    it('steps with buttons and skips cards without image, disabled at the ends', fakeAsync(() => {
      open(doneJob([rendered(0), makeCard({ index: 1, status: 'failed' }), rendered(2)]), 0);
      answer(0);
      expect(q('title')?.textContent).toContain('C0');
      expect(btn('prev').disabled).toBeTrue();
      expect(btn('next').disabled).toBeFalse();

      btn('next').click();
      fixture.detectChanges();
      answer(2, undefined, undefined, true);
      expect(q('title')?.textContent).toContain('C2');
      expect(q('front-image')?.getAttribute('src')).toBe('/i/2');
      expect(btn('next').disabled).toBeTrue();
      expect(btn('prev').disabled).toBeFalse();

      btn('prev').click();
      fixture.detectChanges();
      answer(0, undefined, undefined, true);
      expect(q('title')?.textContent).toContain('C0');
    }));

    it('steps with arrow keys, not beyond the ends and not from inputs', fakeAsync(() => {
      open(doneJob(), 1);
      answer(1);
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight' }));
      fixture.detectChanges();
      answer(2, undefined, undefined, true);
      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight' }));
      fixture.detectChanges();
      expect(q('title')?.textContent).toContain('C2');

      const input = document.createElement('input');
      document.body.appendChild(input);
      input.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
      input.remove();
      fixture.detectChanges();
      expect(q('title')?.textContent).toContain('C2');

      document.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft' }));
      fixture.detectChanges();
      answer(1, undefined, undefined, true);
      expect(q('title')?.textContent).toContain('C1');
    }));
  });

  it('shows front and back side by side for a double-faced card', () => {
    open(doneJob([rendered(0, { backName: 'Back', backImageUrl: '/b/0', backThumbnailUrl: '/bt/0' })]), 0);
    answer(0);
    expect(q('front-image')?.getAttribute('src')).toBe('/i/0');
    expect(q('back-image')?.getAttribute('src')).toBe('/b/0');
    expect(el.querySelector('.faces.dfc')).not.toBeNull();
  });

  it('omits set and number in the title when they are null', () => {
    open(doneJob([rendered(0, { set: null, collectorNumber: null })]), 0);
    answer(0);
    expect(q('title')?.textContent).not.toContain('null');
    expect(el.querySelector('.set')).toBeNull();
  });

  it('lists versions, highlights the current one and switches on click', () => {
    open(doneJob([rendered(0)]), 0);
    answer(0, undefined, [printing({ current: true }), printing({ set: 'lea', collectorNumber: '9', releasedAt: '1993-08-05', artist: 'X' })]);
    const tiles = qa('version') as HTMLButtonElement[];
    expect(tiles.length).toBe(2);
    expect(tiles[0].classList).toContain('current');
    expect(tiles[1].classList).not.toContain('current');
    expect(tiles[1].textContent).toContain('LEA #9 · 1993 · X');
    expect(tiles[1].querySelector('img')?.getAttribute('loading')).toBe('lazy');
    expect(q('no-versions')).toBeNull();

    tiles[1].click();
    fixture.detectChanges();
    expect(q('editing')).not.toBeNull();
    const req = http.expectOne('/api/jobs/j1/cards/0/printing');
    expect(req.request.method).toBe('PUT');
    expect(req.request.body).toEqual({ set: 'lea', collectorNumber: '9' });
    const updated = doneJob([rendered(0, { set: 'lea', collectorNumber: '9', imageUrl: '/i/0?v=2' })]);
    req.flush(updated);
    expect(changed).toEqual([updated]);
    job.set(updated);
    answer(0);
    expect(q('editing')).toBeNull();
    expect(q('front-image')?.getAttribute('src')).toBe('/i/0?v=2');
  });

  it('says there are no other versions for a one-element list', () => {
    open(doneJob([rendered(0)]), 0);
    answer(0);
    expect(q('no-versions')).not.toBeNull();
  });

  it('shows a printings error with Retry', () => {
    open(doneJob([rendered(0)]), 0);
    http.expectOne('/api/jobs/j1/cards/0/artwork').flush({ faces: [] });
    http.expectOne('/api/jobs/j1/cards/0/printings').flush(
      { error: { code: 'scryfall_unavailable', message: 'Scryfall is down', jobId: null } },
      { status: 502, statusText: 'Bad Gateway' },
    );
    fixture.detectChanges();
    expect(q('printings-error')?.textContent).toContain('Scryfall is down');
    btn('retry').click();
    fixture.detectChanges();
    expect(q('printings-loading')).not.toBeNull();
    http.expectOne('/api/jobs/j1/cards/0/printings').flush({ printings: [printing(), printing({ set: 'x' })] });
    fixture.detectChanges();
    expect(q('printings-error')).toBeNull();
    expect(qa('version').length).toBe(2);
  });

  describe('custom artwork', () => {
    const faces = (custom: string | null): CardArtwork => ({ faces: [{ face: 0, name: 'C0', customArtwork: custom }] });

    it('shows Scryfall art without Clear, uploads a file as multipart', () => {
      open(doneJob([rendered(0)]), 0);
      answer(0, faces(null));
      expect(q('artwork-source')?.textContent).toContain('Scryfall art');
      expect(q('clear')).toBeNull();
      expect(q('custom-hint')).toBeNull();

      const input = q('file-input') as HTMLInputElement;
      const dt = new DataTransfer();
      dt.items.add(new File(['x'], 'mine.png', { type: 'image/png' }));
      input.files = dt.files;
      input.dispatchEvent(new Event('change'));
      const req = http.expectOne('/api/jobs/j1/cards/0/artwork/0');
      expect(req.request.method).toBe('PUT');
      expect((req.request.body as FormData).get('artwork')).toBeInstanceOf(File);
      const updated = doneJob([rendered(0, { imageUrl: '/i/0?v=2' })]);
      req.flush(updated);
      expect(changed).toEqual([updated]);
      answer(0, faces('C0.png'));
      expect(q('artwork-source')?.textContent).toContain('C0.png');
      expect(q('custom-hint')).not.toBeNull();
    });

    it('clears custom artwork', () => {
      open(doneJob([rendered(0)]), 0);
      answer(0, faces('C0.png'));
      btn('clear').click();
      const req = http.expectOne('/api/jobs/j1/cards/0/artwork/0');
      expect(req.request.method).toBe('DELETE');
      req.flush(doneJob([rendered(0)]));
      expect(changed.length).toBe(1);
      answer(0, faces(null));
      expect(q('clear')).toBeNull();
    });
  });

  it('disables edits while the job is running and follows live updates', () => {
    open(makeJob({ state: 'running', cards: [rendered(0)], total: 1 }), 0);
    answer(0, { faces: [{ face: 0, name: 'C0', customArtwork: 'C0.png' }] });
    expect(q('edit-disabled-hint')).not.toBeNull();
    expect(btn('upload').disabled).toBeTrue();
    expect(btn('clear').disabled).toBeTrue();
    expect((qa('version')[0] as HTMLButtonElement).disabled).toBeTrue();
    (qa('version')[0] as HTMLButtonElement).click();

    job.set(makeJob({ state: 'done', cards: [rendered(0)], total: 1 }));
    fixture.detectChanges();
    expect(q('edit-disabled-hint')).toBeNull();
    expect(btn('upload').disabled).toBeFalse();
  });

  it('disables edits while one is in flight', () => {
    open(doneJob([rendered(0)]), 0);
    answer(0, { faces: [{ face: 0, name: 'C0', customArtwork: 'C0.png' }] });
    btn('clear').click();
    fixture.detectChanges();
    expect(btn('upload').disabled).toBeTrue();
    expect(btn('clear').disabled).toBeTrue();
    http.expectOne('/api/jobs/j1/cards/0/artwork/0').flush(doneJob([rendered(0)]));
    answer(0);
  });

  it('shows edit errors in the modal', () => {
    open(doneJob([rendered(0)]), 0);
    answer(0);
    (qa('version')[0] as HTMLButtonElement).click();
    http.expectOne('/api/jobs/j1/cards/0/printing').flush(
      { error: { code: 'job_outdated', message: 'A later run rewrote the CSV', jobId: null } },
      { status: 409, statusText: 'Conflict' },
    );
    fixture.detectChanges();
    expect(q('edit-error')?.textContent).toContain('A later run rewrote the CSV');
    expect(q('editing')).toBeNull();
    expect(changed.length).toBe(0);
  });
});
