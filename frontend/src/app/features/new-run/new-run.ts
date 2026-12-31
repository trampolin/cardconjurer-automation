import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { MatButtonModule } from '@angular/material/button';
import { MatCheckboxModule } from '@angular/material/checkbox';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatIconModule } from '@angular/material/icon';
import { MatInputModule } from '@angular/material/input';
import { Router, RouterLink } from '@angular/router';
import { ApiError, ApiService } from '../../core/api/api.service';

const FALLBACK_MAX_WORKERS = 64;

@Component({
  selector: 'app-new-run',
  imports: [
    ReactiveFormsModule,
    RouterLink,
    MatButtonModule,
    MatCheckboxModule,
    MatFormFieldModule,
    MatIconModule,
    MatInputModule,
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

  protected readonly form = inject(FormBuilder).nonNullable.group({
    project: ['', [Validators.required, Validators.pattern(/.*[\p{L}\p{N}].*/u)]],
    decklistText: [''],
    skipExisting: [false],
    darkTextOnWhite: [false],
    modernTap: [false],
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
    if (!hasText && !hasFile) return 'Paste a decklist or upload a CSV file.';
    return null;
  });

  constructor() {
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
