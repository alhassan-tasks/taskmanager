// The three papers under every تصالح card: rendered, toggleable, persistent.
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
  let id = 0; const pending = new Map();
  ws.addEventListener('message', (ev) => {
    const m = JSON.parse(ev.data);
    if (m.id && pending.has(m.id)) { const p = pending.get(m.id); pending.delete(m.id); m.error ? p.reject(new Error(JSON.stringify(m.error))) : p.resolve(m.result); }
  });
  const ready = new Promise((res, rej) => { ws.addEventListener('open', res); ws.addEventListener('error', rej); });
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const myId = ++id; pending.set(myId, { resolve, reject });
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
  if (r.exceptionDetails) throw new Error(JSON.stringify(r.exceptionDetails).slice(0, 400));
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

await viewport(1440, 1000, false);
await c.send('Page.navigate', { url: BASE + '/' });
await sleep(1200);
await evaluate(`document.getElementById('lEmail').value='m@test.io';document.getElementById('lPass').value='ManagerPass1';document.getElementById('loginForm').dispatchEvent(new Event('submit',{cancelable:true,bubbles:true}));'ok'`);
await sleep(1500);
await evaluate(`window.confirm = () => true; 'ok'`);

// ---------- go to التصالحات and add one file ----------
await evaluate(`[...document.querySelectorAll('#view-app .tab')].find(b=>b.dataset.tab==='cases').click();'ok'`);
await sleep(1400);
check('cases board open', (await evaluate(`document.getElementById('listTitle').textContent`)) === 'تصالحات اليوم');
await evaluate(`document.getElementById('btnNew').click();'ok'`);
await sleep(500);
await evaluate(`document.getElementById('fTitle').value='تصالح اختبار الأيقونات';document.getElementById('fDetails').value='ملف مؤقت';'ok'`);
await evaluate(`document.getElementById('taskSave').click();'ok'`);
await sleep(1800);
check('file created', (await evaluate(`document.getElementById('list').textContent`)).includes('تصالح اختبار'));

// ---------- the three papers ----------
const papers = await evaluate(`JSON.stringify([...document.querySelectorAll('#list .paper')].map(p=>p.textContent.replace(/\\s+/g,' ').trim()))`);
check('three papers on the card', JSON.parse(papers).length === 3, papers);
console.log('   papers:', papers);
check('labels are the ones he named', papers.includes('الزراعة') && papers.includes('إفادة مجلس قروي') && papers.includes('التتبع الزمني'), papers);
check('all start as not done', (await evaluate(`document.querySelectorAll('#list .paper.off').length`)) === 3);
const colours = await evaluate(`JSON.stringify([...document.querySelectorAll('#list .paper')].map(p=>getComputedStyle(p).backgroundColor))`);
console.log('   colours (off):', colours);
check('papers sit at the foot of the card', await evaluate(`(function(){const card=document.querySelector('#list .card');const row=card.querySelector('.card-stages');return !!row && card.lastElementChild === row})()`));
await shot('10-papers-desktop');

// ---------- flip الزراعة ----------
await evaluate(`[...document.querySelectorAll('#list .paper')].find(p=>p.dataset.stage==='plant').click();'ok'`);
await sleep(1500);
const after = await evaluate(`JSON.stringify([...document.querySelectorAll('#list .paper')].map(p=>p.dataset.stage+':'+(p.classList.contains('on')?'on':'off')))`);
check('الزراعة turned on, others untouched', after === JSON.stringify(['plant:on', 'council:off', 'track:off']), after);
console.log('   colours (after):', await evaluate(`JSON.stringify([...document.querySelectorAll('#list .paper')].map(p=>getComputedStyle(p).backgroundColor))`));
await shot('11-papers-one-on');

// ---------- flip the other two, then reload ----------
await evaluate(`[...document.querySelectorAll('#list .paper')].find(p=>p.dataset.stage==='council').click();'ok'`);
await sleep(1200);
await evaluate(`[...document.querySelectorAll('#list .paper')].find(p=>p.dataset.stage==='track').click();'ok'`);
await sleep(1200);
await c.send('Page.navigate', { url: BASE + '/' });
await sleep(1400);
await evaluate(`window.confirm = () => true; 'ok'`);
await evaluate(`[...document.querySelectorAll('#view-app .tab')].find(b=>b.dataset.tab==='cases').click();'ok'`);
await sleep(1600);
const reloaded = await evaluate(`JSON.stringify([...document.querySelectorAll('#list .paper')].map(p=>p.dataset.stage+':'+(p.classList.contains('on')?'on':'off')))`);
check('all three survived a reload', reloaded === JSON.stringify(['plant:on', 'council:on', 'track:on']), reloaded);
await shot('12-papers-all-on');

// ---------- mobile ----------
await viewport(390, 844, true);
await sleep(900);
const fit = await evaluate(`JSON.stringify([...document.querySelectorAll('#list .paper')].map(p=>{const r=p.getBoundingClientRect();return {l:Math.round(r.left),r:Math.round(r.right)}}))`);
const boxes = JSON.parse(fit);
check('three papers fit the phone width', boxes.length === 3 && boxes.every((b) => b.l >= 0 && b.r <= 390), fit);
check('no sideways scrolling on the phone', await evaluate(`document.documentElement.scrollWidth <= window.innerWidth + 1`));
await shot('13-papers-mobile');

// ---------- the server has it ----------
const state = await evaluate(`(async()=>{const d=await (await fetch('/api/state?board=cases',{credentials:'same-origin'})).json();const t=d.tasks.find(x=>x.title.includes('تصالح اختبار'));return JSON.stringify({plant:t.plant,council:t.council,track:t.track})})()`);
check('server row carries the three toggles', state === JSON.stringify({ plant: true, council: true, track: true }), state);

// ---------- clean up ----------
await viewport(1440, 1000, false);
await sleep(600);
await evaluate(`document.querySelector('#list button[data-act="del"]').click();'ok'`);
await sleep(1500);
check('temp file deleted', !(await evaluate(`document.getElementById('list').textContent`)).includes('تصالح اختبار'));

console.log(failures === 0 ? 'ALL PASS' : `${failures} FAILURES`);
c.close();
process.exit(failures === 0 ? 0 : 1);
