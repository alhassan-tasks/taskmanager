// UI test for the NILE TASK boards: five tabs, save/edit/progress/notes/delete
// on التقنين, the failed-save message, and the stale-poll race.
import fs from 'node:fs';

const DEBUG = 'http://127.0.0.1:9225';
const BASE = 'http://127.0.0.1:8099';
const OUT = '/tmp/shots';
fs.mkdirSync(OUT, { recursive: true });

let failures = 0;
function check(name, cond, extra = '') {
  if (cond) console.log(`PASS  ${name}`);
  else { failures++; console.log(`FAIL  ${name} ${extra}`); }
}

async function newTarget(url) {
  const r = await fetch(`${DEBUG}/json/new?${encodeURIComponent(url)}`, { method: 'PUT' });
  return await r.json();
}
function connect(wsUrl) {
  const ws = new WebSocket(wsUrl);
  let id = 0;
  const pending = new Map();
  ws.addEventListener('message', (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      msg.error ? reject(new Error(JSON.stringify(msg.error))) : resolve(msg.result);
    }
  });
  const ready = new Promise((res, rej) => { ws.addEventListener('open', res); ws.addEventListener('error', rej); });
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const myId = ++id;
    pending.set(myId, { resolve, reject });
    ws.send(JSON.stringify({ id: myId, method, params }));
  });
  return { ready, send, close: () => ws.close() };
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

const target = await newTarget('about:blank');
const c = connect(target.webSocketDebuggerUrl);
await c.ready;
await c.send('Page.enable');
await c.send('Runtime.enable');

async function evaluate(expr) {
  const r = await c.send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true });
  if (r.exceptionDetails) throw new Error(JSON.stringify(r.exceptionDetails).slice(0, 500));
  return r.result.value;
}
async function shot(name) {
  const s = await c.send('Page.captureScreenshot', { format: 'png' });
  fs.writeFileSync(`${OUT}/${name}.png`, Buffer.from(s.data, 'base64'));
  console.log('shot', name);
}
async function viewport(width, height, mobile) {
  await c.send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: 2, mobile: !!mobile });
}

// ---------- login ----------
await viewport(1440, 1000, false);
await c.send('Page.navigate', { url: BASE + '/' });
await sleep(1200);
await evaluate(`document.getElementById('lEmail').value='m@test.io';document.getElementById('lPass').value='ManagerPass1';document.getElementById('loginForm').dispatchEvent(new Event('submit',{cancelable:true,bubbles:true}));'ok'`);
await sleep(1500);

check('logged in, board visible', await evaluate(`!document.getElementById('view-app').hidden`));

// ---------- the five pills ----------
const pills = await evaluate(`JSON.stringify([...document.querySelectorAll('#view-app .tab')].map(b=>b.textContent.trim()))`);
check('five pills in order', pills === JSON.stringify(['المهام', 'التتبع الزمني', 'التصالحات', 'التراخيص', 'التقنين']), pills);
const colours = await evaluate(`JSON.stringify([...document.querySelectorAll('#view-app .tab')].map(b=>getComputedStyle(b).getPropertyValue('--tab').trim()))`);
check('each pill has its own colour', new Set(JSON.parse(colours)).size === 5, colours);
console.log('   pill colours', colours);

// ---------- the tracking tab still opens ----------
await evaluate(`[...document.querySelectorAll('#view-app .tab')].find(b=>b.dataset.tab==='tracking').click();'ok'`);
await sleep(1400);
check('tracking view opened', await evaluate(`!document.getElementById('view-tracking').hidden`));
await evaluate(`[...document.querySelectorAll('#view-tracking .tab')].find(b=>b.dataset.tab==='legal').click();'ok'`);
await sleep(1400);
check('a board opens from the tracking view too', await evaluate(`!document.getElementById('view-app').hidden`));

// ---------- التقنين tab ----------
await evaluate(`[...document.querySelectorAll('#view-app .tab')].find(b=>b.dataset.tab==='legal').click();'ok'`);
await sleep(1400);
check('legal board opened', (await evaluate(`document.getElementById('listTitle').textContent`)) === 'تقنين اليوم');
check('legal tab marked on', await evaluate(`[...document.querySelectorAll('#view-app .tab')].find(b=>b.dataset.tab==='legal').classList.contains('is-on')`));
check('legal board empty to start', (await evaluate(`document.getElementById('list').textContent`)).includes('لا توجد بنود تقنين'));
await shot('01-legal-empty-desktop');

// ---------- add an item ----------
async function openNew() {
  await evaluate(`document.getElementById('btnNew').click();'ok'`);
  await sleep(500);
}
async function fillForm({ title, details, progress }) {
  await evaluate(`(function(){
    document.getElementById('fTitle').value=${JSON.stringify(title)};
    document.getElementById('fDetails').value=${JSON.stringify(details)};
    ${progress !== undefined ? `document.getElementById('fProgress').value='${progress}';` : ''}
    return 'ok';
  })()`);
}
await openNew();
await fillForm({ title: 'تقنين تجريبي — قطعة ٢٤', details: 'بند مؤقت للاختبار' });
await shot('02-legal-form-desktop');
// two taps on save in the same tick: the second must not send a second write
await evaluate(`document.getElementById('taskSave').click();document.getElementById('taskSave').click();'ok'`);
await sleep(1800);
const afterCreate = await evaluate(`document.getElementById('list').textContent`);
check('item on the legal board', afterCreate.includes('تقنين تجريبي'));
check('exactly one item after a double tap', (afterCreate.match(/تقنين تجريبي/g) || []).length === 1);
await shot('03-legal-one-item');

// ---------- edit it ----------
await evaluate(`document.querySelector('#list button[data-act="edit"]').click();'ok'`);
await sleep(500);
await evaluate(`document.getElementById('fTitle').value='تقنين تجريبي — معدل';'ok'`);
await evaluate(`document.getElementById('taskSave').click();'ok'`);
await sleep(1500);
check('edit saved', (await evaluate(`document.getElementById('list').textContent`)).includes('معدل'));

// ---------- progress ----------
await evaluate(`document.querySelector('#list button[data-act="step"][data-to="10"]').click();'ok'`);
await sleep(1200);
await evaluate(`document.querySelector('#list button[data-act="step"][data-to="20"]').click();'ok'`);
await sleep(1200);
check('progress reached 20%', (await evaluate(`document.querySelector('#list .prog-num').textContent`)) === '20%');
await shot('04-legal-progress');

// ---------- + يوم ----------
const endBefore = await evaluate(`document.querySelector('#list .emp-dates').textContent`);
await evaluate(`document.querySelector('#list button[data-act="plusday"]').click();'ok'`);
await sleep(1300);
const endAfter = await evaluate(`document.querySelector('#list .emp-dates').textContent`);
check('+ يوم moved the deadline', endBefore !== endAfter, `${endBefore} -> ${endAfter}`);

// ---------- notes ----------
await evaluate(`document.querySelector('#list button[data-act="notes"]').click();'ok'`);
await sleep(900);
await evaluate(`document.getElementById('noteBody').value='ملاحظة اختبار على التقنين';document.getElementById('noteSave').click();'ok'`);
await sleep(1500);
const notesText = await evaluate(`document.getElementById('notesList').textContent`);
check('note saved', notesText.includes('ملاحظة اختبار'));
check('one note only', (await evaluate(`document.querySelectorAll('#notesList .note-row').length`)) === 1);
await shot('05-legal-notes');
await evaluate(`document.getElementById('notesClose').click();'ok'`);
await sleep(400);

// ---------- a save that fails must say so and keep the typing ----------
await openNew();
await fillForm({ title: 'بند سيفشل حفظه', details: 'نص كتبه المدير' });
await c.send('Network.enable');
await c.send('Network.emulateNetworkConditions', { offline: true, latency: 0, downloadThroughput: 0, uploadThroughput: 0 });
await evaluate(`document.getElementById('taskSave').click();'ok'`);
await sleep(1200);
const errText = await evaluate(`document.getElementById('taskError').hidden ? '' : document.getElementById('taskError').textContent`);
check('failed save shows an Arabic error', errText.includes('لم يتم الحفظ') || errText.includes('تعذّر'), errText);
check('the form stayed open', await evaluate(`!document.getElementById('taskOverlay').hidden`));
check('the typed title is still there', (await evaluate(`document.getElementById('fTitle').value`)) === 'بند سيفشل حفظه');
await shot('06-failed-save');
await c.send('Network.emulateNetworkConditions', { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });
await evaluate(`document.getElementById('taskSave').click();'ok'`);
await sleep(1800);
check('retry after the network came back saved it once', (await evaluate(`(document.getElementById('list').textContent.match(/بند سيفشل حفظه/g)||[]).length`)) === 1);
await shot('07-retry-saved');

// ---------- the stale poll race ----------
const raceOk = await evaluate(`(async function(){
  const realFetch = window.fetch;
  let slowed = false;
  window.fetch = function(url, opts){
    if (!slowed && String(url).includes('/api/state')) {
      slowed = true;
      return new Promise((res, rej) => setTimeout(() => realFetch(url, opts).then(res, rej), 4000));
    }
    return realFetch(url, opts);
  };
  const slow = loadState(true);              // answers with the board as it is now
  await fetch('/api/tasks', {method:'POST',headers:{'Content-Type':'application/json'},credentials:'same-origin',
    body: JSON.stringify({assigneeId: document.getElementById('fAssignee').value, title:'بند سباق', details:'', start:'2026-12-01', end:'2026-12-20', board:'legal', opId:'race-1'})});
  await loadState(true);                      // answers with the new board
  const before = document.getElementById('list').textContent.includes('بند سباق');
  await slow;                                 // the old answer lands now
  await new Promise(r=>setTimeout(r,300));
  const after = document.getElementById('list').textContent.includes('بند سباق');
  window.fetch = realFetch;
  return JSON.stringify({before, after});
})()`);
const race = JSON.parse(raceOk);
check('new item visible after the save', race.before);
check('a late answer from the old poll does not wipe it', race.after, raceOk);

// ---------- mobile: five pills on screen ----------
await viewport(390, 844, true);
await sleep(900);
const fit = await evaluate(`JSON.stringify([...document.querySelectorAll('#view-app .tab')].map(b=>{const r=b.getBoundingClientRect();return {t:b.textContent.trim(), l:Math.round(r.left), r:Math.round(r.right), w:Math.round(r.width)}}))`);
const boxes = JSON.parse(fit);
check('all five pills inside the screen width', boxes.every((b) => b.l >= 0 && b.r <= 390), fit);
check('no sideways scrolling', await evaluate(`document.documentElement.scrollWidth <= window.innerWidth + 1`), await evaluate(`document.documentElement.scrollWidth+'/'+window.innerWidth`));
console.log('   mobile pills', fit);
await shot('08-legal-mobile');
await evaluate(`[...document.querySelectorAll('#view-app .tab')].find(b=>b.dataset.tab==='tasks').click();'ok'`);
await sleep(1200);
await shot('09-tasks-mobile');

// ---------- what the server really has ----------
const state = await evaluate(`(await (await fetch('/api/state?board=legal')).json()).tasks.map(t=>({title:t.title,progress:t.progress,end:t.end,notes:t.notesCount,rev:t.rev}))`);
console.log('server legal board:', JSON.stringify(state));

console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURES`);
c.close();
process.exit(failures === 0 ? 0 : 1);
