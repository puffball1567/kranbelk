export type Receipt = { id: string; title: string; delivery: 'queued' | 'pending' | 'unknown' };
type Failure = 'signin' | 'forbidden' | 'validation' | 'conflict' | 'missing' | 'load' | 'unknown';
const messages: Record<Failure, string> = {
  signin: 'Sign in to create or view a report.',
  forbidden: 'Access was denied. Check your session and reload before trying again.',
  validation: 'Use a title with 1–80 characters and at most 256 UTF-8 bytes.',
  conflict: 'This save attempt conflicts with an earlier request. Check the saved result.',
  missing: 'This report is unavailable.',
  load: 'The report service could not be loaded.',
  unknown: 'The save result could not be confirmed. Check the saved result before creating another report.',
};
export class ReportError extends Error {
  constructor(public readonly kind: Failure) { super(messages[kind]); }
}
function object(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}
export function validID(value: unknown): value is string {
  return typeof value === 'string' && value.length >= 1 && value.length <= 20 && value[0] !== '0' && !/[^0-9]/.test(value) && BigInt(value) <= 18446744073709551615n;
}
export function validSubmissionKey(value: unknown): value is string {
  return typeof value === 'string' && value.length >= 16 && value.length <= 64 && !/[^A-Za-z0-9_-]/.test(value);
}
function receipt(value: unknown, delivery: Receipt['delivery']): Receipt {
  if (!object(value) || !validID(value.id) || typeof value.title !== 'string' ||
      value.title.length === 0 || new TextEncoder().encode(value.title).length > 256 || value.delivery !== delivery) {
    throw new Error('Invalid receipt');
  }
  return { id: value.id, title: value.title, delivery };
}
function reject(status: number, mutation: boolean): never {
  if (status === 401) throw new ReportError('signin');
  if (status === 403) throw new ReportError('forbidden');
  if (mutation && (status === 400 || status === 422)) throw new ReportError('validation');
  if (mutation && status === 409) throw new ReportError('conflict');
  if (!mutation && status === 404) throw new ReportError('missing');
  throw new ReportError(mutation ? 'unknown' : 'load');
}
export async function loadSession(signal?: AbortSignal): Promise<string> {
  try {
    const response = await fetch('/api/session', { credentials: 'same-origin', cache: 'no-store', signal });
    if (response.status !== 200) reject(response.status, false);
    const value: unknown = await response.json();
    if (!object(value) || typeof value.csrfToken !== 'string' || value.csrfToken.length < 26 || value.csrfToken.length > 128 || /[^A-Za-z0-9_-]/.test(value.csrfToken)) throw new Error('Invalid session');
    return value.csrfToken;
  } catch (error) { throw error instanceof ReportError ? error : new ReportError('load'); }
}
export async function createReport(title: string, token: string, key: string, signal?: AbortSignal): Promise<Receipt> {
  if (!validSubmissionKey(key)) throw new ReportError('unknown');
  try {
    const response = await fetch('/api/reports', {
      method: 'POST', credentials: 'same-origin', cache: 'no-store', signal,
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': token, 'Idempotency-Key': key },
      body: JSON.stringify({ title }),
    });
    if (response.status !== 200 && response.status !== 201 && response.status !== 202) reject(response.status, true);
    return receipt(await response.json(), response.status === 200 ? 'unknown' : response.status === 201 ? 'queued' : 'pending');
  } catch (error) { throw error instanceof ReportError ? error : new ReportError('unknown'); }
}
export async function loadSubmission(key: string, signal?: AbortSignal): Promise<Receipt> {
  if (!validSubmissionKey(key)) throw new ReportError('missing');
  try {
    const response = await fetch('/api/report-submissions/' + key, { credentials: 'same-origin', cache: 'no-store', signal });
    if (response.status !== 200) reject(response.status, false);
    return receipt(await response.json(), 'unknown');
  } catch (error) { throw error instanceof ReportError ? error : new ReportError('load'); }
}
export async function loadReceipt(id: string, signal?: AbortSignal): Promise<Receipt> {
  if (!validID(id)) throw new ReportError('missing');
  try {
    const response = await fetch('/api/reports/' + id, { credentials: 'same-origin', cache: 'no-store', signal });
    if (response.status !== 200) reject(response.status, false);
    const result = receipt(await response.json(), 'unknown');
    if (result.id !== id) throw new Error('Receipt mismatch');
    return result;
  } catch (error) { throw error instanceof ReportError ? error : new ReportError('load'); }
}
