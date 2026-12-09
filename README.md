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

The switcher at the top carries four sections:

| tab | what it holds |
|---|---|
| «المهام» | the employees' task board |
| «التتبع الزمني» | tracking certificates, with the three stages |
| «التصالحات» | reconciliation files, on a task board of their own |
| «التراخيص» | licences, on a task board of their own |

«المهام», «التصالحات» and «التراخيص» are the same board: same card, same status
colours, same notes, same add/edit/delete and «+ يوم». Each keeps a separate
list, so nothing is shared between them. A task row carries a `board` column
(`tasks`, `cases`, `licenses`) and the page asks for one board at a time
(`/api/state?board=cases`); rows written before that column existed belong to
«المهام». The monthly report counts the employees' board only.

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
