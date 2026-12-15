# متابعة مهام الموظفين — Task Manager (web)

Multi-user task board for a small office: one manager and employees, one shared
database, Arabic RTL interface that works on phones and desktops.

Each person signs in and sees the same live board. Status is derived from the
dates the manager sets:

| state | colour | when |
|---|---|---|
| شغّالة (active) | neutral | today is between the start and end date |
| لسه ما بدأتش (upcoming) | neutral-blue | today is before the start date |
| خلصت (done) | green | someone pressed «تم التنفيذ» |
| متأخرة (late) | red | the end date has passed and it is not done |

The four tiles at the top of the board are also the status filter: press
«مهام اليوم» to see every task of the day, or «قيد التنفيذ» / «متأخرة» /
«مكتملة» to see only that state. The chosen tile is ringed and the chip row
under it follows along, so either control shows the same filter.

The manager creates and edits tasks and manages accounts. An employee can mark
their own tasks done. Nobody else can change anything.

Every task has its own notes. «ملاحظات» on a task opens its list: notes are
numbered in the order they were written (1, 2, 3…), each keeps the author's name
and the date and time it was added, and a task can carry as many as needed (a
delay reason, a follow-up, anything). The manager writes on any task, an
employee on the task assigned to him, and only those two see that task's notes.

## The tabs

The switcher at the top carries five sections:

| tab | what it holds |
|---|---|
| «المهام» | the employees' task board |
| «التتبع الزمني» | tracking certificates, with the three stages |
| «التصالحات» | reconciliation files, on a task board of their own |
| «التراخيص» | licences, on a task board of their own |
| «التقنين» | legalisation files, on a task board of their own |
| «مكتب النيل» | the office's client files: one icon that opens three — «الملفات الهامة»، «الملفات الجاهزة للاعتماد»، «الملفات المعتمدة» |

«مكتب النيل» is one entry in the switcher that opens a landing screen with
three icons, each counting its own list (`/api/nile`); a file is an ordinary
task row on one of three boards (`nile_important`, `nile_ready`,
`nile_approved`) with the client's name as the title, so it carries the same
card, notes, percentage, dates, «+ يوم» and delete as a task. A back button on
the board returns to the three icons.

«المهام», «التصالحات», «التراخيص» and «التقنين» are the same board: same card,
same status colours, same notes, same add/edit/delete and «+ يوم». Each keeps a
separate list, so nothing is shared between them. A task row carries a `board`
column (`tasks`, `cases`, `licenses`, `legal`) and the page asks for one board at
a time (`/api/state?board=legal`); rows written before that column existed belong
to «المهام». The monthly report counts the employees' board only.

### The three papers on a تصالح card

Every card on «التصالحات» carries three toggles at its foot — «الزراعة»,
«إفادة مجلس قروي», «التتبع الزمني» — one per paper the file needs. Red means it
is not done, green means it is; the manager or the employee the file is assigned
to flips them, and each one is its own column (`stage_plant`, `stage_council`,
`stage_track`) written by `POST /api/tasks/{id}/stage`, so flipping a paper can
never overwrite a title, a percentage or another paper.

## Saving safely

Two people share one board from phones and the office PC, and the free server
sleeps, so a save has to survive a slow or dropped connection without writing
twice or overwriting someone else's change:

- **One write per tap.** The save button is disabled while its request is in
  flight, and every save attempt carries an `opId`. A retry after a dropped
  connection reuses it, so the server returns the row it already wrote instead
  of adding a second one (`tasks.op_id`, `task_notes.op_id`, unique).
- **No silent overwrites.** Every row carries a `rev` that goes up on each
  write. An edit sends the `rev` it opened with; «+10%» and «−10%» send the
  percentage they were drawn with; «+ يوم» is its own endpoint (`/extend`) that
  only moves the deadline. If the row moved in between, the server answers
  `409` with the current row and the page says so in Arabic instead of
  pretending the save worked.
- **An edit only sends what changed.** Leaving the percentage untouched in the
  edit form leaves it untouched in the database.
- **A failure is visible.** A write that fails keeps the form open with
  everything typed, shows the reason in Arabic, and card buttons raise a bar
  that stays until it is dismissed. Requests give up only after 95 seconds,
  long enough for the free instance to wake.
- **The board ignores stale answers.** Every `/api/state` request is numbered;
  an answer to an older poll never replaces a newer board, so a save no longer
  disappears for twelve seconds.
- **Failures leave a trace.** 5xx, 409 and slow requests are logged with the
  method, path, status, duration and the Arabic error.

## Staying awake on the free plan

A free Render web service spins down after about fifteen minutes without
inbound traffic, and the next visit then waits ~50 seconds for it to wake.
`keepalive.go` pings the service's own public address every ten minutes, from
inside the service, so once it has been opened it stays up:

- the target is `RENDER_EXTERNAL_URL` (set by Render); `RENDER_EXTERNAL_HOSTNAME`
  and `APP_PUBLIC_URL` are fallbacks, and the last resort is the service URL;
- the loop starts after the listener is open, runs in its own goroutine, and a
  ping that fails or panics is caught, so it can never delay or crash a request;
- `GET /healthz` answers `ok keepalive_pings=N last_ping=<time>`, which shows the
  loop is running; the logs carry the first ping, any change of state, and one
  summary line an hour.

## الحضور — NILE ATTEND (its own app at /attendance/)

A separate installable app on the same service, for attendance by location. It
has its own page, its own manifest and icon, its own screens and its own
tables (`att_staff`, `attendance`); nothing is shared with the task board
except the server and the database instance.

- The employee opens `/attendance/`, picks his name and taps «حاضر». The
  browser asks for location permission; the server stores the time it saw and
  the coordinates and accuracy the phone reported. «انصراف» closes the same
  day. The time is always the server's, read in `Africa/Cairo`.
- Each employee can carry a short personal code, and the manager decides per
  employee whether it is asked for (`code`, `require_code`). With it on, the
  mark needs the right code and a wrong one is refused in Arabic; without it,
  picking the name is enough. The code never leaves the server for anyone but
  the manager.
- The manager can set a work location (`att_settings`) and a radius. Every mark
  is measured against it: a check-in from outside is stored normally and
  labelled «خارج النطاق» with the distance, never rejected. The manager can
  clear it again.
- One row per employee per day (`UNIQUE (staff_id, day)`). A second «حاضر» the
  same day is refused with the time already stored, in Arabic, and nothing is
  written.
- Without a manager session the page carries only the names to pick: no times,
  no counts, no staff list, and nothing about anyone else's day. The person
  sees his own stamp after the tap (and the time already saved if he taps
  twice). The day list, the counts, the coordinates, the month and the staff
  list come back only to a signed-in manager, who signs in with his own task
  board account on the same site.
- The manager screen has today's list (times, accuracy, coordinates, a maps
  link, and a delete), the month (days with a clock-in, days with no clock-in,
  average arrival; the second number counts days the team recorded attendance
  and this employee did not, so it is not a payroll figure) and the staff list
  (add, edit, deactivate, delete, plus an optional import of the account
  names). When no work location is set, the day view says so instead of
  quietly treating everyone as inside.
- `manifest.json`, `sw.js` and the two icons make it installable on Android; the
  service worker caches the shell only and never the API.

## Run it locally

```bash
go build -o tasks .
./tasks            # http://localhost:8080
```

With no `DATABASE_URL`, data goes to `data/app.json` (one file, easy to back up).
Open the page, the first screen asks you to create the manager account.

Flags / env:

| env | meaning |
|---|---|
| `PORT` | port to listen on (default 8080) |
| `DATABASE_URL` | Postgres connection string; when set, Postgres is used instead of the JSON file |
| `DATA_FILE` | JSON file path when Postgres is not used (default `data/app.json`) |
| `COOKIE_SECURE=1` | mark the session cookie `Secure` (set it when serving over HTTPS) |

## Run it hosted (free tier)

The app is a single Go binary with no dependencies at runtime. It is built for a
free Render web service + a free Neon Postgres database. Both are free without a
credit card.

1. **Neon** (database): create a project, region `AWS eu-central-1` (Frankfurt).
   Copy the connection string (`postgresql://user:pass@host/db?sslmode=require`).
   The tables are created automatically on first start.
2. **Render** (app): New → Web Service → connect the repository with this code.
   - Runtime: Go
   - Build command: `go build -o app .`
   - Start command: `./app`
   - Plan: Free
   - Region: Frankfurt
   - Environment variable: `DATABASE_URL` = the Neon string
   - Add `COOKIE_SECURE=1` (Render serves HTTPS)
3. Open the service URL. The first screen creates the manager account. Then add
   the employees from «الموظفين والحسابات».

`render.yaml` in this folder does the same thing as a Render Blueprint, if the
repository is connected as a Blueprint instead of a plain web service.

`Dockerfile` is included for any host that prefers a container.

## Structure

```
main.go        HTTP routes and handlers
auth.go        password hashing (PBKDF2-SHA256), sessions, login throttle
store.go       models + the Store interface
store_pg.go    Postgres implementation (hosted)
store_file.go  JSON-file implementation (local, single server)
notes.go       task notes: model, store methods, handlers
keepalive.go   self-ping that keeps the free instance from spinning down
attendance.go  الحضور: staff, marks, handlers, both stores
nile.go        مكتب النيل: the counts behind its three icons
web/attendance/  the attendance app (NILE ATTEND): its own page, CSS, manifest, icons
web/           the whole UI: index.html, style.css, app.js (no build step)
```

Both stores implement the same `Store` interface, so swapping the database does
not touch the handlers or the page.

## Notes

- Passwords: PBKDF2-HMAC-SHA256, 210k iterations, per-user salt.
- Sessions: random token in an HttpOnly, SameSite=Lax cookie, hashed in the
  database, 30 days.
- No email is sent anywhere; the manager hands out the initial password.
- Dates are stored as `DATE` and compared in `Africa/Cairo`.
