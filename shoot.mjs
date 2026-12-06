// Minimal Chrome DevTools Protocol screenshot driver.
// usage: node shoot.mjs scenarios.json
// scenario: {url, out, width, height, dpr, mobile, setup (JS string), wait (ms)}
import fs from 'node:fs';

const scenarios = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const DEBUG = 'http://127.0.0.1:9225';

async function newTarget(url) {
  const r = await fetch(`${DEBUG}/json/new?${encodeURIComponent(url)}`, { method: 'PUT' });
  return await r.json();
}

async function closeTarget(id) {
  await fetch(`${DEBUG}/json/close/${id}`).catch(() => {});
}

function connect(wsUrl) {
  const ws = new WebSocket(wsUrl);
  let id = 0;
  const pending = new Map();
  const events = [];
  ws.addEventListener('message', (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      msg.error ? reject(new Error(JSON.stringify(msg.error))) : resolve(msg.result);
    } else if (msg.method) {
      events.push(msg);
    }
  });
  const ready = new Promise((res, rej) => {
    ws.addEventListener('open', res);
    ws.addEventListener('error', rej);
  });
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const myId = ++id;
    pending.set(myId, { resolve, reject });
    ws.send(JSON.stringify({ id: myId, method, params }));
  });
  return { ready, send, events, close: () => ws.close() };
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

for (const sc of scenarios) {
  const target = await newTarget('about:blank');
  const c = connect(target.webSocketDebuggerUrl);
  await c.ready;
  await c.send('Page.enable');
  await c.send('Emulation.setDeviceMetricsOverride', {
    width: sc.width, height: sc.height, deviceScaleFactor: sc.dpr || 2,
    mobile: !!sc.mobile,
  });
  if (sc.mobile) {
    await c.send('Emulation.setTouchEmulationEnabled', { enabled: true });
    await c.send('Emulation.setUserAgentOverride', {
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1',
    });
  }
  await c.send('Page.navigate', { url: sc.url });
  await sleep(sc.loadWait || 1400);
  if (sc.setup) {
    const r = await c.send('Runtime.evaluate', { expression: sc.setup, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) console.error('setup error', sc.out, JSON.stringify(r.exceptionDetails).slice(0, 400));
  }
  await sleep(sc.wait || 1200);
  const shot = await c.send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: !!sc.full });
  fs.writeFileSync(sc.out, Buffer.from(shot.data, 'base64'));
  console.log('saved', sc.out, sc.width + 'x' + sc.height);
  c.close();
  await closeTarget(target.id);
}
process.exit(0);
