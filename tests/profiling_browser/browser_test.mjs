import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, mkdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const [binary, chromeBinary, artifacts] = process.argv.slice(2);
const temporary = await mkdtemp(join(tmpdir(), 'kranbelk-profile-browser-'));
await mkdir(artifacts, { recursive: true });
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
let backend, chrome, socket;
async function stop(child) {
  if (!child || child.exitCode !== null || child.signalCode !== null) return;
  const exited = once(child, 'exit'); child.kill('SIGTERM');
  await Promise.race([exited, delay(5000)]);
  if (child.exitCode === null && child.signalCode === null) { child.kill('SIGKILL'); await exited; }
}
try {
  backend = spawn(binary, [], { env: { ...process.env, GIN_MODE: 'release' }, stdio: ['ignore', 'pipe', 'pipe'] });
  const address = await new Promise((resolve, reject) => {
    let output = '';
    const timer = setTimeout(() => reject(new Error('Profile fixture startup timed out')), 15000);
    backend.on('error', reject);
    backend.stderr.on('data', chunk => process.stderr.write(chunk));
    backend.stdout.on('data', chunk => {
      output += chunk;
      const match = output.match(/PROFILE_ADDRESS (127\.0\.0\.1:\d+)/);
      if (match) { clearTimeout(timer); resolve(match[1]); }
    });
  });
  const base = 'http://' + address;
  const control = path => fetch(base + '/_test/' + path, { method: 'POST' });
  const state = async () => (await fetch(base + '/_test/state')).json();
  chrome = spawn(chromeBinary, ['--headless=new', '--no-sandbox', '--disable-dev-shm-usage',
    '--remote-debugging-port=0', '--user-data-dir=' + join(temporary, 'chrome'), 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
  const endpoint = await new Promise((resolve, reject) => {
    let output = '';
    const timer = setTimeout(() => reject(new Error('Chrome startup timed out')), 15000);
    chrome.on('error', reject);
    chrome.stderr.on('data', chunk => {
      output += chunk;
      const match = output.match(/DevTools listening on (ws:\/\/\S+)/);
      if (match) { clearTimeout(timer); resolve(match[1]); }
    });
  });
  socket = new WebSocket(endpoint); await once(socket, 'open');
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
  await page('Page.enable'); await page('Runtime.enable'); await page('Network.enable');
  // Instrument the real browser fetch to hold/fail individual polls. The
  // production script still owns its timers, aborts, DOM updates and CSP.
  await page('Page.addScriptToEvaluateOnNewDocument', { source: `(() => {
    const original = window.fetch;
    window.__profileMode = 'normal'; window.__polls = 0; window.__active = 0; window.__maximum = 0;
    window.fetch = async function(input, options) {
      if (input !== location.href) return original.apply(this, arguments);
      window.__polls++; window.__active++; window.__maximum = Math.max(window.__maximum, window.__active);
      try {
        if (window.__profileMode === 'hang') return await new Promise((resolve, reject) => options.signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), { once: true }));
        if (window.__profileMode === 'network') throw new TypeError('private-network-failure');
        if (window.__profileMode === 'malformed') return new Response('<main>private-invalid-profile</main>', { headers: { 'Content-Type': 'text/html; charset=utf-8', 'X-Kranbelk-Profile': '1' } });
        return await original.apply(this, arguments);
      } finally { window.__active--; }
    };
  })();` });
  async function evaluate(expression) {
    const result = await page('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error('Browser evaluation failed: ' + result.exceptionDetails.text);
    return result.result.value;
  }
  async function wait(expression) {
    for (let attempt = 0; attempt < 240; attempt++) {
      if (await evaluate(expression)) return;
      await delay(50);
    }
    throw new Error('Browser condition timed out: ' + expression + '\n' + await evaluate('document.body.innerText'));
  }
  const note = "document.querySelector('[data-profile-status]')";
  async function authenticated() {
    await page('Network.setCookie', { name: 'profile-browser-test', value: 'fixture-only', url: base, httpOnly: true, sameSite: 'Strict' });
  }
  async function load() {
    await control('reset'); await authenticated();
    await page('Page.navigate', { url: base + '/profile' });
    await wait(`${note}?.textContent.includes('Updates every 2 seconds')`);
  }
  async function stopped() {
    await wait(`${note}?.textContent === 'Automatic updates stopped. Reload this page to retry.'`);
    const count = await evaluate('window.__polls');
    await delay(2300);
    assert.equal(await evaluate('window.__polls'), count, 'stopped inspector kept polling');
    assert.equal(await evaluate("document.body.innerText.includes('private-')"), false, 'failed update replaced the safe snapshot');
  }
  console.log('profile browser: authentication and updates');
  const denied = await fetch(base + '/profile');
  assert.equal(denied.status, 404); assert.equal(await denied.text(), '');
  await load();
  assert.equal(await evaluate('document.cookie.includes("profile-browser-test")'), false);
  assert.equal(await evaluate("document.querySelectorAll('script').length"), 1);
  assert(await evaluate("document.querySelector('script').nonce.length >= 26"));
  await control('record');
  await wait("document.querySelector('tbody')?.textContent.includes('orders.show')");
  assert.equal(await evaluate('window.__xss'), undefined);
  assert.equal(await evaluate("document.querySelectorAll('img').length"), 0);
  assert.equal((await state()).samples, 1, 'inspector displaced application samples');
  await page('Emulation.setDeviceMetricsOverride', { width: 1440, height: 1000, deviceScaleFactor: 1, mobile: false });
  const desktop = await page('Page.captureScreenshot', { format: 'png', fromSurface: true });
  await writeFile(join(artifacts, 'profile-live-desktop.png'), Buffer.from(desktop.data, 'base64'));
  await page('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
  assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'mobile page overflowed');
  const offset = await evaluate("(() => { const history = document.querySelector('.history'); window.__previousHistory = history; history.scrollLeft = 240; history.focus(); return history.scrollLeft; })()");
  const beforeScrollUpdate = await evaluate('window.__polls');
  await wait(`window.__polls > ${beforeScrollUpdate} && window.__active === 0`);
  // fetch completion precedes response parsing and the DOM replacement.
  await wait(`document.querySelector('.history') !== window.__previousHistory && document.querySelector('.history').scrollLeft === ${offset} && document.activeElement === document.querySelector('.history')`);
  const mobile = await page('Page.captureScreenshot', { format: 'png', fromSurface: true });
  await writeFile(join(artifacts, 'profile-live-mobile.png'), Buffer.from(mobile.data, 'base64'));

  console.log('profile browser: hidden tab, abort and single pending update');
  await evaluate("window.__profileMode = 'hang'");
  await wait('window.__active === 1');
  const pendingCount = await evaluate('window.__polls');
  await delay(2300);
  assert.equal(await evaluate('window.__polls'), pendingCount, 'overlapping poll started');
  const other = await send('Target.createTarget', { url: 'about:blank', background: false });
  await send('Target.activateTarget', { targetId: other.targetId });
  await wait('document.hidden && window.__active === 0');
  const hiddenCount = await evaluate('window.__polls');
  await delay(2300);
  assert.equal(await evaluate('window.__polls'), hiddenCount, 'hidden tab kept polling');
  await evaluate("window.__profileMode = 'normal'");
  await send('Target.activateTarget', { targetId });
  await wait(`!document.hidden && window.__polls > ${hiddenCount} && window.__active === 0`);
  assert.equal(await evaluate('window.__maximum'), 1, 'concurrent polls were allowed');
  assert.equal(await evaluate(`${note}.getAttribute('role')`), 'status', 'hiding tab permanently stopped updates');
  await send('Target.closeTarget', { targetId: other.targetId });

  for (const mode of ['network', 'malformed', 'hang']) {
    console.log('profile browser: stop after ' + mode);
    await load(); await evaluate(`window.__profileMode = ${JSON.stringify(mode)}`); await stopped();
  }
  console.log('profile browser: stop after expired authentication');
  await load();
  await page('Network.deleteCookies', { name: 'profile-browser-test', url: base });
  await stopped();
  console.log('profile browser: reject redirects and unrelated HTML');
  for (const mode of ['redirect', 'unexpected']) { await load(); await control(mode); await stopped(); }
  assert.equal((await state()).targets, 0, 'poll followed authentication redirect');
  console.log('profile browser: stop after profiler close');
  await load(); await control('close'); await stopped();
  assert.equal((await state()).samples, 0);
  console.log('diagnostic browser: development error pages');
  await page('Page.navigate', { url: base + '/error/private-id?token=private-query' });
  await wait("document.querySelector('h1')?.textContent === 'Order save failed'");
  assert.equal(await evaluate("document.body.innerText.includes('private-')"), false);
  assert.equal(await evaluate("document.querySelectorAll('script,img,a,iframe,form').length"), 0);
  assert.equal(await evaluate('window.__errorXSS'), undefined);
  assert.equal(await evaluate("document.body.innerText.includes('/error/:id')"), true);
  for (const [name, width, height, mobile] of [['desktop', 1440, 1000, false], ['mobile', 390, 844, true]]) {
    await page('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile });
    assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true);
    const shot = await page('Page.captureScreenshot', { format: 'png', fromSurface: true });
    await writeFile(join(artifacts, 'development-error-' + name + '.png'), Buffer.from(shot.data, 'base64'));
  }
  await page('Network.deleteCookies', { name: 'profile-browser-test', url: base });
  await page('Page.reload');
  await wait("document.body.innerText.includes('internal_server_error') && !document.querySelector('h1')");
  await authenticated(); await control('close-errors');
  await page('Page.reload');
  await wait("document.body.innerText.includes('internal_server_error') && !document.querySelector('h1')");
  console.log('kranbelk live profiler browser integration ok');
} finally {
  if (socket) socket.close();
  await stop(chrome); await stop(backend);
  await rm(temporary, { recursive: true, force: true });
}
