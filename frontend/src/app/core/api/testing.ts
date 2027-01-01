import { CardResult, Job } from './api.models';

export class FakeEventSource {
  closed = false;
  readyState = 0;
  private listeners = new Map<string, ((e: Event) => void)[]>();
  constructor(readonly url: string) {}
  addEventListener(type: string, fn: (e: Event) => void): void {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), fn]);
  }
  close(): void {
    this.closed = true;
  }
  emit(type: string, data?: unknown): void {
    const ev = new MessageEvent(type, { data: JSON.stringify(data) });
    this.listeners.get(type)?.forEach((fn) => fn(ev));
  }
}

export function makeCard(over: Partial<CardResult> = {}): CardResult {
  return {
    index: 0,
    name: 'Llanowar Elves',
    set: '7ed',
    collectorNumber: '253',
    count: 1,
    status: 'pending',
    error: null,
    imageUrl: null,
    thumbnailUrl: null,
    backName: null,
    backImageUrl: null,
    backThumbnailUrl: null,
    ...over,
  };
}

export function makeJob(over: Partial<Job> = {}): Job {
  const cards = over.cards ?? [makeCard({ index: 0 }), makeCard({ index: 1, name: 'Sol Ring' })];
  return {
    id: 'j1',
    project: 'my_deck',
    state: 'running',
    decklistFormat: 'csv',
    resolving: false,
    createdAt: '2026-12-31T10:00:00Z',
    finishedAt: null,
    options: {
      skipExisting: false,
      darkTextOnWhite: false,
      modernTap: false,
      artistLine: false,
      bottomText: 'x',
      cardsFilter: '',
      workers: 2,
      cardback: null,
    },
    total: cards.length,
    summary: { rendered: 0, skipped: 0, failed: 0, notProcessed: 0, pending: cards.length },
    interrupted: false,
    xml: { written: false, url: null, error: null },
    cards,
    ...over,
  };
}
