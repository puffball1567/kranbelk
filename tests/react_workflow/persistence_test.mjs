import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createServer } from 'node:net';
import { request } from 'node:http';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { openSync, closeSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const [binary, app, backend = 'sqlite'] = process.argv.slice(2);
const temporary = await mkdtemp(join(tmpdir(), 'kranbelk-report-persistence-'));
const children = []; const logs = [];
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
async function stop(child) {
  if (child.exitCode !== null || child.signalCode !== null) return;
  const exited = once(child, 'exit'); child.kill('SIGTERM');
  await Promise.race([exited, delay(5000)]);
  if (child.exitCode === null && child.signalCode === null) { child.kill('SIGKILL'); await exited; }
}
async function start() {
  const lease = createServer(); lease.listen(0, '127.0.0.1'); await once(lease, 'listening');
  const port = lease.address().port; await new Promise(resolve => lease.close(resolve));
  const path = join(temporary, 'server-' + children.length + '.log'); logs.push(path);
  const fd = openSync(path, 'w', 0o600);
  const env = { ...process.env, GIN_MODE: 'release', KRANBELK_REACT_WORKFLOW_SERVE: '1',
    KRANBELK_REACT_TEST_ADDRESS: '127.0.0.1:' + port, KRANBELK_REACT_TEST_BACKEND: backend,
    KRANBELK_REACT_TEST_INIT: children.length === 0 ? '1' : '0' };
  if (backend === 'sqlite') {
    env.KRANBELK_FRONTEND_DIR = join(app, 'frontend/dist');
    env.KRANBELK_REACT_TEST_DATABASE = join(temporary, 'shared.db');
  } else {
    delete env.KRANBELK_FRONTEND_DIR;
  }
  const child = spawn(binary, [], { cwd: app, stdio: ['ignore', fd, fd], env });
  children.push(child); closeSync(fd);
  const base = 'http://127.0.0.1:' + port;
  for (let attempt = 0; attempt < 200; attempt++) {
    if (child.exitCode !== null) break;
    try { if ((await fetch(base + '/health', { signal: AbortSignal.timeout(2000) })).status === 200) return { child, base }; } catch {}
    await delay(50);
  }
  throw new Error('persistent report fixture did not start');
}
async function login(server, name) {
  const response = await fetch(server.base + '/_test/login/' + name, { method: 'POST' });
  assert.equal(response.status, 204);
  const cookie = response.headers.get('set-cookie').split(';')[0];
  const session = await fetch(server.base + '/api/session', { headers: { Cookie: cookie } });
  const { csrfToken } = await session.json();
  return {
    cookie, csrfToken,
    get: path => fetch(server.base + path, { headers: { Cookie: cookie } }),
    post: (key, title) => fetch(server.base + '/api/reports', { method: 'POST',
      headers: { Cookie: cookie, 'Content-Type': 'application/json', 'X-CSRF-Token': csrfToken, 'Idempotency-Key': key },
      body: JSON.stringify({ title }) }),
  };
}
async function state(server) { return (await fetch(server.base + '/_test/state')).json(); }
async function saved(response, status) { assert.equal(response.status, status); const value = await response.json(); assert.equal(typeof value.id, 'string'); return value; }
function pruneRequest(server, cutoff, limit) {
  return fetch(`${server.base}/_test/prune/${cutoff}/${limit}`, { method: 'POST' });
}
async function prune(server, cutoff, limit) {
  const response = await pruneRequest(server, cutoff, limit);
  assert.equal(response.status, 200);
  const { removed } = await response.json();
  assert(Number.isInteger(removed) && removed >= 0 && removed <= limit);
  return removed;
}
try {
  const a = await start(); const b = await start();
  const aliceA = await login(a, 'alice'); const aliceB = await login(b, 'alice');
  const key = 'private-concurrent-operation'; const title = 'private-concurrent-title 📝';
  for (const invalid of ['short', 'x'.repeat(65), key + ',another-key']) {
    assert.equal((await aliceA.post(invalid, title)).status, 400);
  }
  const duplicateHeader = await new Promise((resolve, reject) => {
    const call = request(a.base + '/api/reports', { method: 'POST', headers: {
      Cookie: aliceA.cookie, 'Content-Type': 'application/json', 'X-CSRF-Token': aliceA.csrfToken,
      'Idempotency-Key': [key, key],
    } }, response => { response.resume(); response.on('end', () => resolve(response.statusCode)); });
    call.on('error', reject); call.setTimeout(5000, () => call.destroy(new Error('duplicate-header request timed out')));
    call.end(JSON.stringify({ title }));
  });
  assert.equal(duplicateHeader, 400);
  const responses = await Promise.all(Array.from({ length: 10 }, (_, index) => (index % 2 ? aliceA : aliceB).post(key, title)));
  assert.equal(responses.filter(response => response.status === 201).length, 1);
  assert.equal(responses.filter(response => response.status === 200).length, 9);
  const receipts = await Promise.all(responses.map(response => response.json()));
  const id = receipts[0].id;
  assert(receipts.every(receipt => receipt.id === id && receipt.title === title));
  const snapshotA = await state(a); const snapshotB = await state(b);
  assert.equal(snapshotA.rows, 2); assert.equal(snapshotB.rows, 2);
  assert.equal(snapshotA.events + snapshotB.events, 1); assert.equal(snapshotA.queued + snapshotB.queued, 1);
  const conflict = await aliceB.post(key, 'private-different-title');
  assert.equal(conflict.status, 409); assert(!((await conflict.text()).includes('private-')));
  const bob = await login(a, 'bob');
  assert.equal((await bob.get('/api/report-submissions/' + key)).status, 404);
  const bobReceipt = await saved(await bob.post(key, 'private-bob-title'), 201);
  assert.notEqual(bobReceipt.id, id);
  const bobLookup = await saved(await bob.get('/api/report-submissions/' + key), 200);
  assert.equal(bobLookup.id, bobReceipt.id);
  const upperOwner = await login(b, 'Alice');
  assert.equal((await upperOwner.get('/api/report-submissions/' + key)).status, 404);
  const upperOwnerReceipt = await saved(await upperOwner.post(key, 'private-upper-owner'), 201);
  assert.notEqual(upperOwnerReceipt.id, id);
  const upperKey = key.toUpperCase();
  assert.equal((await aliceA.get('/api/report-submissions/' + upperKey)).status, 404);
  const upperKeyReceipt = await saved(await aliceA.post(upperKey, 'private-upper-key'), 201);
  assert.notEqual(upperKeyReceipt.id, id);
  const failedKey = 'private-rollback-operation';
  assert.equal((await aliceA.post(failedKey, title)).status, 500);
  assert.equal((await aliceA.get('/api/report-submissions/' + failedKey)).status, 404);
  await saved(await aliceA.post(failedKey, 'private-after-rollback'), 201);
  await fetch(a.base + '/_test/fail-queue', { method: 'POST' });
  const pendingKey = 'private-pending-operation';
  const pending = await saved(await aliceA.post(pendingKey, 'private-pending-title'), 202);
  const pendingReplay = await saved(await aliceB.post(pendingKey, 'private-pending-title'), 200);
  assert.equal(pendingReplay.id, pending.id); assert.equal(pendingReplay.delivery, 'unknown');
  const raceKey = 'private-conflict-operation';
  const race = await Promise.all([aliceA.post(raceKey, 'private-race-A'), aliceB.post(raceKey, 'private-race-B')]);
  assert.deepEqual(race.map(response => response.status).sort(), [201, 409]);
  const before = [await state(a), await state(b)];
  assert(before.every(value => value.rows === 8));
  assert.equal(before[0].events + before[1].events, 7);
  assert.equal(before[0].queued + before[1].queued, 6);
  await stop(a.child); await stop(b.child);
  const restarted = await start(); const alice = await login(restarted, 'alice');
  assert.deepEqual(await state(restarted), { rows: 8, events: 0, queued: 0, delivered: 0 });
  const replay = await saved(await alice.post(key, title), 200);
  assert.equal(replay.id, id); assert.equal(replay.delivery, 'unknown');
  assert.equal((await saved(await alice.get('/api/report-submissions/' + key), 200)).id, id);
  assert.equal((await alice.post(key, 'private-changed-after-restart')).status, 409);
  assert.deepEqual(await state(restarted), { rows: 8, events: 0, queued: 0, delivered: 0 });
  console.log('kranbelk React persistent submissions: concurrent processes, rollback, conflicts and restart ok');

  const completedAt = 1700000000000;
  const cutoff = completedAt + 500;
  assert.equal(await prune(restarted, completedAt, 2), 0, 'cutoff must be exclusive');
  for (const invalidLimit of [0, -1, 1001]) {
    assert.equal((await pruneRequest(restarted, cutoff, invalidLimit)).status, 500);
  }
  assert.deepEqual(await state(restarted), { rows: 8, events: 0, queued: 0, delivered: 0 });
  const legacyKey = 'private-legacy-submission';
  assert.equal((await saved(await alice.post(legacyKey, 'private-legacy-report'), 200)).id, '10000');

  assert.equal(await prune(restarted, cutoff, 2), 2);
  const caseOwner = await login(restarted, 'Alice');
  assert.equal((await caseOwner.get('/api/report-submissions/' + key)).status, 404);
  assert.equal((await alice.get('/api/report-submissions/' + upperKey)).status, 404);
  assert.equal((await saved(await alice.get('/api/report-submissions/' + key), 200)).id, id);

  const peer = await start();
  assert.equal((await fetch(restarted.base + '/_test/advance-clock', { method: 'POST' })).status, 204);
  const freshKey = 'private-retention-fresh';
  const [firstBatch, secondBatch, freshResponse] = await Promise.all([
    prune(restarted, cutoff, 2),
    prune(peer, cutoff, 2),
    alice.post(freshKey, 'private-retention-fresh-title'),
  ]);
  const fresh = await saved(freshResponse, 201);
  let removed = 2 + firstBatch + secondBatch;
  while (removed < 7) {
    const batch = await prune(restarted, cutoff, 2);
    assert(batch > 0, 'eligible receipts were skipped');
    removed += batch;
  }
  assert.equal(removed, 7);
  assert.equal(await prune(restarted, cutoff, 2), 0);
  assert.deepEqual(await (await fetch(restarted.base + '/_test/state?retention=1')).json(),
    { rows: 9, audits: 9, receipts: 2, events: 1, queued: 1, delivered: 0 });
  assert.equal((await saved(await alice.get('/api/report-submissions/' + legacyKey), 200)).id, '10000');
  assert.equal((await saved(await alice.get('/api/report-submissions/' + freshKey), 200)).id, fresh.id);
  assert.equal((await alice.get('/api/report-submissions/' + key)).status, 404);
  assert.equal((await saved(await alice.get('/api/reports/' + id), 200)).id, id);
  const reused = await saved(await alice.post(key, 'private-retention-reuse'), 201);
  assert.notEqual(reused.id, id);
  assert.equal(await prune(peer, cutoff, 2), 0, 'the replacement receipt is younger than the cutoff');
  console.log('kranbelk report receipt retention: migration, bounded concurrent pruning and key reuse ok');
} catch (error) {
  for (const path of logs) console.error((await readFile(path, 'utf8')).slice(-4000));
  throw error;
} finally {
  await Promise.all(children.map(stop));
  let leaked = false;
  for (const path of logs) leaked ||= /private-|INSERT INTO|UPDATE workflow_/.test(await readFile(path, 'utf8'));
  await rm(temporary, { recursive: true, force: true });
  assert(!leaked, 'persistent report fixture leaked private values or SQL');
}
