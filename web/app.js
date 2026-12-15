'use strict';

const MONTHS = ['يناير','فبراير','مارس','أبريل','مايو','يونيو','يوليو','أغسطس','سبتمبر','أكتوبر','نوفمبر','ديسمبر'];
const WEEKDAYS = ['الأحد','الاثنين','الثلاثاء','الأربعاء','الخميس','الجمعة','السبت'];

let S = { me: null, users: [], tasks: [], inquiries: [], day: '', today: '', isManager: false };
// the inquiry entry being typed on a card: {taskId, id} — id null means a new entry
let INQ_EDIT = null;
let F = { q: '', emp: '', status: '' };
let editingTaskId = null;
let taskOpId = '';
let formBase = null;   // the rev and percentage the edit form was opened with
let saveBusy = false;
let lastStateJSON = '';
let pollTimer = null;
let reportRows = [];
let reportMonth = '';

/* The page has two task boards that share one component: «المهام» for the
   employees and «التصالحات» for the reconciliation files. Same card, same
   status colours, same notes, same add/edit flow; only the list and the words
   change. */
let BOARD = 'tasks';
const BOARDS = {
  tasks: {
    title: 'متابعة مهام الموظفين',
    sub: 'لكل يوم صفحة، وما لم يكتمل ينتقل تلقائيًا إلى اليوم التالي.',
    newBtn: 'مهمة جديدة',
    listHead: 'مهام اليوم',
    todayTile: 'مهام اليوم',
    search: 'ابحث عن مهمة أو تفاصيل…',
    unit: 'مهمة',
    emptyTitle: 'لا توجد مهام في هذا اليوم',
    emptyHint: 'اضغط «مهمة جديدة» لإضافة مهمة إلى هذا اليوم.',
    emptyHintEmployee: 'لم يضف المدير مهام لهذا اليوم بعد.',
    newTitle: 'مهمة جديدة',
    editTitle: 'تعديل المهمة',
    saveBtn: 'حفظ المهمة',
    titleLabel: 'اسم المهمة',
    titlePlaceholder: 'مثال: مراجعة ملف التصاريح',
    detailsLabel: 'تفاصيل المهمة',
    titleRequired: 'أدخل اسم المهمة',
    addedOn: 'أُضيفت المهمة بتاريخ',
    willAdd: 'ستُضاف المهمة إلى صفحة',
    added: 'تمت إضافة المهمة',
  },
  cases: {
    title: 'التصالحات',
    sub: 'كل تصالح كأنه مهمة: نفس البطاقة والملاحظات والمتابعة، في قائمة مستقلة.',
    newBtn: 'تصالح جديد',
    listHead: 'تصالحات اليوم',
    todayTile: 'تصالحات اليوم',
    search: 'ابحث عن تصالح أو تفاصيل…',
    unit: 'تصالح',
    emptyTitle: 'لا توجد تصالحات في هذا اليوم',
    emptyHint: 'اضغط «تصالح جديد» لتسجيل أول تصالح.',
    emptyHintEmployee: 'لم يضف المدير تصالحات لهذا اليوم بعد.',
    newTitle: 'تصالح جديد',
    editTitle: 'تعديل التصالح',
    saveBtn: 'حفظ التصالح',
    titleLabel: 'اسم التصالح',
    titlePlaceholder: 'مثال: تصالح شعبان عبد العال',
    detailsLabel: 'تفاصيل التصالح',
    titleRequired: 'أدخل اسم التصالح',
    addedOn: 'أُضيف التصالح بتاريخ',
    willAdd: 'سيُضاف التصالح إلى صفحة',
    added: 'تمت إضافة التصالح',
  },
  licenses: {
    title: 'التراخيص',
    sub: 'كل ترخيص كأنه مهمة: نفس البطاقة والملاحظات والمتابعة، في قائمة مستقلة.',
    newBtn: 'ترخيص جديد',
    listHead: 'تراخيص اليوم',
    todayTile: 'تراخيص اليوم',
    search: 'ابحث عن ترخيص أو تفاصيل…',
    unit: 'ترخيص',
    emptyTitle: 'لا توجد تراخيص في هذا اليوم',
    emptyHint: 'اضغط «ترخيص جديد» لتسجيل أول ترخيص.',
    emptyHintEmployee: 'لم يضف المدير تراخيص لهذا اليوم بعد.',
    newTitle: 'ترخيص جديد',
    editTitle: 'تعديل الترخيص',
    saveBtn: 'حفظ الترخيص',
    titleLabel: 'اسم الترخيص',
    titlePlaceholder: 'مثال: ترخيص بناء — قطعة ٢٤',
    detailsLabel: 'تفاصيل الترخيص',
    titleRequired: 'أدخل اسم الترخيص',
    addedOn: 'أُضيف الترخيص بتاريخ',
    willAdd: 'سيُضاف الترخيص إلى صفحة',
    added: 'تمت إضافة الترخيص',
  },
  legal: {
    title: 'التقنين',
    sub: 'كل تقنين كأنه مهمة: نفس البطاقة والملاحظات والمتابعة، في قائمة مستقلة.',
    newBtn: 'تقنين جديد',
    listHead: 'تقنين اليوم',
    todayTile: 'تقنين اليوم',
    search: 'ابحث عن تقنين أو تفاصيل…',
    unit: 'تقنين',
    emptyTitle: 'لا توجد بنود تقنين في هذا اليوم',
    emptyHint: 'اضغط «تقنين جديد» لتسجيل أول بند.',
    emptyHintEmployee: 'لم يضف المدير بنود تقنين لهذا اليوم بعد.',
    newTitle: 'تقنين جديد',
    editTitle: 'تعديل التقنين',
    saveBtn: 'حفظ التقنين',
    titleLabel: 'اسم التقنين',
    titlePlaceholder: 'مثال: تقنين قطعة ٢٤ — حوض',
    detailsLabel: 'تفاصيل التقنين',
    titleRequired: 'أدخل اسم التقنين',
    addedOn: 'أُضيف التقنين بتاريخ',
    willAdd: 'سيُضاف التقنين إلى صفحة',
    added: 'تمت إضافة التقنين',
  },
  /* مكتب النيل: the office's client files. Same card, same notes, same
     progress and dates as a task; only the words say ملف instead of مهمة. */
  nile_important: {
    title: 'مكتب النيل — الملفات الهامة',
    short: 'الملفات الهامة',
    sub: 'ملفات العملاء اللي محتاجة متابعة قريبة.',
    newBtn: 'ملف جديد',
    listHead: 'الملفات الهامة',
    todayTile: 'ملفات اليوم',
    search: 'ابحث باسم العميل أو التفاصيل…',
    unit: 'ملف',
    emptyTitle: 'لا توجد ملفات في هذا اليوم',
    emptyHint: 'اضغط «ملف جديد» لإضافة أول ملف.',
    emptyHintEmployee: 'لم يضف المدير ملفات لهذا اليوم بعد.',
    newTitle: 'ملف جديد',
    editTitle: 'تعديل الملف',
    saveBtn: 'حفظ الملف',
    titleLabel: 'اسم العميل',
    titlePlaceholder: 'مثال: محمد أحمد عبد الله',
    detailsLabel: 'تفاصيل الملف',
    titleRequired: 'أدخل اسم العميل',
    addedOn: 'أُضيف الملف بتاريخ',
    willAdd: 'سيُضاف الملف إلى صفحة',
    added: 'تمت إضافة الملف',
  },
  nile_ready: {
    title: 'مكتب النيل — الجاهزة للاعتماد',
    short: 'الجاهزة للاعتماد',
    sub: 'ملفات خلصت وباقي اعتمادها.',
    newBtn: 'ملف جديد',
    listHead: 'الملفات الجاهزة للاعتماد',
    todayTile: 'ملفات اليوم',
    search: 'ابحث باسم العميل أو التفاصيل…',
    unit: 'ملف',
    emptyTitle: 'لا توجد ملفات في هذا اليوم',
    emptyHint: 'اضغط «ملف جديد» لإضافة أول ملف.',
    emptyHintEmployee: 'لم يضف المدير ملفات لهذا اليوم بعد.',
    newTitle: 'ملف جديد',
    editTitle: 'تعديل الملف',
    saveBtn: 'حفظ الملف',
    titleLabel: 'اسم العميل',
    titlePlaceholder: 'مثال: محمد أحمد عبد الله',
    detailsLabel: 'تفاصيل الملف',
    titleRequired: 'أدخل اسم العميل',
    addedOn: 'أُضيف الملف بتاريخ',
    willAdd: 'سيُضاف الملف إلى صفحة',
    added: 'تمت إضافة الملف',
  },
  nile_approved: {
    title: 'مكتب النيل — الملفات المعتمدة',
    short: 'المعتمدة',
    sub: 'ملفات اتاعتمدت وخلصت.',
    newBtn: 'ملف جديد',
    listHead: 'الملفات المعتمدة',
    todayTile: 'ملفات اليوم',
    search: 'ابحث باسم العميل أو التفاصيل…',
    unit: 'ملف',
    emptyTitle: 'لا توجد ملفات في هذا اليوم',
    emptyHint: 'اضغط «ملف جديد» لإضافة أول ملف.',
    emptyHintEmployee: 'لم يضف المدير ملفات لهذا اليوم بعد.',
    newTitle: 'ملف جديد',
    editTitle: 'تعديل الملف',
    saveBtn: 'حفظ الملف',
    titleLabel: 'اسم العميل',
    titlePlaceholder: 'مثال: محمد أحمد عبد الله',
    detailsLabel: 'تفاصيل الملف',
    titleRequired: 'أدخل اسم العميل',
    addedOn: 'أُضيف الملف بتاريخ',
    willAdd: 'سيُضاف الملف إلى صفحة',
    added: 'تمت إضافة الملف',
  },
  /* نماذج 8: the client's file with his three numbers on it. Same card; each
     number carries its own copy button. */
  nile_forms80: {
    title: 'مكتب النيل — نماذج 8',
    short: 'نماذج 8',
    sub: 'نماذج العملاء بأرقامها: كل رقم على البطاقة ليه زرار نسخ.',
    newBtn: 'نموذج جديد',
    listHead: 'نماذج 8',
    todayTile: 'نماذج اليوم',
    search: 'ابحث باسم العميل أو برقم المعاملة…',
    unit: 'نموذج',
    emptyTitle: 'لا توجد نماذج في هذا اليوم',
    emptyHint: 'اضغط «نموذج جديد» لتسجيل أول نموذج.',
    emptyHintEmployee: 'لم يضف المدير نماذج لهذا اليوم بعد.',
    newTitle: 'نموذج جديد',
    editTitle: 'تعديل النموذج',
    saveBtn: 'حفظ النموذج',
    titleLabel: 'اسم العميل',
    titlePlaceholder: 'مثال: محمد أحمد عبد الله',
    detailsLabel: 'تفاصيل النموذج',
    titleRequired: 'أدخل اسم العميل',
    addedOn: 'أُضيف النموذج بتاريخ',
    willAdd: 'سيُضاف النموذج إلى صفحة',
    added: 'تمت إضافة النموذج',
  },
};

// a نماذج 8 entry is a record, not a task: it is dated the day it was entered
// and carries no dates, no percentage and no details
const isRecord = () => BOARD === 'nile_forms80';
// the three مكتب النيل file lists: one date, no percentage, and a place
const isFileBoard = () => ['nile_important', 'nile_ready', 'nile_approved'].includes(BOARD);
// a board that is a register of what was entered that day, not a task with dates
const isSimple = () => isRecord() || isFileBoard();
const inqFor = (taskId) => S.inquiries.filter((q) => q.taskId === taskId);

// the three numbers a نماذج 8 file carries, and the words used when copying
const NUM_FIELDS = [
  ['nationalId', 'الرقم القومي'],
  ['txNo', 'رقم المعاملة'],
  ['serviceNo', 'رقم الخدمة'],
  ['phone', 'رقم التليفون'],
];
const NILE_BOARDS = ['nile_important', 'nile_ready', 'nile_approved', 'nile_forms80'];
const B = () => BOARDS[BOARD];

const $ = (id) => document.getElementById(id);

/* ------------------------------ dates ------------------------------ */
function pad(n) { return String(n).padStart(2, '0'); }
function isoOf(d) { return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`; }
function todayLocal() { return S.today || isoOf(new Date()); }
function utc(s) { const [y, m, d] = s.split('-').map(Number); return Date.UTC(y, m - 1, d); }
function days(a, b) { return Math.round((utc(b) - utc(a)) / 86400000); }
function addDays(s, n) {
  const [y, m, d] = s.split('-').map(Number);
  const t = new Date(Date.UTC(y, m - 1, d + n));
  return `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`;
}
function fmtDate(s) {
  if (!s) return '';
  const [y, m, d] = s.split('-').map(Number);
  return `${d} ${MONTHS[m - 1]} ${y}`;
}
function fmtShort(s) {
  if (!s) return '';
  const [y, m, d] = s.split('-').map(Number);
  return `${d} ${MONTHS[m - 1]}`;
}
function weekdayOf(s) {
  const [y, m, d] = s.split('-').map(Number);
  return WEEKDAYS[new Date(Date.UTC(y, m - 1, d)).getUTCDay()];
}
function dayWord(n) {
  if (n === 1) return 'يوم';
  if (n === 2) return 'يومين';
  if (n >= 3 && n <= 10) return 'أيام';
  return 'يومًا';
}
function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}
function rangeText(t) {
  const [y1, m1, d1] = t.start.split('-').map(Number);
  const [y2, m2, d2] = t.end.split('-').map(Number);
  if (y1 === y2) return `${d1} ${MONTHS[m1 - 1]} ← ${d2} ${MONTHS[m2 - 1]} ${y2}`;
  return `${d1} ${MONTHS[m1 - 1]} ${y1} ← ${d2} ${MONTHS[m2 - 1]} ${y2}`;
}

/* ------------------------------ status ------------------------------ */
function statusOf(t) {
  if (t.done) return 'done';
  const today = todayLocal();
  if (today > t.end) return 'late';
  if (today < t.start) return 'soon';
  return 'active';
}
function statusText(t) {
  const st = statusOf(t);
  if (st === 'done') return 'مكتملة';
  if (st === 'late') return 'متأخرة';
  if (st === 'soon') return 'لم تبدأ بعد';
  return 'قيد التنفيذ';
}
function hintText(t) {
  const st = statusOf(t);
  const today = todayLocal();
  if (st === 'done') {
    if (!t.doneAt) return 'مكتملة';
    const lateBy = days(t.end, t.doneAt);
    const extra = lateBy > 0 ? ` (أُنجزت متأخرة بـ ${lateBy} ${dayWord(lateBy)})` : '';
    return `أُنجزت في ${fmtDate(t.doneAt)}${extra}`;
  }
  if (st === 'late') {
    const n = days(t.end, today);
    return `تجاوزت الموعد النهائي بـ ${n} ${dayWord(n)} ولم تكتمل بعد`;
  }
  if (st === 'soon') return `تبدأ في ${fmtDate(t.start)}`;
  const left = days(today, t.end);
  if (left === 0) return 'آخر يوم لها اليوم';
  return `المتبقي ${left} ${dayWord(left)} على الموعد النهائي`;
}

/* ------------------------------ api ------------------------------ */
/* A save must never be guessed at: every call either returns the saved row or
   an error that says what happened, and it gives up only after long enough for
   the free server to wake up. */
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
    if (e && e.name === 'AbortError') {
      throw new Error('لم يستجب الخادم خلال وقت طويل، ولم نتأكد من الحفظ. راجع البطاقة قبل أن تعيد المحاولة.');
    }
    throw new Error('تعذّر الاتصال بالخادم، لم يتم الحفظ. تحقّق من الإنترنت وحاول مجددًا');
  } finally {
    clearTimeout(timer);
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || `حدثت مشكلة (${res.status})، لم يتم الحفظ`);
    err.status = res.status;
    err.task = data.task || null;
    throw err;
  }
  return data;
}

function newOpId() {
  if (window.crypto && typeof crypto.randomUUID === 'function') return crypto.randomUUID();
  return 'op-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10);
}

function toast(msg) {
  const el = $('toast');
  el.textContent = msg;
  el.hidden = false;
  clearTimeout(el._t);
  el._t = setTimeout(() => { el.hidden = true; }, 3200);
}

/* A failed save stays on screen until he closes it: a three-second toast is
   gone before he looks up, and then the save looks like it worked. */
function opError(msg) {
  let el = $('opError');
  if (!el) {
    el = document.createElement('div');
    el.id = 'opError';
    el.className = 'op-error';
    el.setAttribute('role', 'alert');
    el.innerHTML = '<span class="op-error-text"></span>' +
      '<button type="button" class="op-error-x" aria-label="إغلاق التنبيه">إخفاء</button>';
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

/* one save at a time per button: a second tap while the first is in flight
   used to send the same write twice */
async function withBusy(btn, fn) {
  if (btn.dataset.busy === '1') return;
  btn.dataset.busy = '1';
  btn.disabled = true;
  try {
    await fn();
  } finally {
    btn.dataset.busy = '';
    btn.disabled = false;
  }
}

/* ------------------------------ views ------------------------------ */
function show(id) {
  const bt = document.getElementById('boot'); if (bt) bt.remove();
  ['view-setup', 'view-login', 'view-app', 'view-report', 'view-tracking', 'view-nile'].forEach((v) => { $(v).hidden = v !== id; });
}

/* Both boards share one page: only the words and the list underneath change. */
function applyBoardLabels() {
  const b = B();
  $('brandTitle').textContent = (innerWidth <= 760 && b.short) ? b.short : b.title;
  $('brandSub').textContent = b.sub;
  $('btnNewLabel').textContent = b.newBtn;
  $('listTitle').textContent = b.listHead;
  $('search').placeholder = b.search;
  $('fTitleLabel').textContent = b.titleLabel;
  $('fTitle').placeholder = b.titlePlaceholder;
  $('fDetailsLabel').textContent = b.detailsLabel;
  document.querySelectorAll('.tab[data-tab]').forEach((x) => {
    const on = NILE_BOARDS.includes(BOARD) ? x.dataset.tab === 'nile' : x.dataset.tab === BOARD;
    x.classList.toggle('is-on', on);
  });
  $('btnNileBack').hidden = !NILE_BOARDS.includes(BOARD);
  // the three number fields belong to نماذج 8 alone, and that board drops the
  // dates, the percentage and the details it never uses
  const rec = isRecord();
  const simple = isSimple();
  $('form80').hidden = !rec;
  $('formDates').hidden = simple;
  $('formProgress').hidden = simple;
  $('formDetails').hidden = simple;
  // these boards are not filtered by status any more
  $('chips').style.display = simple ? 'none' : '';
  if (simple && ['active', 'late', 'done'].includes(F.status)) F.status = '';
}

async function switchBoard(board) {
  BOARD = BOARDS[board] ? board : 'tasks';
  if (trTimer) { clearInterval(trTimer); trTimer = null; }
  trLastJSON = '';
  F = { q: '', emp: '', status: '' };
  $('search').value = '';
  show('view-app');
  await loadState(true);
  startPolling();
}

/* ------------------------------ مكتب النيل ------------------------------ */
/* The main icon opens three icons, and each one is an ordinary board. The
   counts on them come from /api/nile so the landing needs one request. */
const NILE_ICONS = {
  nile_important: '<path d="M12 3 4 7v13h16V7z"/><path d="M9 20v-6h6v6"/>',
  nile_ready: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/><path d="M9.5 14.5l2 2 3.5-4"/>',
  nile_approved: '<circle cx="12" cy="12" r="9"/><path d="M8 12.5l2.5 2.5L16 9.5"/>',
  nile_forms80: '<path d="M9 3h6a2 2 0 0 1 2 2v0H7v0a2 2 0 0 1 2-2z"/><path d="M7 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-1"/><path d="M8.5 11h7M8.5 15h4"/>',
};

function openNile() {
  stopPolling();
  show('view-nile');
  document.querySelectorAll('.tab[data-tab]').forEach((x) => {
    x.classList.toggle('is-on', x.dataset.tab === 'nile');
  });
  loadNile();
}

async function loadNile() {
  const box = $('nileGrid');
  try {
    const data = await api('GET', '/api/nile');
    const rows = data.boards || [];
    box.innerHTML = rows.map((b) => {
      const bits = [`${b.total} ${b.total === 1 ? 'ملف' : 'ملفات'}`];
      if (b.active) bits.push(`${b.active} قيد التنفيذ`);
      else if (b.done) bits.push(`${b.done} مكتملة`);
      return `<button class="nile-card" data-nile="${esc(b.board)}" type="button">
        <span class="nile-ic" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">${NILE_ICONS[b.board] || ''}</svg></span>
        <b>${esc(b.title)}</b>
        <span class="nile-count">${bits.join(' · ')}</span>
        ${b.late ? `<span class="nile-late">${b.late} متأخرة</span>` : ''}
      </button>`;
    }).join('');
  } catch (e) {
    box.innerHTML = `<div class="empty"><h3>تعذّر فتح مكتب النيل</h3><p>${esc(e.message)}</p>
      <button class="btn primary" onclick="openNile()">حاول تاني</button></div>`;
  }
}

async function boot() {
  try {
    const me = await api('GET', '/api/me');
    if (me.needsSetup) { show('view-setup'); return; }
    if (me.user) { S.me = me.user; show('view-app'); await loadState(true); startPolling(); return; }
    show('view-login');
  } catch (e) {
    show('view-login');
    toast(e.message);
  }
}

function afterLogin(user) {
  S.me = user;
  BOARD = 'tasks';
  show('view-app');
  loadState(true);
  startPolling();
}

let stateSeq = 0;      // number given to every state request
let stateApplied = 0;  // number of the newest answer already on screen

async function loadState(force) {
  const seq = ++stateSeq;
  let data;
  try {
    const q = `?board=${BOARD}` + (S.day ? `&day=${S.day}` : '');
    data = await api('GET', '/api/state' + q);
  } catch (e) {
    if (seq < stateApplied) return; // an older answer, ignore it
    if (e.status === 401) { stopPolling(); show('view-login'); return; }
    $('syncNote').textContent = 'لا يوجد اتصال، تجري إعادة المحاولة…';
    return;
  }
  // A poll sent before a save can answer after it. Applying that answer would
  // put the old card back on screen and the save would look lost.
  if (seq < stateApplied) return;
  stateApplied = seq;
  const json = JSON.stringify(data);
  if (!force && json === lastStateJSON) { $('syncNote').textContent = 'آخر تحديث: ' + nowClock(); return; }
  lastStateJSON = json;
  S.me = data.me;
  S.users = data.users || [];
  S.tasks = data.tasks || [];
  S.inquiries = data.inquiries || [];
  S.jobs = data.jobs || {};
  S.day = data.day;
  S.today = data.today;
  S.isManager = !!data.isManager;
  render();
  $('syncNote').textContent = 'آخر تحديث: ' + nowClock();
}

function nowClock() {
  const d = new Date();
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function startPolling() {
  stopPolling();
  pollTimer = setInterval(() => {
    if (document.visibilityState === 'visible' && !$('view-app').hidden) loadState(false);
  }, 12000);
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible' && !$('view-app').hidden) loadState(false);
  });
}
function stopPolling() {
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = null;
}

/* ------------------------------ render ------------------------------ */
function activeUsers() { return S.users.filter((u) => u.active); }

/* the assignee's role decides the name colour: manager or employee */
function roleOf(t) {
  const u = S.users.find((x) => x.id === t.assigneeId);
  return u && u.role === 'manager' ? 'manager' : 'employee';
}

function renderDayBar() {
  $('dayName').textContent = weekdayOf(S.day);
  $('dayDate').textContent = fmtDate(S.day);
  $('todayTag').hidden = S.day !== S.today;
  $('dayPick').value = S.day;
  $('dayNext').disabled = false;
}

function visibleTasks() {
  const q = F.q.trim().toLowerCase();
  const list = S.tasks.filter((t) => {
    if (F.emp && t.assigneeId !== F.emp) return false;
    if (F.status === 'active') {
      // «قيد التنفيذ» covers the running tasks and the ones that have not started yet
      const st = statusOf(t);
      if (st !== 'active' && st !== 'soon') return false;
    } else if (F.status === 'inq') {
      if (!inqFor(t.id).length) return false;
    } else if (F.status === 'noinq') {
      if (inqFor(t.id).length) return false;
    } else if (F.status === 'notes') {
      if (!t.notesCount) return false;
    } else if (F.status && statusOf(t) !== F.status) return false;
    if (q) {
      const inq = inqFor(t.id).map((x) => x.text).join(' ');
      const hay = `${t.title} ${t.assignee} ${t.details} ${t.nationalId} ${t.txNo} ${t.phone} ${inq}`.toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });
  if (isSimple()) {
    // newest first, which is the one he just typed
    list.sort((a, b) => String(b.createdAt || '').localeCompare(String(a.createdAt || '')));
    return list;
  }
  const rank = { late: 0, active: 1, soon: 2, done: 3 };
  list.sort((a, b) => {
    const ra = rank[statusOf(a)], rb = rank[statusOf(b)];
    if (ra !== rb) return ra - rb;
    if (ra === 0 || ra === 1) return a.end < b.end ? -1 : a.end > b.end ? 1 : 0;
    if (ra === 2) return a.start < b.start ? -1 : a.start > b.start ? 1 : 0;
    return (b.doneAt || '') < (a.doneAt || '') ? -1 : 1;
  });
  return list;
}

function render() {
  applyBoardLabels();
  $('userName').textContent = S.me.name;
  $('userAvatar').textContent = (S.me.name || '؟').trim().charAt(0);
  $('menuHead').innerHTML = `<b>${esc(S.me.name)}</b>${esc(S.me.email || '')} · ${S.isManager ? 'مدير' : 'موظف'}`;
  $('btnNew').hidden = !S.isManager;
  $('btnUsers').hidden = !S.isManager;
  $('btnHelper').hidden = !S.isManager;

  renderDayBar();

  const c = { active: 0, late: 0, done: 0, soon: 0, carried: 0 };
  S.tasks.forEach((t) => {
    c[statusOf(t)]++;
    if (t.day < S.day && !t.done) c.carried++;
  });
  // the four tiles are also the status filter: each one is a button for the state it counts
  const box = (cls, num, label, stat) => {
    const on = F.status === stat;
    return `<button type="button" class="stat ${cls}${on ? ' is-on' : ''}" data-stat="${stat}" aria-pressed="${on}"><b>${num}</b><span>${label}</span></button>`;
  };
  if (isFileBoard()) {
    // no percentage here, so the tiles count the files themselves
    const withNotes = S.tasks.filter((t) => t.notesCount).length;
    $('stats').innerHTML =
      box('', S.tasks.length, B().todayTile, '') +
      box('s-active', withNotes, 'عليها ملاحظات', 'notes');
    $('stats').classList.add('few');
  } else if (isRecord()) {
    // a record has no due date and no percentage, so its tiles count what a
    // record actually carries: the entries themselves and their inquiry results
    const withInq = S.tasks.filter((t) => inqFor(t.id).length > 0).length;
    const withNotes = S.tasks.filter((t) => t.notesCount).length;
    $('stats').innerHTML =
      box('', S.tasks.length, B().todayTile, '') +
      box('s-done', withInq, 'فيها نتيجة استعلام', 'inq') +
      box('s-late', S.tasks.length - withInq, 'من غير نتيجة استعلام', 'noinq') +
      box('s-active', withNotes, 'عليها ملاحظات', 'notes');
  } else {
    $('stats').innerHTML =
      box('', S.tasks.length, B().todayTile, '') +
      box('s-active', c.active + c.soon, 'قيد التنفيذ', 'active') +
      box('s-late', c.late, 'متأخرة', 'late') +
      box('s-done', c.done, 'مكتملة', 'done');
  }
  $('stats').classList.toggle('few', isFileBoard());
  syncFilters();

  const sel = $('empFilter');
  const names = activeUsers();
  sel.innerHTML = `<option value="">كل الموظفين</option>` +
    names.map((u) => `<option value="${esc(u.id)}"${u.id === F.emp ? ' selected' : ''}>${esc(u.name)}</option>`).join('');

  renderList();
}

/* one filter state shown in two places: the tiles at the top and the chips under them */
function syncFilters() {
  [...$('chips').children].forEach((x) => x.classList.toggle('is-on', x.dataset.status === F.status));
  document.querySelectorAll('#stats .stat').forEach((b) => {
    const on = b.dataset.stat === F.status;
    b.classList.toggle('is-on', on);
    b.setAttribute('aria-pressed', on ? 'true' : 'false');
  });
}

function renderList() {
  // a refresh must not wipe what he is typing into an inquiry box
  if (INQ_EDIT) {
    const ta = document.querySelector('.inq-input');
    if (ta) INQ_EDIT.text = ta.value;
  }
  const list = visibleTasks();
  const box = $('list');
  $('listCount').textContent = S.tasks.length
    ? (list.length === S.tasks.length ? `${S.tasks.length} ${B().unit}` : `${list.length} من ${S.tasks.length} ${B().unit}`)
    : '';
  if (!S.tasks.length) {
    box.innerHTML = `<div class="empty">
      <h3>${esc(B().emptyTitle)}</h3>
      <p>${esc(S.isManager ? B().emptyHint : B().emptyHintEmployee)}</p>
      ${S.isManager ? `<button class="btn primary" onclick="openTask()">+ ${esc(B().newBtn)}</button>` : ''}
    </div>`;
    return;
  }
  if (!list.length) {
    box.innerHTML = `<div class="empty"><h3>لا توجد نتائج</h3><p>غيّر عوامل التصفية أو البحث.</p></div>`;
    return;
  }
  box.innerHTML = list.map((t) => {
    const st = statusOf(t);
    const role = roleOf(t);
    const mine = t.assigneeId === S.me.id;
    const canDone = S.isManager || mine;
    const carriedDays = t.day < S.day ? days(t.day, S.day) : 0;
    const movedOn = S.day < t.currentDay;
    const details = t.details
      ? `<p class="detail-line">${esc(t.details)}</p>`
      : `<p class="detail-line empty">لا توجد تفاصيل مكتوبة</p>`;
    const prog = Math.max(0, Math.min(100, t.progress || 0));

    const rec = isRecord();
    const file = isFileBoard();

    let tags = '';
    if (rec) tags = ''; else if (carriedDays > 0) {
      tags += `<span class="carry-tag">مُرحَّلة من ${fmtShort(t.day)} · ${carriedDays} ${dayWord(carriedDays)}</span>`;
    }
    if (!rec && movedOn) {
      tags += `<span class="carry-tag next">انتقلت إلى اليوم التالي</span>`;
    }

    let actions = canDone
      ? `<button class="btn ghost sm" data-act="notes" data-id="${t.id}">ملاحظات${t.notesCount ? ` (${t.notesCount})` : ''}</button>`
      : '';
    // a record or a file carries no percentage, so no percentage buttons
    if (!rec && !file && canDone && !movedOn) {
      if (prog >= 100) {
        actions += `<button class="btn undo sm" data-act="step" data-id="${t.id}" data-to="90" title="الرجوع خطوة إلى 90%">−10%</button>`;
      } else {
        if (prog > 0) actions += `<button class="btn ghost sm" data-act="step" data-id="${t.id}" data-to="${prog - 10}">−10%</button>`;
        actions += `<button class="btn ghost sm" data-act="step" data-id="${t.id}" data-to="${prog + 10}">+10%</button>`;
        actions += `<button class="btn ok sm" data-act="step" data-id="${t.id}" data-to="100">تم 100%</button>`;
      }
    }
    if (S.isManager) {
      if (!rec && !file && !t.done && !movedOn) {
        actions += `<button class="btn ghost sm" data-act="plusday" data-id="${t.id}" title="تأجيل الموعد النهائي يومًا واحدًا">+ يوم</button>`;
      }
      actions += `<button class="btn link sm" data-act="edit" data-id="${t.id}">تعديل</button>`;
      actions += `<button class="btn link danger sm" data-act="del" data-id="${t.id}">حذف</button>`;
    }

    // نماذج 8: each number sits on its own line with a copy button beside it
    const nums = rec
      ? `<div class="nums">${NUM_FIELDS.map(([key, label]) => {
          const v = String(t[key] || '').trim();
          return `<div class="num-row">
            <span class="num-lbl">${label}</span>
            <b class="num-val${v ? '' : ' none'}" dir="ltr">${v ? esc(v) : '—'}</b>
            ${v ? `<button class="btn copy" type="button" data-act="copy" data-field="${key}" data-id="${t.id}" title="نسخ ${label}">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="9" y="9" width="11" height="11" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h8"/></svg>
              نسخ</button>` : ''}
          </div>`;
        }).join('')}</div>`
      : '';
    const inquiry = rec ? inqBlock(t) : '';
    // where the file physically is: red at the office, green at the council
    // two switches, each on its own: green once that step has happened, red
    // while it has not. Both can be green, both can be red.
    const places = file
      ? `<div class="places">
          <button type="button" class="btn place office${t.officeDone ? ' on' : ''}" data-act="filestep" data-step="office" data-id="${t.id}" aria-pressed="${!!t.officeDone}">مكتب</button>
          <button type="button" class="btn place council${t.councilDone ? ' on' : ''}" data-act="filestep" data-step="council" data-id="${t.id}" aria-pressed="${!!t.councilDone}">مجلس</button>
        </div>`
      : '';

    // every تصالح file carries its three papers at the foot of the card
    const papers = BOARD === 'cases'
      ? `<div class="card-stages">${PAPERS.map(([key, label, icon]) => {
          const on = !!t[key];
          const canFlip = S.isManager || mine;
          const tag = canFlip ? 'button' : 'span';
          const attrs = canFlip
            ? ` type="button" data-act="stage" data-stage="${key}" data-id="${t.id}" data-on="${on ? '1' : '0'}"`
            : '';
          return `<${tag} class="paper ${on ? 'on' : 'off'}"${attrs} title="${label}: ${on ? 'تم' : 'لم يتم بعد'}" aria-pressed="${on ? 'true' : 'false'}">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icon}</svg>
            <b>${label}</b><em>${on ? 'تم' : 'لم يتم'}</em>
          </${tag}>`;
        }).join('')}</div>`
      : '';
    const cardClass = rec ? 'st-record' : file ? 'st-file' : 'st-' + st;
    return `<article class="card ${cardClass}">
      <div class="card-body">
        <div class="card-main">
          <div class="card-head">
            <h3>${esc(t.title)}</h3>
            ${rec || file ? '' : `<span class="badge">${statusText(t)}</span>`}
            ${tags}
          </div>
          ${rec || file ? '' : details}
          ${nums}
          ${places}
          ${inquiry}
          ${rec || file ? '' : `<p class="hintline">${esc(hintText(t))}</p>`}
          ${rec || file ? '' : `<div class="prog" title="نسبة الإنجاز ${prog}%">
            <span class="prog-track"><i style="width:${prog}%"></i></span>
            <b class="prog-num">${prog}%</b>
          </div>`}
        </div>
        <div class="emp-box role-${role}">
          <div class="emp-top"><i class="emp-ava" aria-hidden="true">${esc((t.assignee || '؟').trim().charAt(0))}</i><b class="emp-name">${esc(t.assignee)}</b></div>
          <div class="emp-dates">${rec ? 'سُجّل في ' + fmtDate(t.day) : file ? 'أُضيف في ' + fmtDate(t.day) : rangeText(t)}</div>
        </div>
      </div>
      ${actions ? `<div class="card-actions">${actions}</div>` : ''}
      ${papers}
    </article>`;
  }).join('');
}


/* نتيجة الاستعلام on a record: every inquiry he runs is an entry with the day
   it was recorded, newest first, and the earlier ones stay. */
function inqBlock(t) {
  const items = inqFor(t.id).slice().sort((a, b) => {
    const d = String(b.day || '').localeCompare(String(a.day || ''));
    return d !== 0 ? d : String(b.createdAt || '').localeCompare(String(a.createdAt || ''));
  });
  const editing = INQ_EDIT && INQ_EDIT.taskId === t.id ? INQ_EDIT : null;
  const editor = editing
    ? `<div class="inq-form" data-inqform="${esc(t.id)}">
        <textarea class="inq-input" rows="3" dir="auto" placeholder="الصق أو اكتب نتيجة الاستعلام…">${esc(editing.text || '')}</textarea>
        <p class="inq-err" hidden></p>
        <div class="inq-form-actions">
          <button type="button" class="btn primary sm" data-act="inq-save" data-id="${esc(t.id)}" data-inq="${esc(editing.id || '')}">${editing.id ? 'حفظ التعديل' : 'حفظ'}</button>
          <button type="button" class="btn ghost sm" data-act="inq-cancel" data-id="${esc(t.id)}">إلغاء</button>
        </div>
      </div>`
    : '';
  const list = items.length
    ? items.map((q) => `<div class="inq-item">
        <div class="inq-meta">
          <span class="inq-date">${fmtDate(q.day)}</span>
          <span class="inq-acts">
            <button type="button" class="btn link sm" data-act="inq-edit" data-id="${esc(t.id)}" data-inq="${esc(q.id)}">تعديل</button>
            <button type="button" class="btn link danger sm" data-act="inq-del" data-id="${esc(t.id)}" data-inq="${esc(q.id)}">حذف</button>
          </span>
        </div>
        <p class="inq-text" dir="auto">${esc(q.text)}</p>
      </div>`).join('')
    : `<p class="inq-empty">لسه مفيش نتيجة استعلام مسجلة على النموذج ده.</p>`;
  const job = (S.jobs || {})[t.id];
  // the portal asks for «رقم الخدمة» and the national ID, and the record may
  // hold a different رقم معاملة: the card says which value goes, so a wrong
  // match is visible before the inquiry runs
  const svc = String(t.serviceNo || '').trim();
  const tx = String(t.txNo || '').trim();
  const willSend = svc || tx;
  const sendLabel = svc ? 'رقم الخدمة' : 'رقم المعاملة';
  const nid = String(t.nationalId || '').trim();
  const maskedNid = nid ? '••••' + nid.slice(-4) : '—';
  const sendLine = willSend
    ? `<p class="job-send">هيبعت للبوابة: ${sendLabel} <b dir="ltr">${esc(willSend)}</b> + الرقم القومي <b dir="ltr">${esc(maskedNid)}</b></p>`
    : `<p class="job-send bad">محتاج رقم الخدمة أو رقم المعاملة والرقم القومي قبل الاستعلام</p>`;
  const usedLine = job && job.usedService
    ? `<p class="job-used">آخر استعلام بعت رقم الخدمة <b dir="ltr">${esc(job.usedService)}</b></p>`
    : '';
  let jobLine = '';
  if (job && (job.status === 'pending' || job.status === 'running')) {
    jobLine = `<p class="job-wait">في انتظار برنامج المكتب… هيروح للبوابة من جهاز المكتب والنتيجة هتنزل هنا لوحدها.</p>`;
  } else if (job && job.status === 'failed' && job.error) {
    jobLine = `<p class="job-err">آخر محاولة: ${esc(job.error)}</p>`;
  }
  return `<div class="inquiry">
    <div class="inq-head">
      <span class="num-lbl">نتيجة الاستعلام</span>
      <span class="inq-btns">
        <button type="button" class="btn inq-fetch" data-act="portal" data-id="${esc(t.id)}">استعلام</button>
        <button type="button" class="btn inq-add" data-act="inq-add" data-id="${esc(t.id)}">+ نتيجة استعلام</button>
      </span>
    </div>
    ${sendLine}
    ${jobLine}
    ${usedLine}
    ${editor}
    <div class="inq-list">${list}</div>
  </div>`;
}

function focusInq() {
  setTimeout(() => {
    const ta = document.querySelector('.inq-input');
    if (!ta) return;
    ta.scrollIntoView({ block: 'center' });
    ta.focus();
  }, 40);
}

/* Saving an entry keeps what he typed on screen when it fails, so nothing he
   pasted is lost. */
async function saveInquiry(taskId, inqId, btn) {
  const panel = document.querySelector(`[data-inqform="${taskId}"]`);
  const ta = panel ? panel.querySelector('.inq-input') : null;
  const err = panel ? panel.querySelector('.inq-err') : null;
  const text = ta ? ta.value.trim() : '';
  if (!text) {
    if (err) { err.textContent = 'اكتب نتيجة الاستعلام الأول'; err.hidden = false; }
    if (ta) ta.focus();
    return;
  }
  await withBusy(btn, async () => {
    try {
      if (inqId) await api('PUT', `/api/inquiries/${inqId}`, { text });
      else await api('POST', `/api/tasks/${taskId}/inquiries`, { text, opId: newOpId() });
      INQ_EDIT = null;
      await loadState(true);
      toast(inqId ? 'تم حفظ التعديل' : 'تم حفظ نتيجة الاستعلام');
    } catch (e) {
      if (err) { err.textContent = 'لم يتم الحفظ: ' + e.message; err.hidden = false; }
      toast('لم يتم الحفظ، والنص اللي كتبته لسه موجود');
    }
  });
}

/* ------------------------------ task form ------------------------------ */
function numInputId(key) {
  return key === 'txNo' ? 'fTxNo'
    : key === 'nationalId' ? 'fNationalId'
    : key === 'serviceNo' ? 'fServiceNo' : 'fPhone';
}

/* One tap on a number puts it on the clipboard, then says so in words and on
   the button itself. The fallback covers a browser that withholds clipboard
   access, so a copy never silently does nothing. */
async function copyNumber(text, label, btn) {
  const value = String(text || '').trim();
  if (!value) return;
  let ok = false;
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      await navigator.clipboard.writeText(value);
      ok = true;
    }
  } catch (e) { ok = false; }
  if (!ok) {
    try {
      const ta = document.createElement('textarea');
      ta.value = value;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.top = '-1000px';
      document.body.appendChild(ta);
      ta.select();
      ta.setSelectionRange(0, value.length);
      ok = document.execCommand('copy');
      ta.remove();
    } catch (e) { ok = false; }
  }
  if (ok) {
    toast(`تم نسخ ${label}`);
    if (btn) {
      const html = btn.innerHTML;
      btn.classList.add('done');
      btn.innerHTML = 'تم النسخ';
      setTimeout(() => { btn.classList.remove('done'); btn.innerHTML = html; }, 1600);
    }
  } else {
    toast('مش قادر أنسخ تلقائيًا، اضغط مطوّل على الرقم وانسخه');
  }
}

function openTask(task) {
  if (!S.isManager) return;
  editingTaskId = task ? task.id : null;
  taskOpId = newOpId();
  formBase = task ? { rev: task.rev, progress: task.progress || 0 } : null;
  $('taskModalTitle').textContent = task ? B().editTitle : B().newTitle;
  $('taskSave').textContent = task ? 'حفظ التعديل' : B().saveBtn;
  $('taskSave').disabled = false;
  $('taskError').hidden = true;

  const opts = activeUsers();
  $('fAssignee').innerHTML = opts.map((u) =>
    `<option value="${esc(u.id)}">${esc(u.name)}${u.role === 'manager' ? ' (مدير)' : ''}</option>`).join('');
  const firstEmployee = opts.find((u) => u.role !== 'manager');
  if (task) $('fAssignee').value = task.assigneeId;
  else if (F.emp) $('fAssignee').value = F.emp;
  else if (firstEmployee) $('fAssignee').value = firstEmployee.id;

  $('fTitle').value = task ? task.title : '';
  $('fStart').value = task ? task.start : S.day;
  $('fEnd').value = task ? task.end : addDays(S.day, 7);
  $('fDetails').value = task ? task.details : '';
  NUM_FIELDS.forEach(([key]) => { $(numInputId(key)).value = task ? (task[key] || '') : ''; });
  $('fProgress').innerHTML = Array.from({ length: 11 }, (_, i) => i * 10)
    .map((p) => `<option value="${p}">${p}%${p === 100 ? ' — مكتملة' : ''}</option>`).join('');
  $('fProgress').value = String(task ? (task.progress || 0) : 0);
  $('taskDayNote').textContent = task
    ? `${B().addedOn} ${fmtDate(task.day)}${task.day < S.day ? '، وهو مُرحَّل إلى اليوم المعروض' : ''}.`
    : `${B().willAdd} ${fmtDate(S.day)}.`;
  $('taskOverlay').hidden = false;
  setTimeout(() => $('fTitle').focus(), 30);
}
function closeTask() { $('taskOverlay').hidden = true; editingTaskId = null; }

function taskError(msg) {
  const el = $('taskError');
  el.textContent = msg;
  el.hidden = false;
}

async function submitTask(e) {
  e.preventDefault();
  if (saveBusy) return;
  const wasEdit = !!editingTaskId;
  const progressVal = Number($('fProgress').value || 0);
  const rec = isRecord();
  const simple = isSimple();
  const body = {
    assigneeId: $('fAssignee').value,
    title: $('fTitle').value.trim(),
    day: S.day,
    board: BOARD,
    // the same id on every retry of this attempt: the server answers with the
    // row it already wrote instead of adding a second one
    opId: taskOpId,
  };
  if (rec) {
    // a record is dated the day he enters it: no dates, no details, no percentage
    NUM_FIELDS.forEach(([key]) => { body[key] = $(numInputId(key)).value.trim(); });
  } else if (!simple) {
    body.start = $('fStart').value;
    body.end = $('fEnd').value;
    body.details = $('fDetails').value.trim();
  }
  if (wasEdit) {
    // an edit only sends the percentage when he actually changed it, so saving
    // a title cannot undo a percentage someone else moved meanwhile
    if (formBase) body.rev = formBase.rev;
    if (!simple && (!formBase || progressVal !== formBase.progress)) body.progress = progressVal;
  } else if (!simple) {
    body.progress = progressVal;
  }
  if (!body.assigneeId) return taskError('اختر الموظف المسؤول');
  if (!body.title) return taskError(B().titleRequired);
  if (!simple) {
    if (!body.start || !body.end) return taskError('حدّد تاريخ البداية وتاريخ النهاية');
    if (body.end < body.start) return taskError('يجب أن يكون تاريخ النهاية بعد تاريخ البداية');
  }

  const btn = $('taskSave');
  saveBusy = true;
  btn.disabled = true;
  btn.textContent = 'جارٍ الحفظ…';
  $('taskError').hidden = true;
  const slow = setTimeout(() => {
    taskError('الاتصال بطيء الآن (قد يكون الخادم يستيقظ). لا تغلق النافذة، الحفظ ما زال جاريًا…');
  }, 4000);
  try {
    if (wasEdit) await api('PUT', `/api/tasks/${editingTaskId}`, body);
    else await api('POST', '/api/tasks', body);
    clearTimeout(slow);
    clearOpError();
    closeTask();
    await loadState(true);
    toast(wasEdit ? 'تم حفظ التعديل' : B().added);
  } catch (err) {
    clearTimeout(slow);
    // the form stays open with everything he typed still in it
    if (err.status === 409 && err.task) {
      formBase = { rev: err.task.rev, progress: err.task.progress || 0 };
      $('fProgress').value = String(err.task.progress || 0);
      taskError('عُدّل هذا البند من جهاز آخر. حدّثنا نسبة الإنجاز إلى ' + (err.task.progress || 0) + '٪ وراجع بقية البيانات، ثم احفظ مجددًا.');
      await loadState(true);
    } else {
      taskError(err.message);
    }
  } finally {
    saveBusy = false;
    btn.disabled = false;
    btn.textContent = wasEdit ? 'حفظ التعديل' : B().saveBtn;
  }
}

/* ------------------------------ task notes ------------------------------ */
let notesTaskId = null;
let noteOpId = '';
let noteBusy = false;

function fmtDateTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (isNaN(d.getTime())) return '';
  const year = d.getFullYear() === new Date().getFullYear() ? '' : ` ${d.getFullYear()}`;
  return `${d.getDate()} ${MONTHS[d.getMonth()]}${year} — ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

async function openNotes(id) {
  const t = S.tasks.find((x) => x.id === id);
  if (!t) return;
  notesTaskId = id;
  noteOpId = '';
  noteBusy = false;
  $('notesTask').textContent = `${t.title} · ${t.assignee}`;
  $('noteError').hidden = true;
  $('noteBody').value = '';
  $('notesList').innerHTML = '<p class="hint">جارٍ التحميل…</p>';
  $('notesOverlay').hidden = false;
  await loadNotes();
  scrollNotesEnd();
  setTimeout(() => $('noteBody').focus(), 30);
}

function closeNotes() { $('notesOverlay').hidden = true; notesTaskId = null; }

// the newest note sits at the end of the list, so keep the list showing it
function scrollNotesEnd() {
  const box = $('notesList');
  box.scrollTop = box.scrollHeight;
}

async function loadNotes() {
  if (!notesTaskId) return;
  let data;
  try {
    data = await api('GET', `/api/tasks/${notesTaskId}/notes`);
  } catch (e) {
    $('notesList').innerHTML = `<p class="hint">${esc(e.message)}</p>`;
    $('noteForm').hidden = true;
    return;
  }
  const notes = data.notes || [];
  $('noteForm').hidden = !data.canWrite;
  $('notesTitle').textContent = notes.length ? `ملاحظات المهمة (${notes.length})` : 'ملاحظات المهمة';
  if (!notes.length) {
    $('notesList').innerHTML = `<p class="hint notes-empty">لا توجد ملاحظات على هذه المهمة بعد.</p>`;
    return;
  }
  $('notesList').innerHTML = notes.map((n, i) => {
    const canDel = S.isManager || n.userId === S.me.id;
    return `<div class="note-row">
      <div class="note-top">
        <span class="note-num" aria-hidden="true">${i + 1}</span>
        <b class="note-author">${esc(n.author)}</b>
        <span class="note-time">${esc(fmtDateTime(n.createdAt))}</span>
        ${canDel ? `<button type="button" class="btn link danger sm note-del" data-note-del="${esc(n.id)}">حذف</button>` : ''}
      </div>
      <p class="note-body">${esc(n.body)}</p>
    </div>`;
  }).join('');
}

async function submitNote(e) {
  e.preventDefault();
  const err = $('noteError');
  err.hidden = true;
  const body = $('noteBody').value.trim();
  if (!body) { err.textContent = 'اكتب نص الملاحظة أولًا'; err.hidden = false; return; }
  if (!notesTaskId || noteBusy) return;
  noteBusy = true;
  const btn = $('noteSave');
  if (btn) btn.disabled = true;
  if (!noteOpId) noteOpId = newOpId();
  try {
    await api('POST', `/api/tasks/${notesTaskId}/notes`, { body, opId: noteOpId });
    noteOpId = '';
    $('noteBody').value = '';
    await loadNotes();
    scrollNotesEnd();
    await loadState(true);
    toast('تمت إضافة الملاحظة');
  } catch (er) {
    err.textContent = 'لم يتم حفظ الملاحظة: ' + er.message;
    err.hidden = false;
  } finally {
    noteBusy = false;
    if (btn) btn.disabled = false;
  }
}

async function deleteNote(btn) {
  if (!confirm('حذف هذه الملاحظة؟')) return;
  try {
    await api('DELETE', `/api/notes/${btn.dataset.noteDel}`);
    await loadNotes();
    await loadState(true);
    toast('تم حذف الملاحظة');
  } catch (e) { toast(e.message); }
}

/* ------------------------------ people ------------------------------ */
function openUsers() {
  if (!S.isManager) return;
  renderUsers();
  $('usersOverlay').hidden = false;
}
function closeUsers() { $('usersOverlay').hidden = true; }

async function openHelper() {
  if (!S.isManager) return;
  $('helperOverlay').hidden = false;
  $('helperError').hidden = true;
  try {
    const r = await api('GET', '/api/helper/token');
    $('helperToken').value = r.token || '';
  } catch (err) {
    $('helperError').textContent = err.message || 'تعذّر قراءة التوكن';
    $('helperError').hidden = false;
  }
}

function renderUsers() {
  const box = $('usersList');
  if (!S.users.length) { box.innerHTML = '<p class="hint">لا توجد حسابات.</p>'; return; }
  box.innerHTML = S.users.map((u) => {
    const isMe = u.id === S.me.id;
    return `<div class="user-row">
      <div class="user-main">
        <div class="ur-name">
          <b>${esc(u.name)}${isMe ? ' (أنت)' : ''}</b>
          <span class="tag ${u.role === 'manager' ? 'manager' : 'employee'}">${u.role === 'manager' ? 'مدير' : 'موظف'}</span>
          ${u.active ? '' : '<span class="tag off">موقوف</span>'}
        </div>
        <div class="ur-mail">${esc(u.email || '')}</div>
      </div>
      <div class="user-actions">
        <button class="btn ghost" data-uact="pass" data-id="${u.id}">كلمة مرور جديدة</button>
        ${isMe ? '' : `<button class="btn ${u.active ? 'del' : 'ok'}" data-uact="active" data-id="${u.id}" data-active="${u.active ? '1' : '0'}">${u.active ? 'إيقاف' : 'تفعيل'}</button>`}
      </div>
    </div>`;
  }).join('');
}

async function userAction(btn) {
  const id = btn.dataset.id;
  const u = S.users.find((x) => x.id === id);
  if (!u) return;
  if (btn.dataset.uact === 'pass') {
    const pw = prompt(`كلمة مرور جديدة لـ ${u.name} (ثمانية أحرف على الأقل):`);
    if (!pw) return;
    try {
      await api('POST', `/api/users/${id}/password`, { password: pw });
      toast('تم تغيير كلمة المرور. أرسل الجديدة إلى الموظف.');
    } catch (e) { toast(e.message); }
    return;
  }
  const makeActive = btn.dataset.active !== '1';
  if (!makeActive && !confirm(`إيقاف حساب ${u.name}؟ لن يتمكن من الدخول بعد الآن.`)) return;
  try {
    await api('POST', `/api/users/${id}/active`, { active: makeActive });
    await loadState(true);
    renderUsers();
    toast(makeActive ? 'تم تفعيل الحساب' : 'تم إيقاف الحساب');
  } catch (e) { toast(e.message); }
}

async function submitUser(e) {
  e.preventDefault();
  const body = {
    name: $('uName').value.trim(),
    email: $('uEmail').value.trim(),
    password: $('uPass').value,
    role: $('uRole').value,
  };
  const errEl = $('userError');
  errEl.hidden = true;
  if (!body.name || !body.email || body.password.length < 8) {
    errEl.textContent = 'أدخل الاسم وبريدًا إلكترونيًا صحيحًا وكلمة مرور من ثمانية أحرف على الأقل';
    errEl.hidden = false;
    return;
  }
  try {
    await api('POST', '/api/users', body);
    $('uName').value = ''; $('uEmail').value = ''; $('uPass').value = ''; $('uRole').value = 'employee';
    await loadState(true);
    renderUsers();
    toast('تمت إضافة الحساب');
  } catch (err) {
    errEl.textContent = err.message;
    errEl.hidden = false;
  }
}

/* ------------------------------ monthly report ------------------------------ */
async function openReport() {
  reportMonth = reportMonth || (S.today || todayLocal()).slice(0, 7);
  $('reportMonth').value = reportMonth;
  show('view-report');
  await loadReport();
}

async function loadReport() {
  reportMonth = $('reportMonth').value || reportMonth;
  let data;
  try {
    data = await api('GET', `/api/report?month=${encodeURIComponent(reportMonth)}`);
  } catch (e) {
    toast(e.message);
    return;
  }
  reportRows = data.tasks || [];
  const done = reportRows.filter((t) => t.done);
  const notDone = reportRows.filter((t) => !t.done);
  const late = reportRows.filter((t) => statusOf(t) === 'late');
  const box = (cls, num, label) => `<div class="stat ${cls}"><b>${num}</b><span>${label}</span></div>`;
  $('reportStats').innerHTML =
    box('', reportRows.length, 'كل المهام') +
    box('s-done', done.length, 'مكتملة') +
    box('s-late', late.length, 'متأخرة') +
    box('s-active', notDone.length, 'غير مكتملة');

  $('reportBody').innerHTML = reportRows.map((t) => {
    const st = statusOf(t);
    return `<tr>
      <td>${esc(t.assignee)}</td>
      <td>${esc(t.title)}</td>
      <td class="num">${fmtDate(t.start)}</td>
      <td class="num">${fmtDate(t.end)}</td>
      <td class="num">${fmtDate(t.day)}</td>
      <td><span class="badge b-${st}">${statusText(t)}</span></td>
      <td class="num">${t.doneAt ? fmtDate(t.doneAt) : '—'}</td>
    </tr>`;
  }).join('') || `<tr><td colspan="7" class="muted">لا توجد مهام في هذا الشهر.</td></tr>`;

  const [y, m] = reportMonth.split('-');
  $('reportStamp').textContent = `${MONTHS[Number(m) - 1]} ${y}`;
}

function exportCsv() {
  if (!reportRows.length) { toast('لا توجد بيانات للتصدير'); return; }
  const head = ['الموظف', 'المهمة', 'التفاصيل', 'من', 'إلى', 'تاريخ الإضافة', 'الحالة', 'تاريخ الإنجاز'];
  const lines = [head.join(',')];
  reportRows.forEach((t) => {
    const cells = [
      t.assignee, t.title, t.details || '', t.start, t.end, t.day,
      statusText(t), t.doneAt || '',
    ].map((c) => `"${String(c).replace(/"/g, '""')}"`);
    lines.push(cells.join(','));
  });
  const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' });
  const a = document.createElement('a');
  a.href = URL.createObjectURL(blob);
  a.download = `tasks-${reportMonth}.csv`;
  document.body.appendChild(a);
  a.click();
  setTimeout(() => { URL.revokeObjectURL(a.href); a.remove(); }, 1000);
}


/* ------------------------------ tracking (التتبع الزمني) ------------------------------ */
let T = { items: [], users: [], isManager: false, today: '' };
let TF = { q: '', emp: '' };
let editingTrId = null;
let trTimer = null;
let trLastJSON = '';
/* The three papers every reconciliation file needs, each a toggle of its own,
   sitting at the foot of the card: الزراعة، إفادة مجلس قروي، التتبع الزمني. */
const PAPERS = [
  ['plant', 'الزراعة', '<path d="M12 21v-7"/><path d="M12 14c0-4.4 3.4-7 8-7 0 4.4-3.4 7-8 7z"/><path d="M12 17c-4.4 0-8-2.6-8-7 4.4 0 8 2.6 8 7z"/>'],
  ['council', 'إفادة مجلس قروي', '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/><path d="M8.5 12.5h7"/><path d="M8.5 16h4.5"/>'],
  ['track', 'التتبع الزمني', '<circle cx="12" cy="12" r="8"/><path d="M12 8v4l3 2"/>'],
];

const STAGES = [
  ['supply', 'توريد', '<path d="M3 7l9-4 9 4-9 4-9-4z"/><path d="M3 7v10l9 4 9-4V7"/><path d="M12 11v10"/>'],
  ['inspect', 'معاينة', '<circle cx="11" cy="11" r="7"/><path d="M21 21l-4.3-4.3"/><path d="M8.5 11l2 2 3.5-4"/>'],
  ['receive', 'تسلّم', '<path d="M5 12l5 5L20 7"/><rect x="3" y="3" width="18" height="18" rx="4"/>'],
];

async function openTracking() {
  show('view-tracking');
  document.querySelectorAll('.tab[data-tab]').forEach((x) => {
    x.classList.toggle('is-on', x.dataset.tab === 'tracking');
  });
  stopPolling();
  await loadTracking(true);
  if (trTimer) clearInterval(trTimer);
  trTimer = setInterval(() => {
    if (document.visibilityState === 'visible' && !$('view-tracking').hidden && $('trOverlay').hidden) loadTracking(false);
  }, 12000);
}
async function loadTracking(force) {
  let data;
  try {
    data = await api('GET', '/api/tracking');
  } catch (e) {
    if (e.status === 401) { show('view-login'); return; }
    return;
  }
  const json = JSON.stringify(data);
  if (!force && json === trLastJSON) return;
  trLastJSON = json;
  T.items = data.items || [];
  T.users = data.users || [];
  T.isManager = !!data.isManager;
  T.today = data.today;
  renderTracking();
}

function trRole(t) {
  const u = T.users.find((x) => x.id === t.assigneeId);
  return u && u.role === 'manager' ? 'manager' : 'employee';
}

function renderTracking() {
  $('btnTrNew').hidden = !T.isManager;
  const sel = $('trEmpFilter');
  sel.innerHTML = `<option value="">كل الموظفين</option>` +
    T.users.filter((u) => u.active).map((u) => `<option value="${esc(u.id)}"${u.id === TF.emp ? ' selected' : ''}>${esc(u.name)}</option>`).join('');
  const q = TF.q.trim().toLowerCase();
  const list = T.items.filter((t) => {
    if (TF.emp && t.assigneeId !== TF.emp) return false;
    if (q && !`${t.name} ${t.assignee}`.toLowerCase().includes(q)) return false;
    return true;
  });
  $('trCount').textContent = T.items.length
    ? (list.length === T.items.length ? `${T.items.length} شهادة` : `${list.length} من ${T.items.length} شهادة`)
    : '';
  const box = $('trList');
  if (!T.items.length) {
    box.innerHTML = `<div class="empty">
      <h3>لا توجد شهادات تتبع بعد</h3>
      <p>${T.isManager ? 'اضغط «شهادة تتبع جديدة» لإضافة أول شهادة.' : 'لم يضف المدير شهادات تتبع بعد.'}</p>
      ${T.isManager ? '<button class="btn primary" onclick="openTr()">+ شهادة تتبع جديدة</button>' : ''}
    </div>`;
    return;
  }
  if (!list.length) {
    box.innerHTML = `<div class="empty"><h3>لا توجد نتائج</h3><p>غيّر عوامل التصفية أو البحث.</p></div>`;
    return;
  }
  box.innerHTML = list.map((t) => {
    const all = t.supply && t.inspect && t.receive;
    const role = trRole(t);
    const stages = STAGES.map(([key, label, icon]) => {
      const on = !!t[key];
      const tag = T.isManager ? 'button' : 'span';
      const attrs = T.isManager ? ` type="button" data-stage="${key}" data-id="${t.id}" data-on="${on ? '1' : '0'}"` : '';
      return `<${tag} class="stage ${on ? 'on' : 'off'}"${attrs} title="${label}: ${on ? 'تم' : 'لم يتم بعد'}">
        <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icon}</svg>
        <b>${label}</b><em>${on ? 'تم' : 'لم يتم'}</em>
      </${tag}>`;
    }).join('');
    const actions = T.isManager
      ? `<div class="card-actions">
          <button class="btn link sm" data-tract="edit" data-id="${t.id}">تعديل</button>
          <button class="btn link danger sm" data-tract="del" data-id="${t.id}">حذف</button>
        </div>` : '';
    return `<article class="card tr-card ${all ? 'st-done' : 'st-active'}">
      <div class="card-body">
        <div class="card-main">
          <div class="card-head"><h3>${esc(t.name)}</h3>
            <span class="badge">${all ? 'اكتملت المراحل' : 'قيد المتابعة'}</span></div>
          <div class="stages">${stages}</div>
        </div>
        <div class="emp-box role-${role}">
          <div class="emp-top"><i class="emp-ava" aria-hidden="true">${esc((t.assignee || '؟').trim().charAt(0))}</i><b class="emp-name">${esc(t.assignee)}</b></div>
          <div class="emp-dates">أُضيفت: ${fmtDate(t.day)}</div>
        </div>
      </div>
      ${actions}
    </article>`;
  }).join('');
}

function openTr(item) {
  if (!T.isManager) return;
  editingTrId = item ? item.id : null;
  $('trModalTitle').textContent = item ? 'تعديل شهادة التتبع' : 'شهادة تتبع جديدة';
  $('trError').hidden = true;
  const opts = T.users.filter((u) => u.active);
  $('trAssignee').innerHTML = opts.map((u) =>
    `<option value="${esc(u.id)}">${esc(u.name)}${u.role === 'manager' ? ' (مدير)' : ''}</option>`).join('');
  const firstEmployee = opts.find((u) => u.role !== 'manager');
  if (item) $('trAssignee').value = item.assigneeId;
  else if (TF.emp) $('trAssignee').value = TF.emp;
  else if (firstEmployee) $('trAssignee').value = firstEmployee.id;
  $('trName').value = item ? item.name : '';
  $('trOverlay').hidden = false;
  setTimeout(() => $('trName').focus(), 30);
}
function closeTr() { $('trOverlay').hidden = true; editingTrId = null; }

async function submitTr(e) {
  e.preventDefault();
  const body = { assigneeId: $('trAssignee').value, name: $('trName').value.trim() };
  const err = (m) => { $('trError').textContent = m; $('trError').hidden = false; };
  if (!body.assigneeId) return err('اختر الموظف المسؤول');
  if (!body.name) return err('أدخل اسم صاحب شهادة التتبع');
  try {
    const editing = !!editingTrId;
    if (editing) await api('PUT', `/api/tracking/${editingTrId}`, body);
    else await api('POST', '/api/tracking', body);
    closeTr();
    await loadTracking(true);
    toast(editing ? 'تم حفظ التعديل' : 'تمت إضافة شهادة التتبع');
  } catch (er) { err(er.message); }
}

/* ------------------------------ wiring ------------------------------ */
document.addEventListener('DOMContentLoaded', () => {
  $('setupForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = $('setupError');
    errEl.hidden = true;
    try {
      const r = await api('POST', '/api/setup', {
        name: $('sName').value.trim(),
        email: $('sEmail').value.trim(),
        password: $('sPass').value,
      });
      afterLogin(r.user);
    } catch (err) { errEl.textContent = err.message; errEl.hidden = false; }
  });

  $('loginForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const errEl = $('loginError');
    errEl.hidden = true;
    try {
      const r = await api('POST', '/api/login', {
        email: $('lEmail').value.trim(),
        password: $('lPass').value,
      });
      afterLogin(r.user);
    } catch (err) { errEl.textContent = err.message; errEl.hidden = false; }
  });

  $('btnNew').addEventListener('click', () => openTask(null));
  $('fabNew').addEventListener('click', () => openTask(null));
  $('taskClose').addEventListener('click', closeTask);
  $('taskCancel').addEventListener('click', closeTask);
  $('taskForm').addEventListener('submit', submitTask);
  $('taskOverlay').addEventListener('click', (e) => { if (e.target === $('taskOverlay')) closeTask(); });

  // task notes
  $('notesClose').addEventListener('click', closeNotes);
  $('notesCancel').addEventListener('click', closeNotes);
  $('notesOverlay').addEventListener('click', (e) => { if (e.target === $('notesOverlay')) closeNotes(); });
  $('noteForm').addEventListener('submit', submitNote);
  $('notesList').addEventListener('click', (e) => {
    const b = e.target.closest('button[data-note-del]');
    if (b) deleteNote(b);
  });

  // day navigation
  $('dayPrev').addEventListener('click', async () => { S.day = addDays(S.day, -1); await loadState(true); });
  $('dayNext').addEventListener('click', async () => { S.day = addDays(S.day, 1); await loadState(true); });
  $('dayToday').addEventListener('click', async () => { S.day = S.today; await loadState(true); });
  $('dayPick').addEventListener('change', async (e) => {
    if (e.target.value) { S.day = e.target.value; await loadState(true); }
  });

  $('list').addEventListener('click', async (e) => {
    const b = e.target.closest('button[data-act]');
    if (!b || b.disabled) return;
    const id = b.dataset.id;
    const t = S.tasks.find((x) => x.id === id);
    if (!t) return;
    const act = b.dataset.act;
    if (act === 'edit') { openTask(t); return; }
    if (act === 'copy') {
      const key = b.dataset.field;
      const label = (NUM_FIELDS.find((f) => f[0] === key) || [, 'الرقم'])[1];
      copyNumber(t[key], label, b);
      return;
    }
    if (act === 'notes') { openNotes(id); return; }
    if (act === 'filestep') {
      const step = b.dataset.step;
      const on = !(step === 'office' ? t.officeDone : t.councilDone);
      await withBusy(b, async () => {
        try {
          await api('POST', `/api/tasks/${id}/step`, { step, on });
          await loadState(true);
          const name = step === 'office' ? 'المكتب' : 'المجلس';
          toast(on ? `اتسجل وصول الملف إلى ${name}` : `اتشال تسجيل ${name}`);
        } catch (err) {
          toast(err.message || 'الخطوة لم تُحفظ');
        }
      });
      return;
    }
    if (act === 'portal') {
      // the portal answers only from inside Egypt, so this hands the inquiry to
      // the small program on his office PC and the answer lands on the card
      await withBusy(b, async () => {
        try {
          const r = await api('POST', `/api/tasks/${id}/job`, {});
          await loadState(true);
          toast(r && r.already ? 'الطلب مستني برنامج المكتب بالفعل' : 'اتبعث لبرنامج المكتب، والنتيجة هتنزل هنا لوحدها');
        } catch (err) {
          toast(err.message || 'تعذّر إرسال الطلب لبرنامج المكتب');
        }
      });
      return;
    }
    if (act === 'inq-add') { INQ_EDIT = { taskId: id, id: null, text: '' }; renderList(); focusInq(); return; }
    if (act === 'inq-edit') {
      const q = S.inquiries.find((x) => x.id === b.dataset.inq);
      if (!q) return;
      INQ_EDIT = { taskId: id, id: q.id, text: q.text };
      renderList();
      focusInq();
      return;
    }
    if (act === 'inq-cancel') { INQ_EDIT = null; renderList(); return; }
    if (act === 'inq-save') { await saveInquiry(id, b.dataset.inq || null, b); return; }
    if (act === 'inq-del') {
      if (!confirm('حذف نتيجة الاستعلام دي؟')) return;
      await withBusy(b, async () => {
        try {
          await api('DELETE', `/api/inquiries/${b.dataset.inq}`);
          await loadState(true);
          toast('تم حذف نتيجة الاستعلام');
        } catch (err) {
          toast(err.message);
        }
      });
      return;
    }
    if (act === 'del' && !confirm(`حذف «${t.title}»؟`)) return;
    if (act === 'stage') {
      const stage = b.dataset.stage;
      const on = b.dataset.on !== '1';
      await withBusy(b, async () => {
        clearOpError();
        try {
          await api('POST', `/api/tasks/${id}/stage`, { stage, done: on });
          await loadState(true);
          const label = (PAPERS.find((p) => p[0] === stage) || [, ''])[1];
          toast(on ? `${label}: تم` : `${label}: لم يتم`);
        } catch (err) {
          opError(`لم يتم الحفظ: ${err.message}`);
        }
      });
      return;
    }
    await withBusy(b, async () => {
      clearOpError();
      try {
        if (act === 'step') {
          const to = Number(b.dataset.to);
          try {
            const saved = await api('POST', `/api/tasks/${id}/progress`, { progress: to, from: t.progress || 0 });
            await loadState(true);
            if (saved.progress >= 100) toast('تم إنجاز المهمة 100%');
            else toast(`نسبة الإنجاز الآن ${saved.progress}%`);
          } catch (err) {
            // our own earlier attempt landed and the answer was lost: that is
            // a success, not a conflict
            if (err.status === 409 && err.task && err.task.progress === to) {
              await loadState(true);
              toast(`نسبة الإنجاز الآن ${to}%`);
              return;
            }
            throw err;
          }
        } else if (act === 'done' || act === 'undone') {
          await api('POST', `/api/tasks/${id}/done`, { done: act === 'done' });
          await loadState(true);
          toast(act === 'done' ? 'تم إغلاق المهمة كمكتملة' : 'أُعيد فتح المهمة');
        } else if (act === 'plusday') {
          const next = addDays(t.end, 1);
          try {
            await api('POST', `/api/tasks/${id}/extend`, { from: t.end });
            await loadState(true);
            toast(`تم تأجيل الموعد النهائي إلى ${fmtDate(next)}`);
          } catch (err) {
            if (err.status === 409 && err.task && err.task.end === next) {
              await loadState(true);
              toast(`تم تأجيل الموعد النهائي إلى ${fmtDate(next)}`);
              return;
            }
            throw err;
          }
        } else if (act === 'del') {
          try {
            await api('DELETE', `/api/tasks/${id}`);
          } catch (err) {
            // already gone: an earlier attempt went through and the answer was lost
            if (err.status !== 404) throw err;
          }
          await loadState(true);
          toast('تم حذف المهمة');
        }
      } catch (err) {
        // the write did not land: say so and show what the server really has
        opError(`لم يتم الحفظ: ${err.message}`);
        if (err.status === 409) await loadState(true);
      }
    });
  });

  $('empFilter').addEventListener('change', (e) => { F.emp = e.target.value; renderList(); });
  $('search').addEventListener('input', (e) => { F.q = e.target.value; renderList(); });
  const setStatus = (status) => { F.status = status; syncFilters(); renderList(); };
  $('chips').addEventListener('click', (e) => {
    const c = e.target.closest('.chip');
    if (!c) return;
    setStatus(c.dataset.status);
  });
  $('stats').addEventListener('click', (e) => {
    const b = e.target.closest('.stat');
    if (!b || typeof b.dataset.stat !== 'string') return;
    setStatus(b.dataset.stat);
  });


  // the three tabs: two boards that share the page, and the tracking list
  document.querySelectorAll('.tab').forEach((b) => b.addEventListener('click', () => {
    const t = b.dataset.tab;
    if (t === 'tracking') openTracking();
    else if (t === 'nile') openNile();
    else if (t === 'cases') switchBoard('cases');
    else if (t === 'licenses') switchBoard('licenses');
    else if (t === 'legal') switchBoard('legal');
    else switchBoard('tasks');
  }));
  $('nileGrid').addEventListener('click', (e) => {
    const card = e.target.closest('button[data-nile]');
    if (card) switchBoard(card.dataset.nile);
  });
  $('btnNileBack').addEventListener('click', openNile);
  $('nileToTasks').addEventListener('click', () => switchBoard('tasks'));
  $('btnTrNew').addEventListener('click', () => openTr(null));
  $('trClose').addEventListener('click', closeTr);
  $('trCancel').addEventListener('click', closeTr);
  $('trForm').addEventListener('submit', submitTr);
  $('trOverlay').addEventListener('click', (e) => { if (e.target === $('trOverlay')) closeTr(); });
  $('trSearch').addEventListener('input', (e) => { TF.q = e.target.value; renderTracking(); });
  $('trEmpFilter').addEventListener('change', (e) => { TF.emp = e.target.value; renderTracking(); });
  $('trList').addEventListener('click', async (e) => {
    const st = e.target.closest('button[data-stage]');
    const ac = e.target.closest('button[data-tract]');
    try {
      if (st) {
        await api('POST', `/api/tracking/${st.dataset.id}/stage`, { stage: st.dataset.stage, done: st.dataset.on !== '1' });
        await loadTracking(true);
      } else if (ac) {
        const t = T.items.find((x) => x.id === ac.dataset.id);
        if (!t) return;
        if (ac.dataset.tract === 'edit') openTr(t);
        else if (confirm(`حذف شهادة التتبع «${t.name}»؟`)) {
          await api('DELETE', `/api/tracking/${t.id}`);
          await loadTracking(true);
          toast('تم الحذف');
        }
      }
    } catch (err) { toast(err.message); }
  });

  // report
  $('btnReport').addEventListener('click', openReport);
  $('reportBack').addEventListener('click', () => { show('view-app'); loadState(true); });
  $('reportMonth').addEventListener('change', loadReport);
  $('reportCsv').addEventListener('click', exportCsv);
  $('reportPrint').addEventListener('click', () => window.print());

  // user menu
  $('btnUser').addEventListener('click', (e) => {
    e.stopPropagation();
    const m = $('userMenu');
    m.hidden = !m.hidden;
    $('btnUser').setAttribute('aria-expanded', String(!m.hidden));
  });
  document.addEventListener('click', () => { $('userMenu').hidden = true; });

  $('btnUsers').addEventListener('click', openUsers);
  $('btnHelper').addEventListener('click', openHelper);
  $('helperClose').addEventListener('click', () => { $('helperOverlay').hidden = true; });
  $('helperClose2').addEventListener('click', () => { $('helperOverlay').hidden = true; });
  $('helperGen').addEventListener('click', async () => {
    try {
      const r = await api('POST', '/api/helper/token', {});
      $('helperToken').value = r.token || '';
      toast('اتولد توكن جديد — الصقه في برنامج المكتب');
    } catch (err) { toast(err.message || 'تعذّر توليد التوكن'); }
  });
  $('helperCopy').addEventListener('click', async () => {
    const v = $('helperToken').value.trim();
    if (!v) { toast('مفيش توكن بعد'); return; }
    try { await navigator.clipboard.writeText(v); toast('تم نسخ التوكن'); }
    catch { $('helperToken').select(); toast('اضغط Ctrl+C للنسخ'); }
  });
  $('usersClose').addEventListener('click', closeUsers);
  $('usersOverlay').addEventListener('click', (e) => { if (e.target === $('usersOverlay')) closeUsers(); });
  $('usersList').addEventListener('click', (e) => {
    const b = e.target.closest('button[data-uact]');
    if (b) userAction(b);
  });
  $('newUserForm').addEventListener('submit', submitUser);

  $('btnPassword').addEventListener('click', () => {
    $('passError').hidden = true; $('passOk').hidden = true;
    $('pCurrent').value = ''; $('pNew').value = '';
    $('passOverlay').hidden = false;
  });
  $('passClose').addEventListener('click', () => { $('passOverlay').hidden = true; });
  $('passCancel').addEventListener('click', () => { $('passOverlay').hidden = true; });
  $('passOverlay').addEventListener('click', (e) => { if (e.target === $('passOverlay')) $('passOverlay').hidden = true; });
  $('passForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    $('passError').hidden = true; $('passOk').hidden = true;
    try {
      await api('POST', '/api/me/password', { current: $('pCurrent').value, new: $('pNew').value });
      $('passOk').hidden = false;
      $('pCurrent').value = ''; $('pNew').value = '';
    } catch (err) {
      $('passError').textContent = err.message;
      $('passError').hidden = false;
    }
  });

  $('btnLogout').addEventListener('click', async () => {
    try { await api('POST', '/api/logout'); } catch (e) { /* ignore */ }
    stopPolling(); if (trTimer) clearInterval(trTimer); trTimer = null; trLastJSON = '';
    S = { me: null, users: [], tasks: [], day: '', today: '', isManager: false };
    BOARD = 'tasks';
    F = { q: '', emp: '', status: '' };
    lastStateJSON = '';
    $('lPass').value = '';
    show('view-login');
  });

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape') return;
    ['taskOverlay', 'notesOverlay', 'usersOverlay', 'passOverlay', 'trOverlay'].forEach((id) => { if (!$(id).hidden) $(id).hidden = true; });
    $('userMenu').hidden = true;
  });

  boot();
});
