export type Status = 'denied' | 'unknown' | 'verified' | 'needs_review';
export interface Receipt<T = unknown> {
  id: string;
  action: string;
  input: T;
  status: Status;
  reference?: string;
}
export class OlonghonError extends Error {
  readonly status: number;
  constructor(status: number, message: string);
}
export class Olonghon {
  constructor(baseUrl?: string);
  submit<T>(id: string, action: string, input: T): Promise<Receipt<T>>;
  get(id: string): Promise<Receipt>;
  reconcile(id: string): Promise<Receipt>;
}
