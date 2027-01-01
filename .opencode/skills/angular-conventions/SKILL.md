---
name: angular-conventions
description: Angular 20 + Angular Material conventions for the cardconjurer-automation web UI in frontend/ - standalone components, signals, inject(), new control flow, typed reactive forms, Material 3 theming, the typed API service against docs/api.md, job progress via Server-Sent Events, image previews of rendered cards, and Karma/Jasmine unit tests. Use when writing, reviewing or testing anything under frontend/.
---

# Angular conventions

Stack (from `frontend/package.json`): Angular 20.0, Angular Material/CDK 20, RxJS 7.8,
zone.js 0.15, TypeScript 5.8, Karma + Jasmine. Build with `@angular/build:application`.
Use context7 for current API docs; Angular changes quickly.

Product context: the Go backend renders 7th edition proxy cards natively
(`pkg/render`), writes an MPC Autofill XML order and later print-ready PDF sheets.
The UI lets the user provide a decklist and artworks, pick render options, start a
job, follow progress, preview the rendered cards and download results. The UI is an
early scaffold (backlog "Web UI"); `docs/api.md` is the contract and is written by the
orchestrator before frontend work starts.

## Structure

```
frontend/src/app/
  app.ts, app.config.ts, app.routes.ts
  core/api/            api.service.ts, api.models.ts (types mirror docs/api.md)
  core/                cross-cutting services (e.g. job-events.service.ts)
  components/          shared presentational components (base-layout, ...)
  features/<feature>/  routed feature components (wizard and its steps)
```

The existing `components/wizard*` and `components/base-layout` may stay; new feature
code goes under `features/`. File naming follows the Angular 20 style already in use:
`wizard.ts`, `wizard.html`, `wizard.scss`, `wizard.spec.ts`, class `Wizard`.

## Components

- Standalone (default in v20; do not add `standalone: true`).
- `inject()` instead of constructor injection.
- State in `signal()`, derived state in `computed()`, side effects in `effect()` only
  when needed. Inputs and outputs via `input()`, `input.required()`, `output()`,
  `model()`; no `@Input`/`@Output` decorators in new code.
- Templates use `@if`, `@for (x of xs; track x.id)`, `@switch`, `@defer`; no
  `*ngIf`/`*ngFor`.
- `changeDetection: ChangeDetectionStrategy.OnPush` for new components.
- Typed reactive forms (`FormBuilder.nonNullable`), validators matching the error
  messages shown. A stepper step's `[stepControl]` is bound to its form so "Next" is
  blocked when invalid (`linear` stepper).
- Keep components thin; HTTP and orchestration live in services.

## Material

- Import individual Material components or modules per component.
- Theme: currently the prebuilt `azure-blue` in `angular.json` build styles (tests use
  `cyan-orange`; align them). For customization, switch to a Sass theme with
  `mat.theme(...)` in `styles.scss` and use `--mat-sys-*` tokens in component styles.
- Use `mat-stepper` for the wizard, `mat-progress-bar` for job progress,
  `mat-table` or `mat-list` for card status, `MatSnackBar` for errors,
  `mat-slide-toggle` / `mat-checkbox` for render options.
- Keep component styles under the budgets in `angular.json` (4 kB warning per
  component). The initial bundle is already near the 500 kB budget: lazy-load routes.

## API access

- One `ApiService` (`providedIn: 'root'`) with one method per endpoint in
  `docs/api.md`, returning typed `Observable`s. Types in `api.models.ts` mirror the
  contract field by field. If the contract lacks something, stop and report.
- `provideHttpClient(withFetch())` in `app.config.ts`. Base URL is relative (`/api/...`);
  in dev use `proxy.conf.json` (`ng serve --proxy-config`) to forward `/api` to the
  Go server on `:8080`, so no CORS config is needed in production.
- File uploads via `FormData` (decklist file (CSV or name list), artwork PNGs), with upload progress
  through `reportProgress: true, observe: 'events'` if the UI shows it.
- Job progress: `EventSource` on the SSE endpoint defined in `docs/api.md`, wrapped
  in a service that exposes a signal or Observable. Close the `EventSource` on
  completion, error and destroy (`DestroyRef`). The stream also sends `resolved`
  (full `Job`) once after the lookup phase of every job (oldest-printing lookup of a
  name list and/or the stamp check, which may change `set` / `collectorNumber` of
  CSV rows too); the page replaces its job with it like `snapshot`. While
  `Job.resolving` is true (at the start of every job, CSV jobs included) the job page
  shows "Looking up printings on Scryfall…" and an indeterminate progress bar;
  `CardResult.set` / `collectorNumber` may be `null` until then (never render "null").
- Rendered card previews: rendered PNGs are 1644 x 2244 with black bleed; show them
  scaled down (`loading="lazy"`, fixed aspect ratio 2.74 / 3.74), optionally cropped
  to the card without bleed. Use the URLs from the contract; never build paths.
  Clicking a job-page tile opens `CardDialog` (`features/job/card-dialog`), a
  `MatDialog` that reads the page's job signal and reports edit responses through
  `jobChange`; see `docs/api.md` "Card modal (job page)".
- Calls that trigger Scryfall searches on the server (card printings) are cancelled
  when superseded (unsubscribe, not just ignore the result) and debounced about
  150 ms on navigation, so stepping through cards does not queue searches.
- Errors: map the contract's error shape to a user-facing message once, in the
  service or an interceptor.

## Testing

- Every component and service has a spec that tests behavior; replace generator
  placeholder specs (`should create` only) when you touch a file. `app.spec.ts`
  currently asserts the starter heading and must be fixed.
- `TestBed.configureTestingModule({ imports: [Comp], providers: [provideHttpClient(), provideHttpClientTesting(), provideNoopAnimations()] })`.
- HTTP: `HttpTestingController`, assert method, URL and body against `docs/api.md`,
  `httpMock.verify()` in `afterEach`.
- SSE: wrap `EventSource` creation in an injectable factory so tests can provide a fake.
- Dialogs: content lives in the CDK overlay; call `TestBed.inject(ApplicationRef).tick()`
  to update it, and close open dialogs with `MatDialog.closeAll()` after each spec.
- Prefer querying the DOM by role, text or `data-testid` over CSS internals of
  Material components; use Material component harnesses (`@angular/cdk/testing`)
  for Material interactions.
- Run from `frontend/`, one command per call:
  `npm test -- --watch=false --browsers=ChromeHeadless`, then `npm run build`. Do not
  use `npx` (it downloads packages from npm when `node_modules` is missing).
