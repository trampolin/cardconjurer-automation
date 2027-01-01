import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { DatePipe } from '@angular/common';
import { FormBuilder, FormControl, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { MatProgressSpinnerModule } from '@angular/material/progress-spinner';
import { MatSelectModule } from '@angular/material/select';
import { Router, RouterLink } from '@angular/router';
import { ApiError, ApiService } from '../../core/api/api.service';
import { Project } from '../../core/api/api.models';

const FALLBACK_MAX_WORKERS = 64;

@Component({
  selector: 'app-new-run',
  imports: [
    DatePipe,
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
    MatProgressSpinnerModule,
    MatSelectModule,
  ],
  templateUrl: './new-run.html',
  styleUrl: './new-run.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NewRun {
  private readonly api = inject(ApiService);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly maxWorkers = signal(FALLBACK_MAX_WORKERS);
  protected readonly submitting = signal(false);
  protected readonly error = signal<ApiError | null>(null);
  protected readonly decklistFile = signal<File | null>(null);
  protected readonly cardbackFile = signal<File | null>(null);

  protected readonly projects = signal<Project[]>([]);
  protected readonly projectsLoading = signal(true);
  protected readonly projectsError = signal<ApiError | null>(null);
  protected readonly opening = signal(false);
  protected readonly openError = signal<ApiError | null>(null);
  protected readonly openProjectControl = new FormControl<string | null>({ value: null, disabled: true });

  protected loadProjects(): void {
    this.projectsLoading.set(true);
    this.projectsError.set(null);
    this.api
      .listProjects()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (list) => {
          this.projects.set(list);
          this.projectsLoading.set(false);
          if (list.length > 0) this.openProjectControl.enable({ emitEvent: false });
          else this.openProjectControl.disable({ emitEvent: false });
        },
        error: (e: ApiError) => {
          this.projectsLoading.set(false);
          this.projectsError.set(e);
        },
      });
  }

  protected openSelected(name: string | null): void {
    if (!name || this.opening()) return;
    this.opening.set(true);
    this.openError.set(null);
    this.openProjectControl.disable({ emitEvent: false });
    // Deliberately no takeUntilDestroyed: the job is already started server-side once
    // this request is sent, so navigating to it is intended even if the user left the page.
    this.api.openProject(name).subscribe({
      next: (job) => {
        void this.router.navigate(['/jobs', job.id]);
      },
      error: (e: ApiError) => {
        this.opening.set(false);
        this.openError.set(e);
        this.openProjectControl.setValue(null, { emitEvent: false });
        this.openProjectControl.enable({ emitEvent: false });
        // The folder vanished: refresh the list so the stale entry disappears.
        if (e.code === 'not_found') this.loadProjects();
      },
    });
  }

  protected readonly form = inject(FormBuilder).nonNullable.group({
    project: ['', [Validators.required, Validators.pattern(/.*[\p{L}\p{N}].*/u)]],
    decklistText: [''],
    skipExisting: [false],
    darkTextOnWhite: [false],
    modernTap: [false],
    artistLine: [false],
    bottomText: ['Proxy - not for sale'],
    cardsFilter: [''],
    workers: [1, [Validators.required, Validators.min(1), Validators.max(FALLBACK_MAX_WORKERS), Validators.pattern(/^\d+$/)]],
  });

  private readonly text = toSignal(this.form.controls.decklistText.valueChanges, { initialValue: '' });

  /** Null when exactly one decklist source is given, else the reason. */
  protected readonly decklistProblem = computed<string | null>(() => {
    const hasText = this.text().trim().length > 0;
    const hasFile = this.decklistFile() !== null;
    if (hasText && hasFile) return 'Use either the text or the uploaded file, not both.';
    if (!hasText && !hasFile) return 'Paste a decklist or upload a file.';
    return null;
  });

  constructor() {
    this.loadProjects();
    this.openProjectControl.valueChanges
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((name) => this.openSelected(name));
    this.api
      .defaults()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (d) => {
          this.maxWorkers.set(d.maxWorkers);
          const w = this.form.controls.workers;
          w.setValidators([Validators.required, Validators.min(1), Validators.max(d.maxWorkers), Validators.pattern(/^\d+$/)]);
          w.setValue(d.workers);
          this.form.controls.bottomText.setValue(d.bottomText);
        },
        error: (e: ApiError) => this.error.set(e),
      });
  }

  protected onDecklistFile(event: Event): void {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0] ?? null;
    input.value = '';
    if (!file) return;
    this.decklistFile.set(file);
    const project = this.form.controls.project;
    if (project.value.trim() === '') {
      project.setValue(file.name.replace(/\.[^.]*$/, ''));
    }
  }

  protected clearDecklistFile(): void {
    this.decklistFile.set(null);
  }

  protected onCardbackFile(event: Event): void {
    const input = event.target as HTMLInputElement;
    this.cardbackFile.set(input.files?.[0] ?? null);
    input.value = '';
  }

  protected clearCardback(): void {
    this.cardbackFile.set(null);
  }

  protected canSubmit(): boolean {
    return !this.submitting() && this.form.valid && this.decklistProblem() === null;
  }

  protected submit(): void {
    if (!this.canSubmit()) return;
    const v = this.form.getRawValue();
    const file = this.decklistFile();
    this.submitting.set(true);
    this.error.set(null);
    this.api
      .createJob({
        project: v.project.trim(),
        decklistFile: file,
        decklistText: file ? null : v.decklistText,
        skipExisting: v.skipExisting,
        darkTextOnWhite: v.darkTextOnWhite,
        modernTap: v.modernTap,
        artistLine: v.artistLine,
        bottomText: v.bottomText,
        cardsFilter: v.cardsFilter.trim(),
        workers: v.workers,
        cardback: this.cardbackFile(),
      })
      .subscribe({
        next: (job) => {
          void this.router.navigate(['/jobs', job.id]);
        },
        error: (e: ApiError) => {
          this.submitting.set(false);
          this.error.set(e);
        },
      });
  }
}
