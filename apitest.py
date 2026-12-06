import json, urllib.request, urllib.error, http.cookiejar, sys

BASE = 'http://127.0.0.1:8099'

def client():
    cj = http.cookiejar.CookieJar()
    op = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cj))
    return op

def call(op, method, path, body=None, expect=200, label=''):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method,
                                 headers={'Content-Type': 'application/json'} if body is not None else {})
    try:
        with op.open(req) as r:
            code, raw = r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        code, raw = e.code, e.read().decode()
    ok = 'OK ' if code == expect else 'FAIL'
    print(f'{ok} {label or method+" "+path} -> {code} (expected {expect}) {raw[:150]}')
    try:
        return json.loads(raw)
    except Exception:
        return raw

mgr = client()
call(mgr, 'GET', '/api/me', label='me (fresh install)')
call(mgr, 'POST', '/api/setup', {'name': 'مهندس الحسن', 'email': 'EPNILE1@gmail.com', 'password': 'short'}, expect=400, label='setup short password')
call(mgr, 'POST', '/api/setup', {'name': 'مهندس الحسن', 'email': 'EPNILE1@gmail.com', 'password': 'ManagerPass1'}, label='setup manager')
call(mgr, 'POST', '/api/setup', {'name': 'x', 'email': 'a@b.com', 'password': 'ManagerPass1'}, expect=403, label='setup again blocked')

users = {}
for name, email in [('أحمد محمد', 'ahmed@office.test'), ('محمود عبد الله', 'mahmoud@office.test'), ('سيد حسن', 'sayed@office.test'), ('محمد فتحي', 'mohamed@office.test'), ('خالد إبراهيم', 'khaled@office.test')]:
    u = call(mgr, 'POST', '/api/users', {'name': name, 'email': email, 'password': 'EmpPass123', 'role': 'employee'}, label=f'create user {name}')
    users[name] = u['id']

call(mgr, 'POST', '/api/users', {'name': 'مكرر', 'email': 'ahmed@office.test', 'password': 'EmpPass123'}, expect=409, label='duplicate email')

tasks = [
    ('أحمد محمد', 'مراجعة ملف التصاريح', '2026-12-01', '2026-12-04', 'مراجعة أوراق التصريح الأول وتحديد النواقص مع مكتب الهندسة قبل التقديم.'),
    ('محمود عبد الله', 'حصر كميات الحفر', '2026-12-03', '2026-12-10', 'حصر كميات الحفر للمرحلة الأولى وتوريد الجدول بالأسعار.'),
    ('خالد إبراهيم', 'تحديث جدول الصرف', '2026-12-02', '2026-12-05', 'تحديث جدول الصرف اليومي وتسليمه للمهندس المسؤول.'),
    ('سيد حسن', 'تسليم تقرير المعاينة', '2026-11-20', '2026-11-30', 'تقرير معاينة المبنى مع الصور والملاحظات.'),
    ('محمد فتحي', 'متابعة مقاول الكهرباء', '2026-12-08', '2026-12-15', 'متابعة تركيب لوحة الكهرباء الرئيسية وتسجيل الملاحظات.'),
]
made = []
for name, title, s, e, det in tasks:
    t = call(mgr, 'POST', '/api/tasks', {'assigneeId': users[name], 'title': title, 'details': det, 'start': s, 'end': e}, label=f'create task {title}')
    made.append(t)

call(mgr, 'POST', '/api/tasks', {'assigneeId': users['أحمد محمد'], 'title': 'بلا تاريخ', 'start': '', 'end': ''}, expect=400, label='task without dates')
call(mgr, 'POST', '/api/tasks', {'assigneeId': users['أحمد محمد'], 'title': 'مقلوب', 'start': '2026-12-10', 'end': '2026-12-01'}, expect=400, label='end before start')

call(mgr, 'POST', f"/api/tasks/{made[3]['id']}/done", {'done': True}, label='manager marks done')

st = call(mgr, 'GET', '/api/state', label='manager state')
print('   tasks:', len(st['tasks']), 'users:', len(st['users']), 'today:', st['today'], 'isManager:', st['isManager'])
print('   emails visible to manager:', 'email' in st['users'][0])

# employee session
emp = client()
call(emp, 'POST', '/api/login', {'email': 'ahmed@office.test', 'password': 'wrong'}, expect=401, label='employee wrong password')
call(emp, 'POST', '/api/login', {'email': 'ahmed@office.test', 'password': 'EmpPass123'}, label='employee login')
est = call(emp, 'GET', '/api/state', label='employee state')
print('   employee sees tasks:', len(est['tasks']), 'isManager:', est['isManager'])
print('   employee sees emails:', 'email' in est['users'][0])
call(emp, 'POST', '/api/tasks', {'assigneeId': users['أحمد محمد'], 'title': 'من الموظف', 'start': '2026-12-01', 'end': '2026-12-02'}, expect=403, label='employee cannot create task')
call(emp, 'POST', f"/api/tasks/{made[1]['id']}/done", {'done': True}, expect=403, label="employee cannot close someone else's task")
call(emp, 'DELETE', f"/api/tasks/{made[1]['id']}", expect=403, label='employee cannot delete')
call(emp, 'POST', f"/api/tasks/{made[0]['id']}/done", {'done': True}, label='employee closes own task')
call(emp, 'POST', '/api/users', {'name': 'x', 'email': 'x@y.com', 'password': 'EmpPass123'}, expect=403, label='employee cannot create users')
call(emp, 'POST', '/api/me/password', {'current': 'nope', 'new': 'NewPass123'}, expect=400, label='wrong current password')
call(emp, 'POST', '/api/me/password', {'current': 'EmpPass123', 'new': 'NewPass123'}, label='change own password')
emp2 = client()
call(emp2, 'POST', '/api/login', {'email': 'ahmed@office.test', 'password': 'NewPass123'}, label='login with new password')

call(mgr, 'POST', f"/api/users/{users['محمد فتحي']}/active", {'active': False}, label='deactivate user')
call(emp, 'POST', '/api/login', {'email': 'mohamed@office.test', 'password': 'EmpPass123'}, expect=403, label='deactivated user blocked')
call(mgr, 'POST', f"/api/users/{users['محمد فتحي']}/active", {'active': True}, label='reactivate user')
call(mgr, 'POST', '/api/users/' + users['أحمد محمد'] + '/password', {'password': 'ResetPass123'}, label='manager resets password')

call(mgr, 'GET', '/api/state', label='final state')
call(mgr, 'POST', '/api/logout', label='logout')
call(mgr, 'GET', '/api/state', expect=401, label='state after logout blocked')
