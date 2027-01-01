import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  Signal,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MAT_DIALOG_DATA, MatDialogModule } from '@angular/material/dialog';
import { MatIconModule } from '@angular/material/icon';
import { MatProgressSpinnerModule } from '@angular/material/progress-spinner';
import { Subscription, of, switchMap, timer } from 'rxjs';
import { CardArtwork, Job, Printing } from '../../../core/api/api.models';
import { ApiError, ApiService } from '../../../core/api/api.service';

/** Wait after a navigation step before asking for printings (each one is a Scryfall search). */
const NAV_DEBOUNCE_MS = 150;

export interface CardDialogData {
  /** The page's job; the dialog follows it. */
  job: Signal<Job | null>;
  /** `CardResult.index` of the card to show first. */
  index: number;
  /** Called with the `Job` returned by an edit. */
  jobChange: (job: Job) => void;
}

@Component({
  selector: 'app-card-dialog',
  imports: [MatDialogModule, MatButtonModule, MatIconModule, MatProgressSpinnerModule],
  templateUrl: './card-dialog.html',
  styleUrl: './card-dialog.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown)': 'onKey($event)' },
})
export class CardDialog {
  private readonly api = inject(ApiService);
  private readonly data = inject<CardDialogData>(MAT_DIALOG_DATA);

  protected readonly position = signal(this.data.index);
  protected readonly job = this.data.job;
  protected readonly card = computed(() => this.job()?.cards[this.position()] ?? null);

  private readonly navigable = computed(
    () => (this.job()?.cards ?? []).filter((c) => !!c.imageUrl).map((c) => c.index),
  );
  protected readonly prevIndex = computed(() => {
    const list = this.navigable();
    const at = list.indexOf(this.position());
    return at > 0 ? list[at - 1] : null;
  });
  protected readonly nextIndex = computed(() => {
    const list = this.navigable();
    const at = list.indexOf(this.position());
    return at >= 0 && at < list.length - 1 ? list[at + 1] : null;
  });

  protected readonly artwork = signal<CardArtwork | null>(null);
  protected readonly artworkError = signal<string | null>(null);
  protected readonly printings = signal<Printing[] | null>(null);
  protected readonly printingsLoading = signal(false);
  protected readonly printingsError = signal<string | null>(null);
  protected readonly editing = signal(false);
  protected readonly editError = signal<string | null>(null);

  protected readonly jobDone = computed(() => this.job()?.state === 'done');
  protected readonly editable = computed(() => this.jobDone() && !this.editing());
  protected readonly hasCustom = computed(() => !!this.artwork()?.faces.some((f) => f.customArtwork));

  private navigated = false;
  private artworkSub = Subscription.EMPTY;
  private printingsSub = Subscription.EMPTY;

  constructor() {
    inject(DestroyRef).onDestroy(() => {
      this.artworkSub.unsubscribe();
      this.printingsSub.unsubscribe();
    });
    effect(() => {
      const i = this.position();
      untracked(() => this.load(i, this.navigated ? NAV_DEBOUNCE_MS : 0));
    });
  }

  protected go(index: number | null): void {
    if (index === null) return;
    this.editError.set(null);
    this.navigated = true;
    this.position.set(index);
  }

  protected onKey(e: KeyboardEvent): void {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    const t = e.target as HTMLElement | null;
    if (t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)) {
      return;
    }
    e.preventDefault();
    this.go(e.key === 'ArrowLeft' ? this.prevIndex() : this.nextIndex());
  }

  protected year(p: Printing): string {
    return p.releasedAt.slice(0, 4);
  }

  protected reloadPrintings(): void {
    this.loadPrintings(this.position());
  }

  protected choose(p: Printing): void {
    const c = this.card();
    if (!c || !this.editable()) return;
    this.edit(this.api.setPrinting(this.job()!.id, c.index, p.set, p.collectorNumber));
  }

  protected upload(face: number, ev: Event): void {
    const input = ev.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    const c = this.card();
    if (!file || !c || !this.editable()) return;
    this.edit(this.api.uploadArtwork(this.job()!.id, c.index, face, file));
  }

  protected clear(face: number): void {
    const c = this.card();
    if (!c || !this.editable()) return;
    this.edit(this.api.clearArtwork(this.job()!.id, c.index, face));
  }

  private edit(call: ReturnType<ApiService['setPrinting']>): void {
    const at = this.position();
    this.editing.set(true);
    this.editError.set(null);
    call.subscribe({
      next: (job) => {
        this.editing.set(false);
        this.data.jobChange(job);
        if (this.position() === at) this.load(at);
      },
      error: (e: ApiError) => {
        this.editing.set(false);
        this.editError.set(e.message);
        // Files may have changed even though the render failed.
        if (e.code === 'render_failed' && this.position() === at) this.loadArtwork(at);
      },
    });
  }

  private load(index: number, delayMs = 0): void {
    this.artwork.set(null);
    this.printings.set(null);
    this.artworkError.set(null);
    this.printingsError.set(null);
    this.printingsLoading.set(false);
    this.artworkSub.unsubscribe();
    this.printingsSub.unsubscribe();
    if (!this.job()?.cards[index]?.imageUrl) return;
    this.loadArtwork(index);
    this.loadPrintings(index, delayMs);
  }

  private loadArtwork(index: number): void {
    this.artworkSub.unsubscribe();
    this.artworkSub = this.api.getArtwork(this.job()!.id, index).subscribe({
      next: (a) => this.artwork.set(a),
      error: (e: ApiError) => this.artworkError.set(e.message),
    });
  }

  private loadPrintings(index: number, delayMs = 0): void {
    this.printingsSub.unsubscribe();
    this.printingsLoading.set(true);
    this.printingsError.set(null);
    const id = this.job()!.id;
    // A short delay on navigation: skipping through cards must not send one Scryfall search per card.
    const start$ = delayMs > 0 ? timer(delayMs) : of(0);
    this.printingsSub = start$.pipe(switchMap(() => this.api.getPrintings(id, index))).subscribe({
      next: (p) => {
        this.printings.set(p);
        this.printingsLoading.set(false);
      },
      error: (e: ApiError) => {
        this.printingsError.set(e.message);
        this.printingsLoading.set(false);
      },
    });
  }
}
