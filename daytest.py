import json, urllib.request, urllib.error, http.cookiejar, sys

B = 'http://127.0.0.1:8099'
cj = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cj))

def call(method, path, body=None, expect=200, label=''):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(B + path, data=data, method=method,
                                 headers={'Content-Type': 'application/json'} if body is not None else {})
    try:
        with op.open(req) as r:
            code, raw = r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        code, raw = e.code, e.read().decode()
    ok = 'OK  ' if code == expect else 'FAIL'
    print(f'{ok} {label or path} -> {code} {raw[:110]}')
    try:
        return json.loads(raw)
    except Exception:
        return raw

call('POST', '/api/setup', {'name': 'مهندس الحسن', 'email': 'epnile1@gmail.com', 'password': 'ManagerPass1'}, label='setup')
ids = {}
for n, e in [('أحمد محمد','a@x.test'),('خالد إبراهيم','k@x.test'),('محمود عبد الله','m@x.test'),('سيد حسن','s@x.test'),('محمد فتحي','f@x.test')]:
    ids[n] = call('POST', '/api/users', {'name': n, 'email': e, 'password': 'EmpPass123', 'role': 'employee'}, label='user '+n)['id']

# yesterday's tasks: one done, two open
y1 = call('POST', '/api/tasks', {'assigneeId': ids['أحمد محمد'], 'title': 'مراجعة ملف التصاريح', 'details': 'مراجعة أوراق التصريح الأول وتحديد النواقص مع مكتب الهندسة قبل التقديم.', 'start': '2026-12-01', 'end': '2026-12-04', 'day': '2026-12-05'}, label='task yesterday 1')
y2 = call('POST', '/api/tasks', {'assigneeId': ids['خالد إبراهيم'], 'title': 'تحديث جدول الصرف', 'details': 'تحديث جدول الصرف اليومي وتسليمه للمهندس المسؤول.', 'start': '2026-12-02', 'end': '2026-12-08', 'day': '2026-12-05'}, label='task yesterday 2')
y3 = call('POST', '/api/tasks', {'assigneeId': ids['سيد حسن'], 'title': 'تسليم تقرير المعاينة', 'details': 'تقرير معاينة المبنى مع الصور والملاحظات.', 'start': '2026-11-28', 'end': '2026-12-03', 'day': '2026-12-05'}, label='task yesterday 3')
call('POST', f"/api/tasks/{y3['id']}/done", {'done': True}, label='done yesterday task')

st = call('GET', '/api/state?day=2026-12-05', label='day 2026-12-05')
print('   tasks on 05:', len(st['tasks']), [ (t['title'], t['done'], t['currentDay']) for t in st['tasks'] ])

st = call('GET', '/api/state?day=2026-12-06', label='day 2026-12-06 (today)')
print('   tasks on 06:', len(st['tasks']))
for t in st['tasks']:
    print('     -', t['title'], '| day', t['day'], '| current', t['currentDay'], '| done', t['done'], t.get('doneAt',''))

t1 = call('POST', '/api/tasks', {'assigneeId': ids['محمود عبد الله'], 'title': 'حصر كميات الحفر', 'details': 'حصر كميات الحفر للمرحلة الأولى وتوريد الجدول بالأسعار.', 'start': '2026-12-03', 'end': '2026-12-10', 'day': '2026-12-06'}, label='task today')
call('POST', '/api/tasks', {'assigneeId': ids['محمد فتحي'], 'title': 'متابعة مقاول الكهرباء', 'details': 'متابعة تركيب لوحة الكهرباء الرئيسية وتسجيل الملاحظات.', 'start': '2026-12-08', 'end': '2026-12-15', 'day': '2026-12-06'}, label='task today 2')

st = call('GET', '/api/state?day=2026-12-06', label='today after adding')
print('   tasks:', len(st['tasks']))

# simulate a skipped day: ask for 2026-12-09 and check everything unfinished moved there
st = call('GET', '/api/state?day=2026-12-09', label='jump to 2026-12-09')
print('   tasks alive on 09:', len(st['tasks']), [(t['title'], t['day'], t['currentDay']) for t in st['tasks']])

# and back: yesterday page still shows its own tasks
st = call('GET', '/api/state?day=2026-12-05', label='back to 2026-12-05')
print('   tasks on 05:', len(st['tasks']))

rep = call('GET', '/api/report?month=2026-12', label='report dec')
print('   report rows:', len(rep['tasks']))
rep = call('GET', '/api/report?month=2026-11', label='report nov')
print('   report rows nov:', len(rep['tasks']), [t['title'] for t in rep['tasks']])
