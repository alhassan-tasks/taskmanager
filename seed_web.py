import json, urllib.request, urllib.error, http.cookiejar, sys

BASE = sys.argv[1] if len(sys.argv) > 1 else 'http://127.0.0.1:8099'

cj = http.cookiejar.CookieJar()
op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cj))

def call(method, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method,
                                 headers={'Content-Type': 'application/json'} if body is not None else {})
    with op.open(req) as r:
        return json.loads(r.read().decode())

call('POST', '/api/setup', {'name': 'مهندس الحسن', 'email': 'epnile1@gmail.com', 'password': 'ManagerPass1'})
ids = {}
for name, email in [('أحمد محمد', 'ahmed@office.test'), ('محمود عبد الله', 'mahmoud@office.test'),
                    ('سيد حسن', 'sayed@office.test'), ('محمد فتحي', 'mohamed@office.test'),
                    ('خالد إبراهيم', 'khaled@office.test')]:
    u = call('POST', '/api/users', {'name': name, 'email': email, 'password': 'EmpPass123', 'role': 'employee'})
    ids[name] = u['id']

tasks = [
    ('أحمد محمد', 'مراجعة ملف التصاريح', '2026-12-01', '2026-12-04',
     'مراجعة أوراق التصريح الأول وتحديد النواقص مع مكتب الهندسة قبل التقديم.'),
    ('خالد إبراهيم', 'تحديث جدول الصرف', '2026-12-02', '2026-12-05',
     'تحديث جدول الصرف اليومي وتسليمه للمهندس المسؤول.'),
    ('محمود عبد الله', 'حصر كميات الحفر', '2026-12-03', '2026-12-10',
     'حصر كميات الحفر للمرحلة الأولى وتوريد الجدول بالأسعار.'),
    ('سيد حسن', 'تسليم تقرير المعاينة', '2026-11-20', '2026-11-30',
     'تقرير معاينة المبنى مع الصور والملاحظات.'),
    ('محمد فتحي', 'متابعة مقاول الكهرباء', '2026-12-08', '2026-12-15',
     'متابعة تركيب لوحة الكهرباء الرئيسية وتسجيل الملاحظات.'),
]
made = []
for name, title, s, e, det in tasks:
    made.append(call('POST', '/api/tasks', {'assigneeId': ids[name], 'title': title, 'details': det, 'start': s, 'end': e}))
call('POST', '/api/tasks/%s/done' % made[3]['id'], {'done': True})
print('seeded', len(made), 'tasks,', len(ids) + 1, 'users')
