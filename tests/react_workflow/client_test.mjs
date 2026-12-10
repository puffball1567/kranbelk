import assert from 'node:assert/strict';
import { pathToFileURL } from 'node:url';
const { loadSession, createReport, loadReceipt, validID, validSubmissionKey, loadSubmission, ReportError } = await import(pathToFileURL(process.argv[2]));
const originalFetch = globalThis.fetch;
const token = 'a'.repeat(32);
const key = 'operation-'.repeat(4);
const maximum = '18446744073709551615';
const response = (status, value) => new Response(JSON.stringify(value), { status });
let calls = [];
function mock(run) { calls = []; globalThis.fetch = async (...args) => { calls.push(args); return run(...args); }; }
async function rejects(run, kind) {
  await assert.rejects(run, error => error instanceof ReportError && error.kind === kind && !error.message.includes('private-'));
}
try {
  assert(validID(maximum));
  assert(validSubmissionKey(key));
  for (const value of ['', 'short', 'x'.repeat(65), 'x'.repeat(16) + ',', 'x'.repeat(16) + '\n', null]) assert(!validSubmissionKey(value));
  for (const value of [0, 1, '0', '01', '-1', '1\n', '18446744073709551616', '1/'.repeat(30), null]) assert(!validID(value));
  mock(() => response(200, { csrfToken: token }));
  assert.equal(await loadSession(), token);
  assert.equal(calls[0][1].credentials, 'same-origin');
  for (const [status, kind] of [[401, 'signin'], [403, 'forbidden'], [500, 'load']]) {
    mock(() => response(status, { error: 'private-backend-detail' })); await rejects(loadSession, kind);
  }
  mock(() => response(200, { csrfToken: 'private-invalid' })); await rejects(loadSession, 'load');
  mock(() => response(201, { id: maximum, title: '<img src=x>', delivery: 'queued' }));
  const created = await createReport('  keep spaces  ', token, key);
  assert.equal(created.id, maximum);
  assert.equal(calls.length, 1);
  assert.equal(calls[0][0], '/api/reports');
  assert.equal(calls[0][1].headers['X-CSRF-Token'], token);
  assert.equal(calls[0][1].headers['Idempotency-Key'], key);
  assert.equal(calls[0][1].headers['Content-Type'], 'application/json');
  assert.equal(calls[0][1].credentials, 'same-origin');
  assert.equal(calls[0][1].body, JSON.stringify({ title: '  keep spaces  ' }));
  mock(() => response(202, { id: '2', title: 'Pending', delivery: 'pending' }));
  assert.equal((await createReport('Pending', token, key)).delivery, 'pending');
  for (const [status, kind] of [[400, 'validation'], [422, 'validation'], [401, 'signin'], [403, 'forbidden'], [409, 'conflict'], [500, 'unknown'], [503, 'unknown']]) {
    mock(() => response(status, { error: 'private-server-detail' }));
    await rejects(() => createReport('Title', token, key), kind); assert.equal(calls.length, 1);
  }
  for (const value of [{ id: 9007199254740992, title: 'Title', delivery: 'queued' },
    { id: '2', title: 'Title', delivery: 'pending' }, { id: '2', title: 'x'.repeat(257), delivery: 'queued' }]) {
    mock(() => response(201, value)); await rejects(() => createReport('Title', token, key), 'unknown');
  }
  mock(() => new Response('not JSON', { status: 201 })); await rejects(() => createReport('Title', token, key), 'unknown');
  mock(() => { throw new Error('private-network-error'); });
  await rejects(() => createReport('Title', token, key), 'unknown'); assert.equal(calls.length, 1);
  mock(() => response(200, { id: maximum, title: 'Saved', delivery: 'unknown' }));
  assert.equal((await loadReceipt(maximum)).id, maximum);
  assert.equal(calls[0][0], '/api/reports/' + maximum);
  mock(() => response(200, { id: '2', title: 'Wrong', delivery: 'unknown' })); await rejects(() => loadReceipt('1'), 'load');
  mock(() => response(404, { error: 'private-record' })); await rejects(() => loadReceipt('1'), 'missing');
  mock(() => { throw new Error('invalid ID must not reach fetch'); });
  await rejects(() => loadReceipt('../escape'), 'missing'); assert.equal(calls.length, 0);
  mock(() => response(200, { id: maximum, title: 'Saved', delivery: 'unknown' }));
  assert.equal((await createReport('Saved', token, key)).id, maximum);
  assert.equal(calls[0][1].headers['Idempotency-Key'], key);
  assert.equal((await loadSubmission(key)).id, maximum);
  assert.equal(calls[1][0], '/api/report-submissions/' + key);
  mock(() => { throw new Error('bad key must not fetch'); });
  await rejects(() => loadSubmission('../escape'), 'missing');
  await rejects(() => createReport('Title', token, ''), 'unknown');
  assert.equal(calls.length, 0);
  console.log('kranbelk React report client tests ok');
} finally { globalThis.fetch = originalFetch; }
