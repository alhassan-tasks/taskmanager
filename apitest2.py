import json, urllib.request, urllib.error, http.cookiejar

BASE = 'http://127.0.0.1:8099'

def client():
    cj = http.cookiejar.CookieJar()
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(cj))

def call(op, method, path, body=None, expect=200, label=''):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method,
                                 headers={'Content-Type': 'application/json'} if body is not None else {})
    try:
        with op.open(req) as r:
            code, raw = r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        code, raw = e.code, e.read().decode()
    ok = 'OK  ' if code == expect else 'FAIL'
    print(f'{ok} {label or method + " " + path} -> {code} (want {expect}) {raw[:120]}')
    try:
        return json.loads(raw)
    except Exception:
        return raw

mgr = client()
call(mgr, 'POST', '/api/setup', {'name': 'مدير', 'email': 'm@test.io', 'password': 'ManagerPass1'}, label='setup')
u = call(mgr, 'POST', '/api/users', {'name': 'موظف', 'email': 'e@test.io', 'password': 'EmpPass123', 'role': 'employee'}, label='create employee')

base = {'assigneeId': u['id'], 'title': 'بند اختبار', 'details': 'تفاصيل', 'start': '2026-12-01', 'end': '2026-12-20'}

# --- create with an operation id, then repeat it (a retried save) ---
t = call(mgr, 'POST', '/api/tasks', dict(base, board='legal', opId='op-1'), label='create (op-1)')
again = call(mgr, 'POST', '/api/tasks', dict(base, board='legal', opId='op-1'), label='create again same opId')
print('   same row returned:', again['id'] == t['id'], '| rev:', t['rev'], '| board:', t['board'])

st = call(mgr, 'GET', '/api/state?board=legal', label='state legal')
print('   legal rows:', len(st['tasks']))
st = call(mgr, 'GET', '/api/state?board=cases', label='state cases')
print('   cases rows:', len(st['tasks']))

# --- edit guarded by rev ---
put = dict(base, title='بند اختبار معدل', opId='op-2', rev=t['rev'])
e1 = call(mgr, 'PUT', f"/api/tasks/{t['id']}", put, label='edit with current rev')
print('   rev after edit:', e1['rev'])
call(mgr, 'PUT', f"/api/tasks/{t['id']}", put, expect=409, label='edit with stale rev -> conflict')

# --- an edit that does not mention progress leaves it alone ---
call(mgr, 'POST', f"/api/tasks/{t['id']}/progress", {'progress': 40, 'from': 0}, label='progress 0 -> 40')
cur = call(mgr, 'GET', '/api/state?board=legal', label='state again')['tasks'][0]
call(mgr, 'PUT', f"/api/tasks/{t['id']}", dict(base, title='عنوان جديد', rev=cur['rev']), label='edit without progress')
cur2 = call(mgr, 'GET', '/api/state?board=legal', label='state after edit')['tasks'][0]
print('   progress kept:', cur2['progress'], '| title:', cur2['title'])

# --- two devices pressing +10% ---
call(mgr, 'POST', f"/api/tasks/{t['id']}/progress", {'progress': 50, 'from': 0}, expect=409, label='stale +10% refused')
call(mgr, 'POST', f"/api/tasks/{t['id']}/progress", {'progress': 50, 'from': 40}, label='fresh +10% accepted')

# --- + يوم is its own write ---
cur3 = call(mgr, 'GET', '/api/state?board=legal', label='state before extend')['tasks'][0]
ext = call(mgr, 'POST', f"/api/tasks/{t['id']}/extend", {'from': cur3['end']}, label='extend one day')
print('   end:', cur3['end'], '->', ext['end'], '| progress kept:', ext['progress'])
call(mgr, 'POST', f"/api/tasks/{t['id']}/extend", {'from': cur3['end']}, expect=409, label='extend from a stale end -> conflict')

# --- notes: a retried note is written once ---
n1 = call(mgr, 'POST', f"/api/tasks/{t['id']}/notes", {'body': 'ملاحظة', 'opId': 'note-1'}, label='note')
n2 = call(mgr, 'POST', f"/api/tasks/{t['id']}/notes", {'body': 'ملاحظة', 'opId': 'note-1'}, label='note retry same opId')
print('   same note:', n1['id'] == n2['id'])
notes = call(mgr, 'GET', f"/api/tasks/{t['id']}/notes", label='notes list')
print('   note count:', len(notes['notes']))

# --- delete, then delete again ---
call(mgr, 'DELETE', f"/api/tasks/{t['id']}", label='delete')
call(mgr, 'DELETE', f"/api/tasks/{t['id']}", expect=404, label='delete again -> 404')

# --- the four boards stay separate ---
ids = {}
for b in ('tasks', 'cases', 'licenses', 'legal'):
    x = call(mgr, 'POST', '/api/tasks', dict(base, title=f'بند {b}', board=b), label=f'create on {b}')
    ids[b] = x['id']
for b in ('tasks', 'cases', 'licenses', 'legal'):
    st = call(mgr, 'GET', f'/api/state?board={b}', label=f'state {b}')
    print(f'   {b}: {[t["title"] for t in st["tasks"]]}')
