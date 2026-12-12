/* NILE SAVE — تحميل الفيديوهات والملفات */
(() => {
  'use strict';

  const $ = (s, r = document) => r.querySelector(s);
  const $$ = (s, r = document) => Array.from(r.querySelectorAll(s));

  const MEDIA_EXT = /\.(mp4|webm|m4v|mov|mkv|m3u8|mp3|m4a|aac|ogg|wav|flac|ts)(?:[?#]|$)/i;

  /* ------------------------------------------------------- link safety */

  const LOCAL_HOST = /^(localhost|.*\.localhost|.*\.local|.*\.internal|.*\.home\.arpa)$/i;

  // isPublicUrl: بس http/https على عنوان عام. بيمنع أي رابط جوّه الشبكة
  // الداخلية إنه يتحط في الصفحة أو يتحمّل.
  function isPublicUrl(u) {
    let p;
    try { p = new URL(u, location.href); } catch (e) { return false; }
    if (p.protocol !== 'http:' && p.protocol !== 'https:') return false;
    const h = p.hostname.replace(/^\[|\]$/g, '').toLowerCase();
    if (!h) return false;
    if (LOCAL_HOST.test(h)) return false;
    if (/^\d+\.\d+\.\d+\.\d+$/.test(h)) {
      const o = h.split('.').map(Number);
      if (o[0] === 0 || o[0] === 10 || o[0] === 127) return false;
      if (o[0] === 169 && o[1] === 254) return false;
      if (o[0] === 172 && o[1] >= 16 && o[1] <= 31) return false;
      if (o[0] === 192 && o[1] === 168) return false;
      if (o[0] === 100 && o[1] >= 64 && o[1] <= 127) return false;
      if (o[0] >= 224) return false;
    }
    if (h === '::1' || h === '::' || /^f[cd][0-9a-f]{2}:/.test(h) || /^fe80:/.test(h)) return false;
    return true;
  }

  // safeHref: الرابط اللي بيتحط في href لازم يكون http/https بس.
  function safeHref(u) {
    try {
      const p = new URL(u, location.href);
      return (p.protocol === 'http:' || p.protocol === 'https:') ? p.href : null;
    } catch (e) { return null; }
  }

  /* ------------------------------------------------------------------ tabs */

  const PANELS = { link: '#panel-link', browse: '#panel-browse', lib: '#panel-lib' };

  function showTab(name) {
    $$('.tab').forEach(b => {
      const on = b.dataset.tab === name;
      b.classList.toggle('active', on);
      b.setAttribute('aria-selected', on ? 'true' : 'false');
    });
    Object.entries(PANELS).forEach(([k, sel]) => { $(sel).hidden = k !== name; });
    if (name === 'lib') renderLibrary();
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  $$('.tab').forEach(b => b.addEventListener('click', () => showTab(b.dataset.tab)));

  /* --------------------------------------------------------------- helpers */

  function toast(msg, kind) {
    const t = $('#toast');
    t.textContent = msg;
    t.className = 'toast' + (kind ? ' ' + kind : '');
    t.hidden = false;
    clearTimeout(toast._t);
    toast._t = setTimeout(() => { t.hidden = true; }, 3800);
  }

  function fmtSize(b) {
    if (b === null || b === undefined || isNaN(b)) return '';
    if (b < 1024) return b + ' بايت';
    if (b < 1048576) return (b / 1024).toFixed(0) + ' كيلوبايت';
    if (b < 1073741824) return (b / 1048576).toFixed(1) + ' ميجا';
    return (b / 1073741824).toFixed(2) + ' جيجا';
  }

  function fileNameFromUrl(u, fallback) {
    fallback = fallback || 'video.mp4';
    try {
      const p = new URL(u, location.href).pathname;
      let n = decodeURIComponent(p.split('/').filter(Boolean).pop() || '');
      n = n.replace(/[\\/:*?"<>|]+/g, '_').trim();
      if (!n) n = fallback;
      if (!/\.[a-z0-9]{2,5}$/i.test(n)) n += '.' + fallback.split('.').pop();
      return n.slice(0, 120);
    } catch (e) { return fallback; }
  }

  function typeFor(name, serverType) {
    const ext = (name.split('.').pop() || '').toLowerCase();
    const map = {
      mp4: 'video/mp4', m4v: 'video/mp4', mov: 'video/quicktime', webm: 'video/webm',
      mkv: 'video/x-matroska', ts: 'video/mp2t', m3u8: 'application/vnd.apple.mpegurl',
      mp3: 'audio/mpeg', m4a: 'audio/mp4', aac: 'audio/aac', ogg: 'audio/ogg',
      wav: 'audio/wav', flac: 'audio/flac'
    };
    if (serverType && /^(video|audio)\//.test(serverType)) return serverType.split(';')[0];
    return map[ext] || serverType || 'application/octet-stream';
  }

  function explain(e) {
    if (!e) return 'حصل خطأ';
    if (e.name === 'AbortError') return 'تم الإلغاء';
    const m = String(e.message || e);
    if (e.name === 'TypeError' || /Failed to fetch|NetworkError|Load failed/i.test(m)) {
      return 'المصدر ده مش بيسمح بالتحميل من المتصفح. جرّب زرار «فتح» أو رابط مباشر.';
    }
    return m;
  }

  /* ------------------------------------------------------------- progress UI */

  function makeProg(host, name) {
    const wrap = document.createElement('div');
    wrap.className = 'prog';
    wrap.style.borderTop = '0';
    wrap.style.paddingTop = '10px';
    wrap.innerHTML =
      '<div class="prog-head"><span class="prog-name"></span><span class="prog-pct">0%</span></div>' +
      '<div class="bar"><i></i></div>' +
      '<div class="prog-foot"><span class="meta"></span><button class="btn ghost small" type="button">إلغاء</button></div>';
    host.appendChild(wrap);

    const nameEl = wrap.querySelector('.prog-name');
    const pctEl = wrap.querySelector('.prog-pct');
    const barEl = wrap.querySelector('.bar i');
    const metaEl = wrap.querySelector('.meta');
    const cancelEl = wrap.querySelector('button');
    nameEl.textContent = name || 'جارٍ التحميل…';

    const ac = new AbortController();
    cancelEl.addEventListener('click', () => {
      ac.abort();
      wrap.remove();
    });

    return {
      signal: ac.signal,
      setName(t) { nameEl.textContent = t; },
      set(p, meta) {
        const pct = Math.max(0, Math.min(100, Math.round((p || 0) * 100)));
        pctEl.textContent = pct + '%';
        barEl.style.width = pct + '%';
        if (meta !== undefined) metaEl.textContent = meta;
      },
      done() { wrap.remove(); },
      fail(msg) {
        pctEl.textContent = 'فشل';
        pctEl.style.color = 'var(--red)';
        barEl.style.background = 'var(--red)';
        metaEl.textContent = msg || 'حصل خطأ';
        cancelEl.textContent = 'إغلاق';
        cancelEl.onclick = () => wrap.remove();
      }
    };
  }

  /* ------------------------------------------------------------- downloading */

  async function fetchBlob(url, opts) {
    opts = opts || {};
    const res = await fetch(url, { mode: 'cors', credentials: 'omit', signal: opts.signal });
    if (!res.ok) throw new Error('الخادم رجّع ' + res.status);
    const serverType = res.headers.get('content-type') || '';
    const total = Number(res.headers.get('content-length') || 0);

    if (!res.body || !total) {
      const buf = await res.arrayBuffer();
      if (opts.onProgress) opts.onProgress(1, buf.byteLength, buf.byteLength);
      return { blob: new Blob([buf], { type: serverType }), type: serverType };
    }

    const reader = res.body.getReader();
    const chunks = [];
    let got = 0;
    for (;;) {
      const step = await reader.read();
      if (step.done) break;
      chunks.push(step.value);
      got += step.value.length;
      if (opts.onProgress) opts.onProgress(Math.min(1, got / total), got, total);
    }
    return { blob: new Blob(chunks, { type: serverType }), type: serverType };
  }

  function absUrl(u, base) {
    try { return new URL(u, base).href; } catch (e) { return null; }
  }

  async function loadPlaylist(url, signal) {
    const res = await fetch(url, { mode: 'cors', credentials: 'omit', signal });
    if (!res.ok) throw new Error('الخادم رجّع ' + res.status);
    return { text: await res.text(), base: res.url || url };
  }

  function parseMaster(text, base) {
    const lines = text.split(/\r?\n/).map(s => s.trim());
    const out = [];
    for (let i = 0; i < lines.length; i++) {
      if (!lines[i].startsWith('#EXT-X-STREAM-INF')) continue;
      const bw = (/BANDWIDTH=(\d+)/.exec(lines[i]) || [])[1];
      const res = (/RESOLUTION=(\d+x\d+)/.exec(lines[i]) || [])[1];
      let j = i + 1;
      while (j < lines.length && (!lines[j] || lines[j].startsWith('#'))) j++;
      if (j < lines.length) {
        const u = absUrl(lines[j], base);
        if (u) out.push({ url: u, bandwidth: bw ? Number(bw) : 0, resolution: res || '' });
      }
    }
    return out;
  }

  function parseSegments(text, base) {
    return text.split(/\r?\n/)
      .map(s => s.trim())
      .filter(s => s && !s.startsWith('#'))
      .map(s => absUrl(s, base))
      .filter(Boolean);
  }

  async function downloadSegments(segs, prog) {
    const parts = [];
    for (let i = 0; i < segs.length; i++) {
      prog.set(i / segs.length, 'الجزء ' + (i + 1) + ' من ' + segs.length);
      const res = await fetch(segs[i], { mode: 'cors', credentials: 'omit', signal: prog.signal });
      if (!res.ok) throw new Error('الجزء ' + (i + 1) + ' فشل: ' + res.status);
      parts.push(await res.arrayBuffer());
    }
    prog.set(1, 'جارٍ التجميع…');
    return new Blob(parts, { type: 'video/mp2t' });
  }

  async function finishDownload(blob, name, prog, serverType) {
    const type = typeFor(name, serverType);
    const rec = {
      id: 'f' + Date.now().toString(36) + Math.random().toString(36).slice(2, 7),
      name: name,
      type: type,
      size: blob.size,
      ts: Date.now(),
      blob: blob
    };
    try { await putFile(rec); } catch (e) { console.warn('library save failed', e); }
    saveToPhone(blob, name);
    prog.done();
    await refreshLibCount();
    toast('تم التحميل: ' + name + ' (' + fmtSize(blob.size) + ')', 'ok');
  }

  function saveToPhone(blob, name) {
    try {
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = name;
      a.rel = 'noopener';
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 60000);
    } catch (e) { console.warn(e); }
  }

  async function startDownload(url, hintName, host) {
    const name = hintName || fileNameFromUrl(url);
    const prog = makeProg(host, name);
    try {
      if (/\.m3u8(?:[?#]|$)/i.test(url)) {
        const { text, base } = await loadPlaylist(url, prog.signal);
        const variants = parseMaster(text, base);
        if (variants.length > 1) {
          prog.done();
          showTab('link');
          urlInput.value = url;
          showQualities(variants);
          return;
        }
        const segs = parseSegments(text, base);
        if (!segs.length) throw new Error('ملف التشغيل فاضي أو مش مدعوم');
        if (segs.length > 4000) throw new Error('الملف طويل جدًا على المتصفح');
        const blob = await downloadSegments(segs, prog);
        await finishDownload(blob, name.replace(/\.m3u8$/i, '.ts'), prog, 'video/mp2t');
      } else {
        const out = await fetchBlob(url, {
          signal: prog.signal,
          onProgress: (p, got, total) => prog.set(p, fmtSize(got) + (total ? ' من ' + fmtSize(total) : ''))
        });
        await finishDownload(out.blob, name, prog, out.type);
      }
    } catch (e) {
      if (e && e.name === 'AbortError') { prog.done(); return; }
      prog.fail(explain(e));
    }
  }

  /* --------------------------------------------------------- link tab (1) */

  const urlInput = $('#urlInput');
  const goBtn = $('#goBtn');

  function showQualities(variants) {
    const box = $('#qualities');
    const list = $('#qualityList');
    list.innerHTML = '';
    variants.sort((a, b) => (b.bandwidth || 0) - (a.bandwidth || 0));
    variants.forEach(v => {
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'q-btn';
      const label = v.resolution ? v.resolution.replace('x', '×') : 'جودة ' + (v.bandwidth ? Math.round(v.bandwidth / 1000) + 'k' : '?');
      const mbps = v.bandwidth ? (v.bandwidth / 1e6).toFixed(1) + ' ميجابت/ث' : '';
      b.innerHTML = '<span></span><span class="q-sub"></span>';
      b.firstChild.textContent = label;
      b.lastChild.textContent = mbps;
      b.addEventListener('click', () => {
        box.hidden = true;
        const nm = 'video-' + (v.resolution ? v.resolution.split('x')[1] + 'p' : 'hls') + '.ts';
        startDownload(v.url, nm, $('#progLinkHost'));
      });
      list.appendChild(b);
    });
    box.hidden = false;
  }

  async function handleLink() {
    const raw = (urlInput.value || '').trim();
    if (!raw) { toast('حطّ الرابط الأول'); urlInput.focus(); return; }
    let url;
    try { url = new URL(raw.includes('://') ? raw : 'https://' + raw); } catch (e) { toast('الرابط مش صحيح'); return; }
    urlInput.value = url.href;

    $('#qualities').hidden = true;
    $('#foundInline').hidden = true;
    $('#progLinkHost').innerHTML = '';

    if (MEDIA_EXT.test(url.href)) {
      startDownload(url.href, null, $('#progLinkHost'));
      return;
    }
    // رابط صفحة: نبحث عن الميديا اللي فيها
    await scanPage(url.href, $('#foundInline'), $('#progLinkHost'), $('#goBtn'));
  }

  goBtn.addEventListener('click', handleLink);
  urlInput.addEventListener('keydown', e => { if (e.key === 'Enter') handleLink(); });

  $('#pasteBtn').addEventListener('click', async () => {
    try {
      const txt = await navigator.clipboard.readText();
      if (txt) { urlInput.value = txt.trim(); urlInput.focus(); }
    } catch (e) {
      urlInput.focus();
      toast('الصق الرابط في الخانة');
    }
  });

  /* ------------------------------------------------------- browse tab (2) */

  const pageInput = $('#pageInput');
  const scanBtn = $('#scanBtn');

  async function scanPage(pageUrl, foundEl, progHost, btn) {
    const stateEl = foundEl === $('#found') ? $('#scanState') : null;
    foundEl.innerHTML = '';
    foundEl.hidden = true;
    if (stateEl) { stateEl.hidden = false; stateEl.textContent = 'بندوّر على الملفات…'; }
    btn.disabled = true;
    try {
      const res = await fetch('/downloader/api/probe?url=' + encodeURIComponent(pageUrl));
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error((data && data.error) || ('الخادم رجّع ' + res.status));
      const items = (data.items || []).filter(it => it && isPublicUrl(it.url));
      renderFound(foundEl, items, pageUrl, progHost);
      if (stateEl) {
        stateEl.hidden = false;
        stateEl.textContent = items.length
          ? 'لقينا ' + items.length + ' ملف في: ' + (data.title || pageUrl)
          : 'مفيش ملفات ظاهرة في الصفحة دي. لو الصفحة بتحمّل الفيديو بجافاسكريبت بس، استخدم زرار «فتح».';
      }
    } catch (e) {
      if (stateEl) { stateEl.hidden = false; stateEl.textContent = 'مقدرتش أقرا الصفحة: ' + (e.message || e); }
      else toast('مقدرتش أقرا الصفحة', 'err');
    } finally {
      btn.disabled = false;
    }
  }

  function renderFound(host, items, pageUrl, progHost) {
    host.innerHTML = '';
    if (!items.length) { host.hidden = true; return; }
    items.forEach(it => {
      const row = document.createElement('div');
      row.className = 'media';
      const isAudio = /\.(mp3|m4a|aac|ogg|wav|flac)(?:[?#]|$)/i.test(it.url);
      row.innerHTML =
        '<div class="media-ico' + (isAudio ? ' audio' : '') + '"></div>' +
        '<div class="media-body"><div class="media-name"></div><div class="media-sub"></div></div>' +
        '<div class="lib-actions">' +
        '<button class="btn primary small" type="button">تحميل</button>' +
        '<a class="btn ghost small" target="_blank" rel="noopener">فتح</a>' +
        '</div>';
      row.querySelector('.media-ico').textContent = isAudio ? '♪' : (it.kind === 'hls' ? 'HLS' : '▶');
      row.querySelector('.media-name').textContent = it.name || fileNameFromUrl(it.url);
      row.querySelector('.media-sub').textContent = it.label || it.url;
      const link = row.querySelector('a');
      const href = safeHref(it.url);
      if (href) link.href = href; else link.removeAttribute('href');
      const btn = row.querySelector('button');
      btn.addEventListener('click', () => {
        const box = document.createElement('div');
        row.appendChild(box);
        startDownload(it.url, it.name, box);
      });
      host.appendChild(row);
    });
    host.hidden = false;
  }

  scanBtn.addEventListener('click', async () => {
    const raw = (pageInput.value || '').trim();
    if (!raw) { toast('حطّ رابط الصفحة الأول'); pageInput.focus(); return; }
    let url;
    try { url = new URL(raw.includes('://') ? raw : 'https://' + raw); } catch (e) { toast('الرابط مش صحيح'); return; }
    pageInput.value = url.href;
    await scanPage(url.href, $('#found'), $('#progLinkHost'), scanBtn);
  });

  pageInput.addEventListener('keydown', e => { if (e.key === 'Enter') scanBtn.click(); });

  $('#openPageBtn').addEventListener('click', () => {
    const raw = (pageInput.value || '').trim();
    if (!raw) { toast('حطّ رابط الصفحة الأول'); pageInput.focus(); return; }
    const u = raw.includes('://') ? raw : 'https://' + raw;
    window.open(u, '_blank', 'noopener');
  });

  /* ------------------------------------------------------------ library (3) */

  const DB_NAME = 'nile-save';
  const STORE = 'files';

  function idb() {
    return new Promise((resolve, reject) => {
      const req = indexedDB.open(DB_NAME, 1);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains(STORE)) db.createObjectStore(STORE, { keyPath: 'id' });
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  }

  async function putFile(rec) {
    const db = await idb();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(STORE, 'readwrite');
      tx.objectStore(STORE).put(rec);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
  }

  async function allFiles() {
    const db = await idb();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(STORE, 'readonly');
      const req = tx.objectStore(STORE).getAll();
      req.onsuccess = () => resolve(req.result || []);
      req.onerror = () => reject(req.error);
    });
  }

  async function delFile(id) {
    const db = await idb();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(STORE, 'readwrite');
      tx.objectStore(STORE).delete(id);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
  }

  async function refreshLibCount() {
    try {
      const files = await allFiles();
      $('#libCount').textContent = files.length;
    } catch (e) { /* ignore */ }
  }

  async function renderLibrary() {
    const list = $('#libList');
    const empty = $('#libEmpty');
    list.innerHTML = '';
    let files = [];
    try { files = await allFiles(); } catch (e) { toast('مش قادر أفتح المكتبة', 'err'); }
    files.sort((a, b) => b.ts - a.ts);
    $('#libCount').textContent = files.length;
    empty.hidden = files.length > 0;

    const total = files.reduce((s, f) => s + (f.size || 0), 0);
    $('#libSize').textContent = files.length ? files.length + ' ملف · ' + fmtSize(total) : '';

    files.forEach(f => {
      const row = document.createElement('div');
      row.className = 'lib-item';
      const isAudio = /^audio\//.test(f.type);
      row.innerHTML =
        '<div class="media-ico' + (isAudio ? ' audio' : '') + '"></div>' +
        '<div class="lib-body"><div class="lib-name"></div><div class="lib-meta"></div></div>' +
        '<div class="lib-actions">' +
        '<button class="btn ok small" type="button" data-a="play">تشغيل</button>' +
        '<button class="btn ghost small" type="button" data-a="share">مشاركة</button>' +
        '<button class="btn del small" type="button" data-a="del">حذف</button>' +
        '</div>';
      row.querySelector('.media-ico').textContent = isAudio ? '♪' : '▶';
      row.querySelector('.lib-name').textContent = f.name;
      const d = new Date(f.ts);
      row.querySelector('.lib-meta').textContent = fmtSize(f.size) + ' · ' + d.toLocaleDateString('ar-EG') + ' ' + d.toLocaleTimeString('ar-EG', { hour: '2-digit', minute: '2-digit' });

      row.querySelector('[data-a="play"]').addEventListener('click', () => playFile(f));
      row.querySelector('[data-a="share"]').addEventListener('click', () => shareFile(f));
      row.querySelector('[data-a="del"]').addEventListener('click', async () => {
        if (!confirm('تمسح «' + f.name + '» من المكتبة؟')) return;
        try { await delFile(f.id); } catch (e) { toast('مش قادر أمسح الملف', 'err'); }
        renderLibrary();
      });
      list.appendChild(row);
    });
  }

  let playerUrl = null;

  function playFile(f) {
    const box = $('#player');
    const video = $('#playerVideo');
    $('#playerName').textContent = f.name;
    if (playerUrl) { URL.revokeObjectURL(playerUrl); playerUrl = null; }
    playerUrl = URL.createObjectURL(f.blob);
    video.src = playerUrl;
    box.hidden = false;
    video.play().catch(() => {});
  }

  function closePlayer() {
    const box = $('#player');
    const video = $('#playerVideo');
    video.pause();
    video.removeAttribute('src');
    video.load();
    box.hidden = true;
    if (playerUrl) { URL.revokeObjectURL(playerUrl); playerUrl = null; }
  }

  $('#playerClose').addEventListener('click', closePlayer);
  $('#player').addEventListener('click', e => { if (e.target.id === 'player') closePlayer(); });

  async function shareFile(f) {
    try {
      const file = new File([f.blob], f.name, { type: f.type || 'application/octet-stream' });
      if (navigator.canShare && navigator.canShare({ files: [file] })) {
        await navigator.share({ files: [file], title: f.name });
        return;
      }
    } catch (e) {
      if (e && e.name === 'AbortError') return;
    }
    saveToPhone(f.blob, f.name);
    toast('اتحفظ في التليفون');
  }

  /* ------------------------------------------------------------- install / SW */

  let deferredPrompt = null;
  window.addEventListener('beforeinstallprompt', e => {
    e.preventDefault();
    deferredPrompt = e;
    $('#installBtn').hidden = false;
  });
  $('#installBtn').addEventListener('click', async () => {
    if (!deferredPrompt) return;
    deferredPrompt.prompt();
    try { await deferredPrompt.userChoice; } catch (e) {}
    deferredPrompt = null;
    $('#installBtn').hidden = true;
  });
  window.addEventListener('appinstalled', () => { $('#installBtn').hidden = true; });

  if ('serviceWorker' in navigator) {
    window.addEventListener('load', () => {
      navigator.serviceWorker.register('/downloader/sw.js', { scope: '/downloader/' }).catch(() => {});
    });
  }

  /* --------------------------------------------------------- share target */

  function handleShared() {
    const q = new URLSearchParams(location.search);
    const shared = (q.get('url') || q.get('text') || q.get('title') || '').trim();
    if (!shared) return;
    const m = shared.match(/https?:\/\/[^\s"'<>]+/);
    if (!m) return;
    const link = m[0];
    history.replaceState({}, '', '/downloader/');
    if (MEDIA_EXT.test(link)) {
      showTab('link');
      urlInput.value = link;
      toast('الرابط جاهز، دوس تحميل');
    } else {
      showTab('browse');
      pageInput.value = link;
      setTimeout(() => scanBtn.click(), 120);
    }
  }

  /* ------------------------------------------------------------------ init */

  refreshLibCount();
  handleShared();
})();
