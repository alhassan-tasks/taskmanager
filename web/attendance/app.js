'use strict';

/* NILE ATTEND — حضور الموظفين
   One screen for the employee (pick your name, tap حاضر or انصراف) and one for
   the manager (today's list with times and places, the month, the staff list).
   Everything the page draws comes from /api/att/state. */

const MONTHS = ['يناير','فبراير','مارس','أبريل','مايو','يونيو','يوليو','أغسطس','سبتمبر','أكتوبر','نوفمبر','ديسمبر'];
const WEEKDAYS = ['الأحد','الاثنين','الثلاثاء','الأربعاء','الخميس','الجمعة','السبت'];

const $ = (id) => document.getElementById(id);

let S = null;              // the last state the server sent
let DAY = '';              // chosen day, empty means "today on the server"
let MONTH = '';            // chosen month
let AVIEW = 'today';       // today | month | staff
let editingStaff = null;
let pollTimer = null;
let lastJSON = '';

/* ------------------------------ helpers ------------------------------ */
function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
function pad(n) { return String(n).padStart(2, '0'); }

/* Every time and day is read in Cairo, whatever the phone's own clock is set
   to, so a record never shows a different hour on another device. */
function cairoTime(iso) {
  if (!iso) return '';
  return new Date(iso).toLocaleTimeString('en-GB', { timeZone: 'Africa/Cairo', hour: '2-digit', minute: '2-digit' });
}
function cairoDay(iso) {
  if (!iso) return '';
  return new Intl.DateTimeFormat('en-CA', { timeZone: 'Africa/Cairo', year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(iso));
}
function fmtDay(s) {
  if (!s) return '';
  const [y, m, d] = s.split('-').map(Number);
  const wd = WEEKDAYS[new Date(Date.UTC(y, m - 1, d)).getUTCDay()];
  return `${wd} ${d} ${MONTHS[m - 1]} ${y}`;
}
function minutesOf(hhmm) {
  const [h, m] = String(hhmm).split(':').map(Number);
  return h * 60 + m;
}
function hhmmOf(min) {
  const m = Math.round(min);
  return `${pad(Math.floor(m / 60) % 24)}:${pad(m % 60)}`;
}

/* ------------------------------ api ------------------------------ */
/* Long enough for the free server to wake up, and every failure says in
   Arabic that nothing was saved. */
const API_TIMEOUT_MS = 95000;

async function api(method, url, body) {
  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(), API_TIMEOUT_MS);
  let res;
  try {
    res = await fetch(url, {
      method,
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
      credentials: 'same-origin',
      cache: 'no-store',
      signal: ctrl.signal,
    });
  } catch (e) {
    if (e && e.name === 'AbortError') throw new Error('الخادم ما ردّش في وقت معقول، وما اتأكدناوش إن التسجيل تم');
    throw new Error('مفيش اتصال بالإنترنت، ما اتسجلش حاجة. جرّب تاني');
  } finally {
    clearTimeout(timer);
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || `حصلت مشكلة (${res.status})، ما اتسجلش حاجة`);
    err.status = res.status;
    throw err;
  }
  return data;
}

function toast(msg) {
  const el = $('toast');
  el.textContent = msg;
  el.hidden = false;
  clearTimeout(el._t);
  el._t = setTimeout(() => { el.hidden = true; }, 3200);
}

/* A failed save stays on screen until it is closed: a three-second toast is
   gone before he looks up, and then the save looks like it worked. */
function opError(msg) {
  let el = $('opError');
  if (!el) {
    el = document.createElement('div');
    el.id = 'opError';
    el.className = 'op-error';
    el.setAttribute('role', 'alert');
    el.innerHTML = '<span class="op-error-text"></span>' +
      '<button type="button" class="op-error-x" aria-label="إخفاء التنبيه">إخفاء</button>';
    el.querySelector('.op-error-x').addEventListener('click', () => { el.hidden = true; });
    document.body.appendChild(el);
  }
  el.querySelector('.op-error-text').textContent = msg;
  el.hidden = false;
}
function clearOpError() {
  const el = $('opError');
  if (el) el.hidden = true;
}

/* ------------------------------ state ------------------------------ */
async function load(force) {
  const p = new URLSearchParams();
  if (DAY) p.set('day', DAY);
  if (MONTH) p.set('month', MONTH);
  const data = await api('GET', '/api/att/state' + (p.toString() ? '?' + p.toString() : ''));
  const json = JSON.stringify(data);
  if (!force && json === lastJSON) return;
  lastJSON = json;
  S = data;
  DAY = data.day;
  MONTH = data.month;
  render();
}

function startPolling() {
  stopPolling();
  pollTimer = setInterval(() => {
    if (document.visibilityState === 'visible') load(false).catch(() => {});
  }, 20000);
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') load(false).catch(() => {});
  });
}
function stopPolling() {
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = null;
}

/* ------------------------------ screens ------------------------------ */
function showScreen(which) {
  const admin = which === 'admin';
  $('screen-checkin').hidden = admin;
  $('screen-admin').hidden = !admin;
  $('btnAdmin').hidden = admin || !(S && S.isManager);
  $('btnBack').hidden = !admin;
  $('barSub').textContent = admin ? 'لوحة المدير: الحضور والغياب واللوكيشن' : 'سجّل حضورك وانصرافك من موبايلك';
  if (admin) renderAdmin();
  window.scrollTo({ top: 0 });
}

/* ------------------------------ the employee screen ------------------------------ */
function personName(id) {
  const p = (S.people || []).find((x) => x.id === id);
  if (p) return p.name;
  const st = (S.staff || []).find((x) => x.id === id);
  return st ? st.name : '';
}
function recordOf(staffId) {
  return (S.records || []).find((r) => r.staffId === staffId) || null;
}

function renderCheckin() {
  const sel = $('who');
  const people = S.people || [];
  const remembered = sel.value || localStorage.getItem('att.staff') || S.myStaffId || '';
  sel.innerHTML = people.length
    ? people.map((p) => `<option value="${esc(p.id)}">${esc(p.name)}</option>`).join('')
    : `<option value="">لا يوجد موظفون في القائمة</option>`;
  if (remembered && people.some((p) => p.id === remembered)) sel.value = remembered;
  else if (people.length) sel.value = people[0].id;

  const c = S.counts || { present: 0, absent: 0, total: 0 };
  $('cPresent').textContent = c.present;
  $('cAbsent').textContent = c.absent;
  $('cTotal').textContent = c.total;
  $('dayLabel').textContent = fmtDay(S.day);

  const person = people.find((p) => p.id === sel.value) || null;
  const needsCode = !!(person && person.codeRequired);
  $('codeWrap').hidden = !needsCode;
  if (!needsCode) $('codeInput').value = '';

  const rec = recordOf(sel.value);
  const st = $('myState');
  if (!people.length) {
    st.className = 'mystate warn';
    st.textContent = 'القايمة فاضية. المدير يضيف الموظفين من «لوحة المدير».';
  } else if (rec && rec.inAt && rec.outAt) {
    st.className = 'mystate ok';
    st.textContent = `سجلت حضورك ${cairoTime(rec.inAt)} وانصرافك ${cairoTime(rec.outAt)}`;
  } else if (rec && rec.inAt) {
    st.className = 'mystate ok';
    st.textContent = `سجلت حضورك الساعة ${cairoTime(rec.inAt)} — لما تمشي اضغط انصراف`;
  } else if (rec && rec.outAt) {
    st.className = 'mystate warn';
    st.textContent = `سجلت انصرافك ${cairoTime(rec.outAt)} من غير حضور`;
  } else {
    st.className = 'mystate';
    st.textContent = 'لسه ما سجلتش حضورك النهارده';
  }

  const rows = (S.records || [])
    .filter((r) => r.inAt || r.outAt)
    .map((r) => {
      const name = personName(r.staffId);
      if (!name) return '';
      const tags = [];
      if (r.inAt) tags.push(`<span class="tag in">حضور ${cairoTime(r.inAt)}</span>`);
      if (r.outAt) tags.push(`<span class="tag out">انصراف ${cairoTime(r.outAt)}</span>`);
      return `<div class="who">
        <span class="ava" aria-hidden="true">${esc(name.trim().charAt(0))}</span>
        <span class="nm">${esc(name)}</span>
        <span class="times">${tags.join('')}</span>
      </div>`;
    })
    .filter(Boolean);
  $('todayList').innerHTML = rows.length
    ? rows.join('')
    : `<div class="empty-list">لسه محدش سجل حضوره النهارده.</div>`;
}

/* ------------------------------ location ------------------------------ */
function getPosition() {
  return new Promise((resolve, reject) => {
    if (!navigator.geolocation) {
      reject(new Error('المتصفح ده مش بيدعم تحديد الموقع. افتح اللينك من موبايلك بـ Chrome.'));
      return;
    }
    navigator.geolocation.getCurrentPosition(
      (pos) => resolve(pos.coords),
      (e) => {
        if (e && e.code === 1) {
          reject(new Error('لازم تسمح للمتصفح بالوصول للموقع: من علامة القفل جنب اللينك فوق → الموقع (Location) → سماح، وبعدين اضغط تاني.'));
        } else if (e && e.code === 2) {
          reject(new Error('مش قادرين نحدد موقعك دلوقتي. اتأكد إن اللوكيشن مفتوح في الموبايل وجرّب تاني.'));
        } else {
          reject(new Error('تحديد الموقع خد وقت طويل. جرّب تاني وأنت قريب من الشبكة أو في مكان مفتوح.'));
        }
      },
      { enableHighAccuracy: true, timeout: 25000, maximumAge: 0 }
    );
  });
}

async function mark(kind, btn) {
  if (!S) return;
  const id = $('who').value;
  if (!id) { opError('اختار اسمك الأول'); return; }
  const person = (S.people || []).find((p) => p.id === id) || null;
  const code = $('codeInput').value.trim();
  if (person && person.codeRequired && !code) { opError('اكتب الكود الشخصي بتاعك الأول'); return; }
  if (btn.dataset.busy === '1') return;
  btn.dataset.busy = '1';
  btn.disabled = true;
  const other = kind === 'in' ? $('btnOut') : $('btnIn');
  other.disabled = true;
  clearOpError();
  try {
    const coords = await getPosition();
    const body = { lat: coords.latitude, lon: coords.longitude, acc: coords.accuracy || 0 };
    if (person && person.codeRequired) body.code = code;
    const saved = await api('POST', `/api/att/${id}/${kind}`, body);
    $('codeInput').value = '';
    await load(true);
    if (saved && saved.outside) {
      toast(kind === 'in' ? 'تم تسجيل حضورك — بس أنت خارج نطاق موقع العمل' : 'تم تسجيل انصرافك — خارج نطاق موقع العمل');
    } else {
      toast(kind === 'in' ? 'تم تسجيل حضورك' : 'تم تسجيل انصرافك');
    }
  } catch (e) {
    if (e.status === 409) {
      opError(e.message);
      await load(true).catch(() => {});
    } else {
      opError('لم يتم الحفظ: ' + e.message);
    }
  } finally {
    btn.dataset.busy = '';
    btn.disabled = false;
    other.disabled = false;
  }
}

/* ------------------------------ the manager screen ------------------------------ */
function staffById() {
  const map = {};
  (S.staff || []).forEach((s) => { map[s.id] = s; });
  return map;
}

function renderTodayAdmin() {
  const c = S.counts || { present: 0, absent: 0, total: 0 };
  $('aPresent').textContent = c.present;
  $('aAbsent').textContent = c.absent;
  $('aTotal').textContent = c.total;
  $('dayPick').value = S.day;
  $('adminDayLabel').textContent = fmtDay(S.day);

  const byId = {};
  (S.dayRecords || []).forEach((r) => { byId[r.staffId] = r; });
  const staff = (S.staff || []).slice().sort((a, b) => (a.active === b.active ? a.name.localeCompare(b.name, 'ar') : (a.active ? -1 : 1)));
  if (!staff.length) {
    $('dayBody').innerHTML = `<tr><td colspan="6" class="muted-cell">مفيش موظفين في القايمة. ضيفهم من قسم «الموظفون».</td></tr>`;
    return;
  }
  $('dayBody').innerHTML = staff.map((s) => {
    const r = byId[s.id];
    const inT = r && r.in ? cairoTime(r.in.at) : '';
    const outT = r && r.out ? cairoTime(r.out.at) : '';
    const mark = r && r.in ? r.in : (r && r.out ? r.out : null);
    const acc = mark && mark.acc ? `±${Math.round(mark.acc)} م` : '';
    const away = r && r.outside
      ? `<span class="tag outside">خارج النطاق${r.dist >= 0 ? ' · ' + Math.round(r.dist) + ' م' : ''}</span> `
      : (r && r.dist >= 0 ? `<span class="muted-cell">${Math.round(r.dist)} م من موقع العمل</span> ` : '');
    const map = mark
      ? `<a class="map" href="https://www.google.com/maps?q=${mark.lat},${mark.lon}" target="_blank" rel="noopener">افتح الموقع</a>
         <span class="coords">${mark.lat.toFixed(5)}, ${mark.lon.toFixed(5)}</span>`
      : '<span class="muted-cell">—</span>';
    return `<tr>
      <td>${esc(s.name)}${s.active ? '' : ' <span class="off">(موقوف)</span>'}</td>
      <td class="num">${inT || '<span class="muted-cell">—</span>'}</td>
      <td class="num">${outT || '<span class="muted-cell">—</span>'}</td>
      <td class="num">${acc || '<span class="muted-cell">—</span>'}</td>
      <td>${away}${map}</td>
      <td>${r ? `<button class="btn link danger" data-del="${esc(r.id)}" type="button">حذف</button>` : ''}</td>
    </tr>`;
  }).join('');
}

/* Working days are the days someone actually attended, so a holiday or a
   weekend nobody came in is not counted as absence for everyone. */
function monthStats() {
  const recs = (S.monthRecords || []).filter((r) => r.in);
  const workDays = [...new Set(recs.map((r) => r.day))]
    .filter((d) => d.startsWith(MONTH) && d <= S.today)
    .sort();
  const monthStart = `${MONTH}-01`;
  return (S.staff || []).map((s) => {
    const mine = recs.filter((r) => r.staffId === s.id);
    const attended = new Set(mine.map((r) => r.day));
    const from = cairoDay(s.createdAt) > monthStart ? cairoDay(s.createdAt) : monthStart;
    const absent = workDays.filter((d) => d >= from && d <= S.today && !attended.has(d)).length;
    const avg = mine.length
      ? hhmmOf(mine.reduce((sum, r) => sum + minutesOf(cairoTime(r.in.at)), 0) / mine.length)
      : '';
    return { staff: s, days: mine.length, absent, avg };
  });
}

function renderMonthAdmin() {
  $('monthPick').value = MONTH;
  const rows = monthStats();
  $('monthBody').innerHTML = rows.length
    ? rows.map((r) => `<tr>
        <td>${esc(r.staff.name)}${r.staff.active ? '' : ' <span class="off">(موقوف)</span>'}</td>
        <td class="num">${r.days}</td>
        <td class="num">${r.absent}</td>
        <td class="num">${r.avg || '<span class="muted-cell">—</span>'}</td>
      </tr>`).join('')
    : `<tr><td colspan="4" class="muted-cell">مفيش موظفين في القايمة.</td></tr>`;
}

function renderStaffAdmin() {
  const staff = S.staff || [];
  $('staffBody').innerHTML = staff.length
    ? staff.map((s) => `<tr>
        <td>${esc(s.name)}</td>
        <td class="num">${s.phone ? esc(s.phone) : '<span class="muted-cell">—</span>'}</td>
        <td class="num">${s.code ? esc(s.code) + (s.requireCode ? '' : ' <span class="muted-cell">(مش مطلوب)</span>') : '<span class="muted-cell">—</span>'}</td>
        <td>${s.active ? '<span class="on">على القايمة</span>' : '<span class="off">موقوف</span>'}</td>
        <td><button class="btn link" data-edit="${esc(s.id)}" type="button">تعديل</button>
            <button class="btn link danger" data-staffdel="${esc(s.id)}" type="button">حذف</button></td>
      </tr>`).join('')
    : `<tr><td colspan="5" class="muted-cell">مفيش موظفين لسه. اضغط «+ موظف جديد» أو استورد الأسماء من NILE TASK.</td></tr>`;
}

function renderSettings() {
  const s = S.settings || { set: false };
  if (s.set) {
    if (!$('wLat').value) $('wLat').value = s.lat.toFixed(6);
    if (!$('wLon').value) $('wLon').value = s.lon.toFixed(6);
    if (!$('wRadius').value) $('wRadius').value = String(Math.round(s.radius || 150));
    $('settingsState').textContent = `موقع العمل محفوظ · النطاق ${Math.round(s.radius)} متر`;
    $('settingsState').className = 'hint';
  } else {
    $('settingsState').textContent = 'موقع العمل مش متحدد — كل التسجيلات بتتحفظ من غير علامة «خارج النطاق».';
    $('settingsState').className = 'hint warn';
    if (!$('wRadius').value) $('wRadius').value = '150';
  }
}

function renderAdmin() {
  if (!S || !S.isManager) return;
  document.querySelectorAll('.subtab').forEach((b) => b.classList.toggle('is-on', b.dataset.view === AVIEW));
  $('view-today').hidden = AVIEW !== 'today';
  $('view-month').hidden = AVIEW !== 'month';
  $('view-staff').hidden = AVIEW !== 'staff';
  $('view-settings').hidden = AVIEW !== 'settings';
  if (AVIEW === 'today') renderTodayAdmin();
  if (AVIEW === 'month') renderMonthAdmin();
  if (AVIEW === 'staff') renderStaffAdmin();
  if (AVIEW === 'settings') renderSettings();
}

function render() {
  if (!S) return;
  renderCheckin();
  if (!$('screen-admin').hidden) renderAdmin();
  if (S.isManager) $('btnAdmin').hidden = !$('screen-admin').hidden;
}

/* ------------------------------ staff form ------------------------------ */
function openStaff(s) {
  editingStaff = s ? s.id : null;
  $('staffTitle').textContent = s ? 'تعديل بيانات الموظف' : 'موظف جديد';
  $('sName').value = s ? s.name : '';
  $('sPhone').value = s ? s.phone || '' : '';
  $('sCode').value = s ? s.code || '' : '';
  $('sRequireCode').checked = s ? !!s.requireCode : false;
  $('activeWrap').hidden = !s;
  $('sActive').checked = s ? !!s.active : true;
  $('staffError').hidden = true;
  $('staffOverlay').hidden = false;
  setTimeout(() => $('sName').focus(), 40);
}
function closeStaff() {
  $('staffOverlay').hidden = true;
  editingStaff = null;
}

async function submitStaff(e) {
  e.preventDefault();
  const err = (m) => { $('staffError').textContent = m; $('staffError').hidden = false; };
  const body = {
    name: $('sName').value.trim(),
    phone: $('sPhone').value.trim(),
    code: $('sCode').value.trim(),
    requireCode: $('sRequireCode').checked,
  };
  if (!body.name) return err('اكتب اسم الموظف');
  if (body.requireCode && !body.code) return err('لو الكود مطلوب لازم تكتبه');
  if (!body.code) body.requireCode = false;
  try {
    if (editingStaff) {
      body.active = $('sActive').checked;
      await api('PUT', `/api/att/staff/${editingStaff}`, body);
      toast('تم حفظ التعديل');
    } else {
      await api('POST', '/api/att/staff', body);
      toast('تمت إضافة الموظف');
    }
    closeStaff();
    await load(true);
  } catch (er) {
    err(er.message);
  }
}

/* ------------------------------ manager sign-in ------------------------------ */
function openLogin() {
  $('loginError').hidden = true;
  $('lPass').value = '';
  $('loginOverlay').hidden = false;
  setTimeout(() => $('lEmail').focus(), 40);
}
function closeLogin() { $('loginOverlay').hidden = true; }

async function submitLogin(e) {
  e.preventDefault();
  const err = (m) => { $('loginError').textContent = m; $('loginError').hidden = false; };
  try {
    await api('POST', '/api/login', { email: $('lEmail').value.trim(), password: $('lPass').value });
    await load(true);
    if (!S.isManager) {
      err('الحساب ده مش حساب مدير. ادخل بحساب المدير اللي بتفتح بيه NILE TASK.');
      return;
    }
    closeLogin();
    showScreen('admin');
  } catch (er) {
    err(er.message);
  }
}

/* ------------------------------ wiring ------------------------------ */
document.addEventListener('DOMContentLoaded', () => {
  $('who').addEventListener('change', (e) => {
    localStorage.setItem('att.staff', e.target.value);
    renderCheckin();
  });
  $('btnIn').addEventListener('click', (e) => mark('in', e.currentTarget));
  $('btnOut').addEventListener('click', (e) => mark('out', e.currentTarget));

  $('btnAdmin').addEventListener('click', () => {
    if (S && S.isManager) showScreen('admin');
    else openLogin();
  });
  $('btnBack').addEventListener('click', () => showScreen('checkin'));

  document.querySelectorAll('.subtab').forEach((b) => b.addEventListener('click', () => {
    AVIEW = b.dataset.view;
    renderAdmin();
  }));

  $('dayPick').addEventListener('change', async (e) => {
    if (!e.target.value) return;
    DAY = e.target.value;
    await load(true);
    renderAdmin();
  });
  $('btnToday').addEventListener('click', async () => {
    DAY = S.today;
    await load(true);
    renderAdmin();
  });
  $('monthPick').addEventListener('change', async (e) => {
    if (!e.target.value) return;
    MONTH = e.target.value;
    await load(true);
    renderAdmin();
  });
  $('btnMonthPrint').addEventListener('click', () => window.print());

  $('dayBody').addEventListener('click', async (e) => {
    const b = e.target.closest('button[data-del]');
    if (!b) return;
    if (!confirm('حذف تسجيل اليوم ده؟')) return;
    try {
      await api('DELETE', `/api/att/${b.dataset.del}`);
      await load(true);
      renderAdmin();
      toast('تم حذف التسجيل');
    } catch (er) {
      opError('لم يتم الحذف: ' + er.message);
    }
  });

  $('btnAddStaff').addEventListener('click', () => openStaff(null));
  $('staffBody').addEventListener('click', async (e) => {
    const ed = e.target.closest('button[data-edit]');
    if (ed) {
      const s = staffById()[ed.dataset.edit];
      if (s) openStaff(s);
      return;
    }
    const del = e.target.closest('button[data-staffdel]');
    if (!del) return;
    const s = staffById()[del.dataset.staffdel];
    if (!s) return;
    if (!confirm(`حذف «${s.name}» وكل تسجيلات حضوره؟ مش هينفع نرجّعها.`)) return;
    try {
      await api('DELETE', `/api/att/staff/${s.id}`);
      await load(true);
      renderAdmin();
      toast('تم حذف الموظف');
    } catch (er) {
      opError('لم يتم الحذف: ' + er.message);
    }
  });
  $('btnImport').addEventListener('click', async () => {
    if (!confirm('هستورد أسماء الحسابات اللي في NILE TASK؟ الاسم الموجود مش هيتكرر.')) return;
    try {
      const r = await api('POST', '/api/att/import');
      await load(true);
      renderAdmin();
      toast(`تم استيراد ${r.added} اسم، و${r.skipped} موجودين بالفعل`);
    } catch (er) {
      opError('لم يتم الاستيراد: ' + er.message);
    }
  });

  $('btnUseHere').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    try {
      const c = await getPosition();
      $('wLat').value = c.latitude.toFixed(6);
      $('wLon').value = c.longitude.toFixed(6);
      if (!$('wRadius').value) $('wRadius').value = '150';
      toast('تم قراءة موقعك، اضغط «حفظ موقع العمل»');
    } catch (er) {
      opError(er.message);
    } finally {
      btn.disabled = false;
    }
  });
  $('btnSaveSettings').addEventListener('click', async (e) => {
    const btn = e.currentTarget;
    $('settingsError').hidden = true;
    const lat = parseFloat($('wLat').value);
    const lon = parseFloat($('wLon').value);
    const radius = parseFloat($('wRadius').value) || 150;
    if (!isFinite(lat) || !isFinite(lon)) {
      $('settingsError').textContent = 'اكتب خط العرض وخط الطول، أو اضغط «خد موقعي الحالي»';
      $('settingsError').hidden = false;
      return;
    }
    btn.disabled = true;
    try {
      await api('PUT', '/api/att/settings', { lat, lon, radius });
      await load(true);
      renderAdmin();
      toast('تم حفظ موقع العمل');
    } catch (er) {
      $('settingsError').textContent = 'لم يتم الحفظ: ' + er.message;
      $('settingsError').hidden = false;
    } finally {
      btn.disabled = false;
    }
  });

  // Typing a code is intent to use it: tick the box with it, and it stays the
  // manager's call to untick it.
  $('sCode').addEventListener('input', (e) => {
    if (e.target.value.trim()) $('sRequireCode').checked = true;
  });

  $('btnClearSettings').addEventListener('click', async () => {
    if (!confirm('مسح موقع العمل؟ بعد كده مفيش تسجيل هيتعلّم «خارج النطاق».')) return;
    try {
      await api('PUT', '/api/att/settings', { clear: true });
      $('wLat').value = ''; $('wLon').value = ''; $('wRadius').value = '150';
      await load(true);
      renderAdmin();
      toast('تم مسح موقع العمل');
    } catch (er) {
      opError('لم يتم المسح: ' + er.message);
    }
  });

  $('staffClose').addEventListener('click', closeStaff);
  $('staffCancel').addEventListener('click', closeStaff);
  $('staffForm').addEventListener('submit', submitStaff);
  $('staffOverlay').addEventListener('click', (e) => { if (e.target === $('staffOverlay')) closeStaff(); });

  $('loginClose').addEventListener('click', closeLogin);
  $('loginCancel').addEventListener('click', closeLogin);
  $('loginForm').addEventListener('submit', submitLogin);
  $('loginOverlay').addEventListener('click', (e) => { if (e.target === $('loginOverlay')) closeLogin(); });

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    if (!$('staffOverlay').hidden) closeStaff();
    if (!$('loginOverlay').hidden) closeLogin();
  });

  boot();
});

async function boot() {
  const bt = $('boot');
  try {
    await load(true);
    if (bt) bt.remove();
    startPolling();
    if ('serviceWorker' in navigator) {
      navigator.serviceWorker.register('/attendance/sw.js', { scope: '/attendance/' }).catch(() => {});
    }
  } catch (e) {
    if (bt) bt.remove();
    opError('مش قادرين نفتح التطبيق: ' + e.message);
    setTimeout(() => location.reload(), 6000);
  }
}
