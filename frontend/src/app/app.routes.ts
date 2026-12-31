import { Routes } from '@angular/router';

export const routes: Routes = [
  { path: '', loadComponent: () => import('./features/new-run/new-run').then((m) => m.NewRun) },
  { path: 'jobs/:id', loadComponent: () => import('./features/job/job-page').then((m) => m.JobPage) },
  { path: '**', redirectTo: '' },
];
