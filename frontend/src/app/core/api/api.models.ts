// Types mirror docs/api.md field by field.

export interface Defaults {
  workers: number;
  maxWorkers: number;
  bottomText: string;
}

export type JobState = 'running' | 'stopping' | 'done';

export type CardStatus = 'pending' | 'rendered' | 'skipped' | 'failed' | 'not_processed';

export interface JobOptions {
  skipExisting: boolean;
  darkTextOnWhite: boolean;
  modernTap: boolean;
  artistLine: boolean;
  bottomText: string | null;
  cardsFilter: string;
  workers: number;
  cardback: string | null;
}

export interface Summary {
  rendered: number;
  skipped: number;
  failed: number;
  notProcessed: number;
  pending: number;
}

export interface XmlInfo {
  written: boolean;
  url: string | null;
  error: string | null;
}

export interface CardResult {
  index: number;
  name: string;
  set: string | null;
  collectorNumber: string | null;
  count: number;
  status: CardStatus;
  error: string | null;
  imageUrl: string | null;
  thumbnailUrl: string | null;
  backName: string | null;
  backImageUrl: string | null;
  backThumbnailUrl: string | null;
}

export interface Job {
  id: string;
  project: string;
  state: JobState;
  decklistFormat: 'csv' | 'names';
  resolving: boolean;
  createdAt: string;
  finishedAt: string | null;
  options: JobOptions;
  total: number;
  summary: Summary;
  interrupted: boolean;
  xml: XmlInfo;
  cards: CardResult[];
}

export interface CardEvent {
  card: CardResult;
  summary: Summary;
  state: JobState;
}

export type ApiErrorCode =
  | 'invalid_request'
  | 'invalid_project'
  | 'invalid_decklist'
  | 'invalid_option'
  | 'invalid_cardback'
  | 'payload_too_large'
  | 'not_found'
  | 'job_running'
  | 'job_not_running'
  | 'invalid_artwork'
  | 'invalid_printing'
  | 'busy'
  | 'job_outdated'
  | 'render_failed'
  | 'scryfall_unavailable'
  | 'internal';

export interface FaceArtwork {
  face: number;
  name: string;
  customArtwork: string | null;
}

export interface CardArtwork {
  faces: FaceArtwork[];
}

export interface Printing {
  set: string;
  setName: string;
  collectorNumber: string;
  releasedAt: string;
  artist: string;
  imageUrl: string;
  backImageUrl: string | null;
  current: boolean;
}

export interface Project {
  name: string;
  modifiedAt: string;
}

export interface ProjectsResponse {
  projects: Project[];
}

export interface PrintingsResponse {
  printings: Printing[];
}

export interface ApiErrorBody {
  error: { code: ApiErrorCode; message: string; jobId: string | null };
}

/** Request for POST /api/jobs. Exactly one of decklistFile / decklistText is sent. */
export interface CreateJobRequest {
  project: string;
  decklistFile?: File | null;
  decklistText?: string | null;
  skipExisting: boolean;
  darkTextOnWhite: boolean;
  modernTap: boolean;
  artistLine: boolean;
  bottomText: string;
  cardsFilter: string;
  workers: number;
  cardback?: File | null;
}
