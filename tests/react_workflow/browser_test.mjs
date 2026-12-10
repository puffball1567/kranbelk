import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createServer, request } from 'node:http';
import { createServer as tcpServer } from 'node:net';
import { mkdtemp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { openSync, closeSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const [binary, app, chromeBinary, artifacts] = process.argv.slice(2);
const temporary = await mkdtemp(join(tmpdir(), 'kranbelk-react-browser-'));
await mkdir(artifacts, { recursive: true });
const serverLog = join(temporary, 'server.log');
const logFD = openSync(serverLog, 'w', 0o600);
let backend, chrome, socket, proxy;
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
async function freePort() { const server = tcpServer(); server.listen(0, '127.0.0.1'); await once(server, 'listening'); const port = server.address().port; await new Promise(resolve => server.close(resolve)); return port; }
async function stop(child) {
  if (!child || child.exitCode !== null || child.signalCode !== null) return;
  const exited = once(child, 'exit'); child.kill('SIGTERM');
  await Promise.race([exited, delay(5000)]);
  if (child.exitCode === null && child.signalCode === null) { child.kill('SIGKILL'); await exited; }
}
try {
  const port = await freePort();
  const upstream = 'http://127.0.0.1:' + port;
  backend = spawn(binary, [], { cwd: app, env: { ...process.env, GIN_MODE: 'release',
    KRANBELK_FRONTEND_DIR: join(app, 'frontend/dist'), KRANBELK_REACT_WORKFLOW_SERVE: '1', KRANBELK_REACT_TEST_ADDRESS: '127.0.0.1:' + port }, stdio: ['ignore', logFD, logFD] });
  let ready = false;
  for (let attempt = 0; attempt < 200; attempt++) {
    if (backend.exitCode !== null) break;
    try { const response = await fetch(upstream + '/health'); if (response.status === 200) { ready = true; break; } } catch {}
    await delay(50);
  }
  assert(ready, 'browser fixture did not start');
  let loseNext = false; let dropKey; let lostReceipt; let reportPosts = 0;
  // Drop one response only after the backend finishes its committed POST.
  proxy = createServer((incoming, outgoing) => {
    if (incoming.url === '/_test/lose-next' && incoming.method === 'POST') {
      loseNext = true; outgoing.writeHead(204); outgoing.end(); return;
    }
    const mutation = incoming.method === 'POST' && incoming.url === '/api/reports';
    if (mutation) reportPosts++;
    if (loseNext && mutation) { dropKey = incoming.headers['idempotency-key']; loseNext = false; }
    // Lose every transport replay for this key, forcing explicit GET recovery.
    const lose = mutation && dropKey !== undefined && incoming.headers['idempotency-key'] === dropKey;
    const target = request(upstream + incoming.url, { method: incoming.method, headers: { ...incoming.headers, host: '127.0.0.1:' + port } }, response => {
      if (lose) {
        let data = '';
        response.on('data', chunk => { data += chunk; });
        response.on('end', () => { lostReceipt ??= JSON.parse(data); outgoing.destroy(); });
      } else { outgoing.writeHead(response.statusCode, response.headers); response.pipe(outgoing); }
    });
    target.on('error', () => outgoing.destroy()); incoming.pipe(target);
  });
  proxy.listen(0, '127.0.0.1'); await once(proxy, 'listening');
  const base = 'http://127.0.0.1:' + proxy.address().port;
  chrome = spawn(chromeBinary, ['--headless=new', '--no-sandbox', '--disable-dev-shm-usage',
    '--remote-debugging-port=0', '--user-data-dir=' + join(temporary, 'chrome'), 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
  const websocketURL = await new Promise((resolve, reject) => {
    let output = '';
    const timer = setTimeout(() => reject(new Error('Chrome debugging endpoint unavailable')), 15000);
    chrome.on('error', reject);
    chrome.stderr.on('data', chunk => {
      output += chunk;
      const match = output.match(/DevTools listening on (ws:\/\/\S+)/);
      if (match) { clearTimeout(timer); resolve(match[1]); }
    });
  });
  socket = new WebSocket(websocketURL); await once(socket, 'open');
  let sequence = 0; const pending = new Map();
  socket.addEventListener('message', event => {
    const message = JSON.parse(event.data);
    if (message.id && pending.has(message.id)) {
      const task = pending.get(message.id); pending.delete(message.id); clearTimeout(task.timer);
      if (message.error) task.reject(new Error(message.error.message)); else task.resolve(message.result);
    }
  });
  function send(method, params = {}, sessionId) {
    const id = ++sequence;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => { pending.delete(id); reject(new Error('CDP timeout: ' + method)); }, 15000);
      pending.set(id, { resolve, reject, timer });
      socket.send(JSON.stringify({ id, method, params, ...(sessionId ? { sessionId } : {}) }));
    });
  }
  const { targetId } = await send('Target.createTarget', { url: 'about:blank' });
  const { sessionId } = await send('Target.attachToTarget', { targetId, flatten: true });
  const page = (method, params) => send(method, params, sessionId);
  await page('Page.enable'); await page('Runtime.enable');
  // Count application fetches separately: Chrome may replay a POST when the
  // connection closes before response headers, without calling fetch again.
  await page('Page.addScriptToEvaluateOnNewDocument', { source: `(() => {
    const original = window.fetch; window.__reportFetches = 0;
    window.fetch = function(...args) {
      if (args[0] === '/api/reports' && args[1]?.method === 'POST') window.__reportFetches++;
      return original.apply(this, args);
    };
  })();` });
  async function evaluate(expression) {
    const result = await page('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true, userGesture: true });
    if (result.exceptionDetails) throw new Error('Browser evaluation failed: ' + result.exceptionDetails.text);
    return result.result.value;
  }
  async function wait(expression) {
    for (let attempt = 0; attempt < 200; attempt++) {
      try { if (await evaluate(expression)) return; } catch {}
      await delay(50);
    }
    throw new Error('Browser condition timed out: ' + expression + '\n' + await evaluate('document.body.innerText'));
  }
  const phase = name => `document.querySelector('main')?.dataset.phase === ${JSON.stringify(name)}`;
  async function submit(title, twice = false) {
    await evaluate(`(() => { const input = document.querySelector('#title'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(input, ${JSON.stringify(title)}); input.dispatchEvent(new Event('input', { bubbles: true })); })()`);
    await evaluate(`document.querySelector('form').requestSubmit(); ${twice ? "document.querySelector('form').requestSubmit();" : ''}`);
  }
  async function state() { return JSON.parse(await evaluate("fetch('/_test/state').then(response => response.text())")); }
  await page('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await page('Page.navigate', { url: base });
  await wait(phase('blocked'));
  assert.match(await evaluate('document.body.innerText'), /Sign in/);
  await evaluate("fetch('/_test/login/alice', { method: 'POST' }).then(response => response.status)");
  await page('Page.reload'); await wait(phase('ready'));
  assert.equal(await evaluate("document.cookie.includes('react-report-test')"), false, 'session cookie became readable by JavaScript');
  const hostile = '<img src=x onerror="window.__xss=1">';
  await submit(hostile, true); await wait(phase('saved'));
  assert.equal(await evaluate("document.querySelector('.saved-title').textContent"), hostile);
  assert.equal(await evaluate("document.querySelector('.saved-title img') === null && window.__xss === undefined"), true);
  const firstID = await evaluate("document.querySelector('[data-report-id]').dataset.reportId");
  assert.equal(typeof firstID, 'string');
  assert.equal(await evaluate('window.__reportFetches'), 1, 'double submit called fetch again');
  assert.equal(reportPosts, 1, 'double submit sent another POST');
  assert.deepEqual(await state(), { rows: 1, queued: 1, events: 1, delivered: 0 });
  async function screenshot(name) { const shot = await page('Page.captureScreenshot', { format: 'png', fromSurface: true }); await writeFile(join(artifacts, name), Buffer.from(shot.data, 'base64')); }
  await screenshot('react-report-desktop.png');
  await page('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  await evaluate('new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))');
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'mobile page overflowed');
  await screenshot('react-report-mobile.png');
  await page('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  await page('Page.reload'); await wait(phase('saved'));
  assert.match(await evaluate("document.querySelector('[role=status]').textContent"), /not tracked/);
  assert.equal((await state()).rows, 1, 'reload repeated creation');
  assert.equal(await evaluate('window.__reportFetches'), 0, 'receipt reload called mutation fetch');
  assert.equal(reportPosts, 1, 'receipt reload repeated the POST');
  await evaluate("document.querySelector('button[type=button]').click()"); await wait(phase('ready'));
  await submit('   '); await wait("document.querySelector('[role=alert]')?.textContent.includes('Use a title')");
  assert.equal(await evaluate("document.querySelector('#title').value"), '   ');
  assert.equal((await state()).rows, 1);
  assert.equal(await evaluate('window.__reportFetches'), 1);
  assert.equal(reportPosts, 2, 'validation did not use one POST');
  assert.equal(await evaluate("new URL(location.href).searchParams.has('submission')"), false);
  await evaluate("fetch('/_test/fail-queue', { method: 'POST' }).then(response => response.status)");
  await submit('Pending report'); await wait(phase('saved'));
  assert.match(await evaluate("document.querySelector('[role=status]').textContent"), /pending/);
  assert.deepEqual(await state(), { rows: 2, queued: 1, events: 2, delivered: 0 });
  assert.equal(await evaluate('window.__reportFetches'), 2);
  assert.equal(reportPosts, 3, 'pending delivery repeated the POST');
  assert.equal(await evaluate("fetch('/_test/drain', { method: 'POST' }).then(response => response.json()).then(value => value.delivered)"), 1);
  await evaluate("document.querySelector('button[type=button]').click()"); await wait(phase('ready'));
  await evaluate("fetch('/_test/lose-next', { method: 'POST' }).then(response => response.status)");
  await submit('Unknown outcome report', true); await wait(phase('blocked'));
  assert.match(await evaluate("document.querySelector('[role=alert]').textContent"), /could not be confirmed/);
  assert.equal(await evaluate("document.querySelector('button[type=submit]').disabled"), true);
  assert.equal(lostReceipt.delivery, 'queued');
  assert.equal(await evaluate('window.__reportFetches'), 3, 'unknown outcome called fetch again');
  assert(reportPosts >= 4, 'committed POST never reached the proxy');
  const postsAfterDisconnect = reportPosts;
  console.log('kranbelk React disconnect: ' + (reportPosts - 3) + ' wire POST attempt(s), 1 application fetch');
  assert.deepEqual(await state(), { rows: 3, queued: 2, events: 3, delivered: 1 });
  await evaluate("document.querySelector('form').requestSubmit()"); await delay(100);
  assert.equal((await state()).rows, 3, 'unknown outcome was submitted again');
  assert.equal(await evaluate('window.__reportFetches'), 3, 'blocked form called fetch again');
  assert.equal(reportPosts, postsAfterDisconnect, 'blocked form sent another POST');
  await screenshot('react-report-recovery.png');
  const recoveryURL = await evaluate('location.href');
  assert.match(recoveryURL, /submission=/);
  await evaluate("document.querySelector('#check-result').click()"); await wait(phase('saved'));
  assert.equal(await evaluate("document.querySelector('[data-report-id]').dataset.reportId"), lostReceipt.id);
  assert.equal(reportPosts, postsAfterDisconnect, 'result lookup repeated the POST');
  assert.match(await evaluate("document.querySelector('[role=status]').textContent"), /not tracked/);
  await page('Page.navigate', { url: recoveryURL }); await wait(phase('saved'));
  assert.equal(await evaluate("document.querySelector('[data-report-id]').dataset.reportId"), lostReceipt.id);
  assert.equal(await evaluate('window.__reportFetches'), 0, 'recovery reload repeated creation');
  assert.equal(reportPosts, postsAfterDisconnect, 'recovery reload sent another POST');
  assert.deepEqual(await state(), { rows: 3, queued: 2, events: 3, delivered: 1 });
  await evaluate("fetch('/_test/login/bob', { method: 'POST' }).then(response => response.status)");
  await page('Page.navigate', { url: base + '?report=' + firstID }); await wait(phase('blocked'));
  assert.match(await evaluate('document.body.innerText'), /report is unavailable/);
  assert.equal(await evaluate(`document.body.innerText.includes(${JSON.stringify(hostile)})`), false);
  await evaluate("fetch('/_test/logout', { method: 'POST' }).then(response => response.status)");
  await page('Page.navigate', { url: base }); await wait(phase('blocked'));
  assert.match(await evaluate('document.body.innerText'), /Sign in/);
  await send('Browser.close');
  console.log('kranbelk React browser workflow ok');
} catch (error) {
  console.error((await readFile(serverLog, 'utf8')).slice(-6000)); throw error;
} finally {
  socket?.close(); await stop(chrome); await stop(backend);
  if (proxy) { proxy.closeAllConnections(); await new Promise(resolve => proxy.close(resolve)); }
  closeSync(logFD);
  const output = await readFile(serverLog, 'utf8');
  await rm(temporary, { recursive: true, force: true });
  assert(!/private-|INSERT INTO/.test(output), 'browser server leaked fixture secrets or SQL');
}
