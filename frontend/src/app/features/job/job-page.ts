import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatButtonModule } from '@angular/material/button';
import { MatExpansionModule } from '@angular/material/expansion';
import { MatProgressBarModule } from '@angular/material/progress-bar';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { CardEvent, Job } from '../../core/api/api.models';
import { ApiError, ApiService } from '../../core/api/api.service';
import { JobEvent, JobEventsService } from '../../core/job-events.service';

@Component({
  selector: 'app-job-page',
  imports: [NgTemplateOutlet, RouterLink, MatButtonModule, MatExpansionModule, MatProgressBarModule],
  templateUrl: './job-page.html',
  styleUrl: './job-page.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class JobPage {
  private readonly api = inject(ApiService);
  private readonly events = inject(JobEventsService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly jobId = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  protected readonly job = signal<Job | null>(null);
  protected readonly notFound = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly connectionLost = signal(false);
  protected readonly gone = signal(false);

  protected readonly done = computed(() => this.job()?.state === 'done');
  protected readonly finished = computed(() => {
    const j = this.job();
    return j ? j.total - j.summary.pending : 0;
  });
  protected readonly percent = computed(() => {
    const j = this.job();
    return j && j.total > 0 ? (this.finished() / j.total) * 100 : 0;
  });
  protected readonly available = computed(() =>
    (this.job()?.cards ?? []).filter(
      (c) => (c.status === 'rendered' || c.status === 'skipped') && c.thumbnailUrl && c.imageUrl,
    ),
  );

  constructor() {
    this.api
      .getJob(this.jobId)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (job) => {
          this.job.set(job);
          this.watch();
        },
        error: (e: ApiError) => {
          if (e.code === 'not_found') this.notFound.set(true);
          else this.error.set(e.message);
        },
      });
  }

  protected stop(): void {
    this.api.stopJob(this.jobId).subscribe({
      next: () => this.job.update((j) => (j && j.state === 'running' ? { ...j, state: 'stopping' } : j)),
      error: (e: ApiError) => this.error.set(e.message),
    });
  }

  private watch(): void {
    this.events
      .watch(this.jobId)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((e) => this.onEvent(e));
  }

  private onEvent(e: JobEvent): void {
    switch (e.type) {
      case 'snapshot':
      case 'done':
        this.connectionLost.set(false);
        this.job.set(e.job);
        break;
      case 'card':
        this.connectionLost.set(false);
        this.applyCard(e.event);
        break;
      case 'error':
        this.connectionLost.set(true);
        break;
      case 'closed':
        this.connectionLost.set(false);
        this.gone.set(true);
        break;
    }
  }

  private applyCard(ev: CardEvent): void {
    this.job.update((j) =>
      j
        ? {
            ...j,
            state: ev.state,
            summary: ev.summary,
            cards: j.cards.map((c) => (c.index === ev.card.index ? ev.card : c)),
          }
        : j,
    );
  }
}
