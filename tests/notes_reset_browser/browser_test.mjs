import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtemp, mkdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const [binary, chromeBinary, artifacts, mode] = process.argv.slice(2);
const enrollment = mode === "address";
const requesting = mode === "request";
const temporary = await mkdtemp(join(tmpdir(), 'kranbelk-notes-reset-browser-'));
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
  backend = spawn(binary, [], { env: { ...process.env, GIN_MODE: 'release',
    KRANBELK_EXAMPLE_TEST: requesting ? 'password-reset-request-browser' : enrollment ? 'recovery-address-browser' : 'password-reset-browser', KRANBELK_NOTES_DB: join(temporary, 'notes.db'),
    KRANBELK_NOTES_USER: 'reset-browser-admin', KRANBELK_NOTES_PASSWORD: 'isolated-browser-admin-password',
    KRANBELK_NOTES_READER_USER: 'reset-browser-reader', KRANBELK_NOTES_READER_PASSWORD: 'isolated-browser-reader-password',
    KRANBELK_NOTES_REGISTRATION: '0', KRANBELK_NOTES_PASSWORD_BLOCKLIST: ''
  }, stdio: ['ignore', 'pipe', 'pipe'] });
  const address = await new Promise((resolve, reject) => {
    let output = '';
    const timer = setTimeout(() => reject(new Error('Reset browser fixture startup timed out')), 30000);
    backend.on('error', reject);
    backend.stderr.on('data', chunk => process.stderr.write(chunk));
    backend.stdout.on('data', chunk => {
      output += chunk;
      const match = output.match(/NOTES_RESET_BROWSER_ADDRESS (127\.0\.0\.1:\d+)/);
      if (match) { clearTimeout(timer); resolve(match[1]); }
    });
  });
  const base = 'http://' + address;
  const ticket = async () => (await (await fetch(base + '/_test/reset-ticket', { method: 'POST' })).json()).token;
  const state = async () => (await fetch(base + '/_test/reset-state')).json();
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
  const browserRequests = [];
  socket.addEventListener('message', event => {
    const message = JSON.parse(event.data);
    if (message.sessionId === sessionId && message.method === 'Network.requestWillBeSent') browserRequests.push(message.params.request.url);
  });
  async function evaluate(expression) {
    const result = await page('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
    if (result.exceptionDetails) throw new Error('Browser evaluation failed: ' + result.exceptionDetails.text);
    return result.result.value;
  }
  async function wait(expression) {
    for (let attempt = 0; attempt < 200; attempt++) { if (await evaluate(expression)) return; await delay(50); }
    throw new Error('Browser condition timed out: ' + expression);
  }
  async function fill(subject, proof, password, confirmation = password) {
    await evaluate(`(() => { const values = ${JSON.stringify({ Username: subject, Token: proof, NewPassword: password, Confirmation: confirmation })}; for (const [name, value] of Object.entries(values)) document.querySelector('[name="' + name + '"]').value = value; })()`);
  }
  async function clean(proof, password) {
    assert.equal(await evaluate(`document.documentElement.outerHTML.includes(${JSON.stringify(proof)}) || document.documentElement.outerHTML.includes(${JSON.stringify(password)})`), false, 'error page retained a secret');
    assert.equal(await evaluate("['Token','NewPassword','Confirmation'].every(name => document.getElementsByName(name)[0].value === '')"), true);
    assert.equal(await evaluate("document.querySelectorAll('script,img,iframe').length"), 0);
    assert.equal(await evaluate('window.__resetXSS'), undefined);
  }
  async function submit() { await evaluate("document.querySelector('form').requestSubmit()"); }
  async function screenshot(name) { const shot = await page('Page.captureScreenshot', { format: 'png', fromSurface: true }); await writeFile(join(artifacts, name), Buffer.from(shot.data, 'base64')); }

  if (requesting) {
    const state = async () => (await fetch(base + '/_test/request-state')).json();
    const initial = { queued: 0, proofs: 0, sent: 0, originalPassword: true };
    const accepted = queued => ({ ...initial, queued });
    const username = 'reset-browser-reader';
    const unknown = 'unknown-request-browser-account';
    async function enter(subject) {
      await evaluate(`document.querySelector('[name=Username]').value = ${JSON.stringify(subject)}`);
    }
    async function requestForm() {
      await page('Page.navigate', { url: base + '/web/password-reset/request' });
      await wait("document.querySelector('#password-reset-request') !== null");
      assert.equal(await evaluate("document.querySelector('[name=Username]').value"), '');
      assert.equal(await evaluate("document.querySelectorAll('script,img,iframe').length"), 0);
    }
    async function requested() {
      await wait("location.pathname === '/web/password-reset/requested' && document.querySelector('h1')?.textContent === 'Check your recovery channel'");
      assert.equal(await evaluate('location.search'), '');
      assert.equal(await evaluate("document.querySelectorAll('form,input').length"), 0);
      assert.equal(await evaluate(`document.documentElement.outerHTML.includes(${JSON.stringify(username)}) || document.documentElement.outerHTML.includes(${JSON.stringify(unknown)})`), false);
      return evaluate("document.querySelector('main').innerHTML");
    }
    console.log('notes request browser: sign-in link, strict input and blank errors');
    await page('Page.navigate', { url: base + '/web/login' });
    await wait("document.querySelector('a[href=\"/web/password-reset/request\"]') !== null");
    await evaluate("document.querySelector('a[href=\"/web/password-reset/request\"]').click()");
    await wait("document.querySelector('#password-reset-request') !== null");
    const hostile = '\"><img src=x onerror="window.__requestXSS=1">';
    await enter(hostile);
    // Submit undeclared body input with a real browser POST; the error response
    // must not reflect either the username or the extra field.
    await evaluate("(() => { const input = document.createElement('input'); input.name = 'Address'; input.value = 'private-request-sentinel@example.test'; document.querySelector('form').appendChild(input); document.querySelector('form').submit(); })()");
    await wait("document.querySelector('[role=alert]')?.textContent.includes('valid username')");
    assert.equal(await evaluate("document.querySelector('[name=Username]').value"), '');
    assert.equal(await evaluate(`document.documentElement.outerHTML.includes(${JSON.stringify(hostile)}) || document.documentElement.outerHTML.includes('private-request-sentinel')`), false);
    assert.equal(await evaluate('window.__requestXSS'), undefined);
    assert.equal(await evaluate("document.querySelectorAll('script,img,iframe').length"), 0);
    assert.deepEqual(await state(), initial);
    for (const [name,width,height,mobile] of [['desktop',1440,1000,false],['mobile',390,844,true]]) {
      await page('Emulation.setDeviceMetricsOverride', { width,height,deviceScaleFactor: 1,mobile });
      assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'request form overflowed viewport');
      await screenshot('notes-reset-request-' + name + '.png');
    }
    console.log('notes request browser: identical PRG, reload and asynchronous acceptance');
    await enter(username); await submit(); const knownPage = await requested();
    assert.deepEqual(await state(), accepted(1));
    await page('Page.reload'); await requested(); assert.deepEqual(await state(), accepted(1));
    await requestForm(); await enter(unknown); await submit(); const unknownPage = await requested();
    assert.equal(unknownPage, knownPage, 'known/unknown request completion differed');
    assert.deepEqual(await state(), accepted(2));
    // JSON and HTML use the same anonymous session and subject budget.
    await requestForm();
    // The script-free page intentionally blocks fetch through its CSP. Exercise
    // API sharing with a separate client and the browser's isolated test cookie.
    const csrf = await evaluate("document.querySelector('[name=_token]').value");
    const { cookies } = await page('Network.getCookies', { urls: [base + '/session/password-reset/request'] });
    const api = await fetch(base + '/session/password-reset/request', { method: 'POST', headers: {
      'Content-Type': 'application/json', 'X-CSRF-Token': csrf, Cookie: cookies.map(cookie => cookie.name + '=' + cookie.value).join('; ')
    }, body: JSON.stringify({ Username: username }) });
    assert.deepEqual({ status: api.status, body: await api.text() }, { status: 202, body: '' }); assert.deepEqual(await state(), accepted(3));
    await enter(username); await submit(); await requested(); assert.deepEqual(await state(), accepted(4));
    await requestForm(); await enter(username); await submit(); await requested();
    assert.deepEqual(await state(), accepted(4), 'HTML bypassed the JSON subject quota');
    await screenshot('notes-reset-request-complete-mobile.png');
    console.log('notes request browser: worker delivery and redeem through the existing form');
    const work = await fetch(base + '/_test/request-work', { method: 'POST' }); assert.equal(work.status, 200);
    assert.deepEqual(await work.json(), { processed: 4 });
    assert.deepEqual(await state(), { queued: 0, proofs: 1, sent: 3, originalPassword: true });
    const proof = (await (await fetch(base + '/_test/request-mail')).json()).token; assert.match(proof, /^[A-Za-z0-9_-]{43}$/);
    await evaluate("document.querySelector('a[href=\"/web/password-reset\"]').click()");
    await wait("document.querySelector('#password-reset') !== null");
    const password = 'request-browser-updated-password'; await fill(username, proof, password); await submit();
    await wait("location.pathname === '/web/password-reset/complete' && document.querySelector('h1')?.textContent === 'Password updated'");
    assert.deepEqual(await state(), { queued: 0, proofs: 0, sent: 3, originalPassword: false });
    assert(browserRequests.every(url => !url.includes(username) && !url.includes(unknown) && !url.includes(proof) && !url.includes(password) && !url.includes('private-request-sentinel')), 'request form placed identity/proof in a URL');
    console.log('kranbelk notes anonymous reset request HTML browser integration ok');
  } else if (!enrollment) {
  console.log('notes reset browser: confirmation and secret omission');
  await page('Page.navigate', { url: base + '/web/login' });
  await wait("document.querySelector('a[href=\"/web/password-reset\"]') !== null");
  await evaluate("document.querySelector('a[href=\"/web/password-reset\"]').click()");
  await wait("document.querySelector('#password-reset') !== null");
  const proof = await ticket(); const password = 'private-browser-reset-password&symbols';
  await fill('reset-browser-reader', proof, password, 'different-confirmation'); await submit();
  await wait("document.querySelector('[role=alert]')?.textContent.includes('Passwords do not match')");
  await clean(proof, password); assert.deepEqual(await state(), { proofs: 1, mutations: 0, originalPassword: true });

  console.log('notes reset browser: adversarial username and policy');
  const hostile = '\"><img src=x onerror="window.__resetXSS=1">';
  await fill(hostile, proof, password); await submit();
  await wait("document.querySelector('[role=alert]')?.textContent.includes('Unable to reset')");
  assert.equal(await evaluate("document.querySelector('[name=Username]').value"), hostile);
  await clean(proof, password);
  await fill('reset-browser-reader', proof, 'short'); await submit();
  await wait("document.querySelector('[role=alert]')?.textContent.includes('account policy')");
  await clean(proof, 'short');
  for (const [name, width, height, mobile] of [['desktop', 1440, 1000, false], ['mobile', 390, 844, true]]) {
    await page('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 1, mobile });
    assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'reset form overflowed viewport');
    await screenshot('notes-reset-' + name + '.png');
  }

  console.log('notes reset browser: submit, PRG and replay');
  await fill('reset-browser-reader', proof, password); await submit();
  await wait("location.pathname === '/web/password-reset/complete' && document.querySelector('h1')?.textContent === 'Password updated'");
  assert.equal(await evaluate('location.search'), '');
  assert.equal(await evaluate("document.querySelectorAll('form,input').length"), 0);
  assert.deepEqual(await state(), { proofs: 0, mutations: 1, originalPassword: false });
  await page('Page.reload'); await wait("document.querySelector('h1')?.textContent === 'Password updated'");
  assert.deepEqual(await state(), { proofs: 0, mutations: 1, originalPassword: false }, 'completion reload repeated reset');
  await page('Page.navigate', { url: base + '/web/password-reset' }); await wait("document.querySelector('form') !== null");
  await clean(proof, password);
  await fill('reset-browser-reader', proof, password); await submit();
  await wait("document.querySelector('[role=alert]')?.textContent.includes('Unable to reset')"); await clean(proof, password);
  assert.deepEqual(await state(), { proofs: 0, mutations: 1, originalPassword: false });
  assert(browserRequests.every(url => !url.includes(proof) && !url.includes('private-browser-reset-password')), 'browser placed a secret in a request URL');
  console.log('kranbelk notes reset HTML browser integration ok');
  } else {
    const state = async () => (await fetch(base + '/_test/recovery-state')).json();
    const proof = async () => (await (await fetch(base + '/_test/recovery-mail')).json()).token;
    const password = 'isolated-browser-reader-password';
    const candidate = 'new-browser-owner@example.test';
    const initial = { pending: 0, sent: 0, changes: 0, address: 'old-browser-owner@example.test', resets: 1 };
    const pendingState = { ...initial, pending: 1, sent: 1 };
    async function enter(values) {
      await evaluate(`(() => { for (const [name,value] of Object.entries(${JSON.stringify(values)})) document.querySelector('[name="' + name + '"]').value=value; })()`);
    }
    async function blank(...secrets) {
      assert.equal(await evaluate("['Address','Token','Password','Code','RecoveryCode'].every(name => !document.querySelector('[name='+name+']') || document.querySelector('[name='+name+']').value === '')"), true);
      for (const secret of secrets) assert.equal(await evaluate(`document.documentElement.outerHTML.includes(${JSON.stringify(secret)})`), false);
      assert.equal(await evaluate("document.querySelectorAll('script,img,iframe').length"), 0);
    }
    console.log('notes recovery browser: login, link and fresh proof');
    await page('Page.navigate', { url: base + '/web/recovery-address' });
    await wait("location.pathname === '/web/login' && document.querySelector('form') !== null");
    await enter({ Username: 'reset-browser-reader', Password: password }); await submit();
    await wait("location.pathname === '/web/notes' && document.querySelector('a[href=\"/web/recovery-address\"]') !== null");
    await evaluate("document.querySelector('a[href=\"/web/recovery-address\"]').click()");
    await wait("document.querySelector('#recovery-address-input') !== null");
    await enter({ Address: candidate, Password: 'wrong-recovery-password' }); await submit();
    await wait("document.querySelector('[role=alert]')?.textContent.includes('current password')");
    await blank('wrong-recovery-password'); assert.deepEqual(await state(), initial);
    const hostile = '\"><img src=x onerror="window.__recoveryXSS=1">';
    await enter({ Address: hostile, Password: password }); await evaluate("document.querySelector('form').submit()");
    await wait("document.querySelector('[role=alert]')?.textContent.includes('valid recovery address')");
    await blank(hostile, password); assert.equal(await evaluate('window.__recoveryXSS'), undefined);
    await enter({ Address: candidate, Password: password }); await submit();
    await wait("location.pathname === '/web/recovery-address/verify' && document.querySelector('#recovery-token') !== null");
    const token = await proof(); assert.match(token, /^[A-Za-z0-9_-]{43}$/);
    await blank(token, password); assert.deepEqual(await state(), pendingState);
    console.log('notes recovery browser: shared send budget and secret omission');
    await page('Page.navigate', { url: base + '/web/recovery-address' }); await wait("document.querySelector('#recovery-address-input') !== null");
    await enter({ Address: candidate, Password: password }); await submit();
    await wait("document.querySelector('[role=alert]')?.textContent.includes('Too many confirmation requests')");
    await blank(token, password); assert.deepEqual(await state(), pendingState);
    await evaluate("document.querySelector('a[href=\"/web/recovery-address/verify\"]').click()");
    await wait("document.querySelector('#recovery-token') !== null");
    await enter({ Token: 'A'.repeat(43), Password: password }); await submit();
    await wait("document.querySelector('[role=alert]')?.textContent.includes('Unable to confirm')");
    await blank(token, password); assert.deepEqual(await state(), pendingState);
    for (const [name,width,height,mobile] of [['desktop',1440,1000,false],['mobile',390,844,true]]) {
      await page('Emulation.setDeviceMetricsOverride', { width,height,deviceScaleFactor: 1,mobile });
      assert.equal(await evaluate('document.documentElement.scrollWidth <= innerWidth'), true, 'recovery form overflowed viewport');
      await screenshot('notes-recovery-' + name + '.png');
    }
    console.log('notes recovery browser: confirmation, PRG, reload and replay');
    await enter({ Token: token, Password: password }); await submit();
    await wait("location.pathname === '/web/recovery-address/complete' && document.querySelector('h1')?.textContent === 'Recovery address updated'");
    const completed = { pending: 0,sent: 1,changes: 1,address: candidate,resets: 0 };
    assert.deepEqual(await state(), completed);
    assert.equal(await evaluate("document.querySelectorAll('form,input').length"), 0);
    await page('Page.reload'); await wait("document.querySelector('h1')?.textContent === 'Recovery address updated'");
    assert.deepEqual(await state(), completed);
    await page('Page.navigate', { url: base + '/web/recovery-address/verify' }); await wait("document.querySelector('#recovery-token') !== null");
    await enter({ Token: token, Password: password }); await submit();
    await wait("document.querySelector('[role=alert]')?.textContent.includes('Unable to confirm')");
    await blank(token,password); assert.deepEqual(await state(), completed);
    assert(browserRequests.every(url => !url.includes(token) && !url.includes(password) && !url.includes('wrong-recovery-password')), 'browser put recovery secrets in a URL');
    console.log('kranbelk notes recovery address HTML browser integration ok');
  }
} finally {
  if (socket) socket.close();
  await stop(chrome); await stop(backend);
  await rm(temporary, { recursive: true, force: true });
}
