package main

import (
	"database/sql"
	"errors"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// pgStore is the shared database used when the app is hosted: one Postgres for
// every device and every user.

type pgStore struct {
	db *sql.DB
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS users (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  email      TEXT NOT NULL UNIQUE,
  pass_hash  TEXT NOT NULL,
  role       TEXT NOT NULL,
  active     BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS tasks (
  id          TEXT PRIMARY KEY,
  assignee_id TEXT NOT NULL,
  assignee    TEXT NOT NULL,
  title       TEXT NOT NULL,
  details     TEXT NOT NULL DEFAULT '',
  start_date  DATE NOT NULL,
  end_date    DATE NOT NULL,
  day         DATE NOT NULL DEFAULT CURRENT_DATE,
  current_day DATE,
  done        BOOLEAN NOT NULL DEFAULT FALSE,
  done_day    DATE,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS tasks_assignee_idx ON tasks(assignee_id);
CREATE INDEX IF NOT EXISTS sessions_user_idx ON sessions(user_id);
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS day DATE;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS current_day DATE;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS done_day DATE;
UPDATE tasks SET day = created_at::date WHERE day IS NULL;
UPDATE tasks SET current_day = GREATEST(day, COALESCE(done_day, day)) WHERE current_day IS NULL;
`

// boardSchemaSQL splits the task table into the two boards. Older rows were all
// on the employees' board, so the column defaults to «tasks».
const boardSchemaSQL = `
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS board TEXT NOT NULL DEFAULT 'tasks';
CREATE INDEX IF NOT EXISTS tasks_board_idx ON tasks(board, day);
`

// progressSchemaSQL adds the completion percentage every task carries.
const progressSchemaSQL = `
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS progress INTEGER NOT NULL DEFAULT 0;
UPDATE tasks SET progress = 100 WHERE done = true AND progress = 0;
`

// saveGuardSchemaSQL makes a save safe to repeat and impossible to overwrite by
// accident: rev counts the writes to a row, and op_id marks the save attempt
// that created it so a retried request returns the first row instead of adding
// a second one.
// caseStagesSchemaSQL adds the three papers a reconciliation file carries.
// forms80SchemaSQL adds the client's three numbers to every task row; only
// نماذج 8 fills them, the other boards leave them empty.
const forms80SchemaSQL = `
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS tx_no TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS national_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS phone TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS inquiry TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS place TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS office_done BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS council_done BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS service_no TEXT NOT NULL DEFAULT '';
UPDATE tasks SET office_done = TRUE WHERE place <> '' AND office_done = FALSE;
UPDATE tasks SET council_done = TRUE WHERE place = 'council' AND council_done = FALSE;
`

const caseStagesSchemaSQL = `
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS stage_plant BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS stage_council BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS stage_track BOOLEAN NOT NULL DEFAULT FALSE;
`

const saveGuardSchemaSQL = `
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS rev INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN IF NOT EXISTS op_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS tasks_op_id_idx ON tasks(op_id) WHERE op_id IS NOT NULL;
ALTER TABLE task_notes ADD COLUMN IF NOT EXISTS op_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS task_notes_op_id_idx ON task_notes(op_id) WHERE op_id IS NOT NULL;
`

func newPGStore(dsn string) (*pgStore, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(schemaSQL + attendanceSchemaSQL + trackingSchemaSQL + notesSchemaSQL + boardSchemaSQL + progressSchemaSQL + saveGuardSchemaSQL + caseStagesSchemaSQL + forms80SchemaSQL + inquiriesSchemaSQL); err != nil {
		db.Close()
		return nil, err
	}
	return &pgStore{db: db}, nil
}

func (s *pgStore) Kind() string { return "postgres" }
func (s *pgStore) Close() error { return s.db.Close() }

func (s *pgStore) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

func (s *pgStore) CreateUser(u User, passHash string) error {
	_, err := s.db.Exec(`INSERT INTO users (id,name,email,pass_hash,role,active,created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		u.ID, u.Name, u.Email, passHash, u.Role, u.Active, u.CreatedAt)
	if err != nil && isUniqueViolation(err) {
		return errEmailUse
	}
	return err
}

func (s *pgStore) UserByEmail(email string) (User, string, error) {
	var u User
	var hash string
	err := s.db.QueryRow(`SELECT id,name,email,role,active,created_at,pass_hash FROM users WHERE email=$1`, email).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Active, &u.CreatedAt, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", errNotFound
	}
	return u, hash, err
}

func (s *pgStore) UserByID(id string) (User, error) {
	var u User
	err := s.db.QueryRow(`SELECT id,name,email,role,active,created_at FROM users WHERE id=$1`, id).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Active, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errNotFound
	}
	return u, err
}

func (s *pgStore) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT id,name,email,role,active,created_at FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Active, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *pgStore) SetPassword(id, passHash string) error {
	res, err := s.db.Exec(`UPDATE users SET pass_hash=$2 WHERE id=$1`, id, passHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *pgStore) SetActive(id string, active bool) error {
	res, err := s.db.Exec(`UPDATE users SET active=$2 WHERE id=$1`, id, active)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *pgStore) CreateSession(sess Session) error {
	_, err := s.db.Exec(`INSERT INTO sessions (token_hash,user_id,expires_at) VALUES ($1,$2,$3)`,
		sess.TokenHash, sess.UserID, sess.ExpiresAt)
	return err
}

func (s *pgStore) SessionUser(hash string, now time.Time) (User, error) {
	var u User
	err := s.db.QueryRow(`SELECT u.id,u.name,u.email,u.role,u.active,u.created_at
		FROM sessions s JOIN users u ON u.id=s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > $2 AND u.active`, hash, now).
		Scan(&u.ID, &u.Name, &u.Email, &u.Role, &u.Active, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, errNotFound
	}
	return u, err
}

func (s *pgStore) DeleteSession(hash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash=$1`, hash)
	return err
}

func (s *pgStore) PruneSessions(now time.Time) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at < $1`, now)
	return err
}

const taskColumns = `id,assignee_id,assignee,title,details,
	to_char(start_date,'YYYY-MM-DD'),to_char(end_date,'YYYY-MM-DD'),
	to_char(day,'YYYY-MM-DD'),to_char(current_day,'YYYY-MM-DD'),COALESCE(to_char(done_day,'YYYY-MM-DD'),''),
	done,created_at,updated_at,created_by,board,progress,rev,stage_plant,stage_council,stage_track,
	tx_no,national_id,phone,inquiry,office_done,council_done,service_no`

func scanTask(sc interface{ Scan(...any) error }) (Task, error) {
	var t Task
	err := sc.Scan(&t.ID, &t.AssigneeID, &t.Assignee, &t.Title, &t.Details,
		&t.Start, &t.End, &t.Day, &t.CurrentDay, &t.DoneAt,
		&t.Done, &t.CreatedAt, &t.UpdatedAt, &t.CreatedBy, &t.Board, &t.Progress, &t.Rev,
		&t.Plant, &t.Council, &t.Track,
		&t.TxNo, &t.NationalID, &t.Phone, &t.Inquiry, &t.OfficeDone, &t.CouncilDone, &t.ServiceNo)
	return t, err
}

func (s *pgStore) ListTasks() ([]Task, error) {
	rows, err := s.db.Query(`SELECT ` + taskColumns + ` FROM tasks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *pgStore) CreateTask(t Task) (Task, error) {
	// A retried save carries the same op_id: give back the row the first attempt
	// created instead of adding a twin.
	if t.OpID != "" {
		if existing, err := s.taskByOpID(t.OpID); err == nil {
			return existing, nil
		}
	}
	row := s.db.QueryRow(`INSERT INTO tasks (id,assignee_id,assignee,title,details,start_date,end_date,day,current_day,done,created_at,updated_at,created_by,board,progress,op_id,tx_no,national_id,phone,inquiry,office_done,council_done,service_no)
		VALUES ($1,$2,$3,$4,$5,$6::date,$7::date,$8::date,$9::date,$10,$11,$12,$13,$14,$15,NULLIF($16,''),$17,$18,$19,$20,$21,$22,$23)
		RETURNING `+taskColumns,
		t.ID, t.AssigneeID, t.Assignee, t.Title, t.Details, t.Start, t.End,
		t.Day, t.CurrentDay, t.Done, t.CreatedAt, t.UpdatedAt, t.CreatedBy, t.Board, t.Progress, t.OpID,
		t.TxNo, t.NationalID, t.Phone, t.Inquiry, t.OfficeDone, t.CouncilDone, t.ServiceNo)
	saved, err := scanTask(row)
	if err != nil && t.OpID != "" && isUniqueViolation(err) {
		// two retries of the same attempt arrived together: the other one won
		return s.taskByOpID(t.OpID)
	}
	return saved, err
}

func (s *pgStore) taskByOpID(opID string) (Task, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE op_id=$1`, opID))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errNotFound
	}
	return t, err
}

func (s *pgStore) UpdateTask(in Task, expectRev int) (Task, error) {
	row := s.db.QueryRow(`UPDATE tasks SET assignee_id=$2, assignee=$3, title=$4, details=$5,
		start_date=$6::date, end_date=$7::date, updated_at=$8, progress=$9, rev=rev+1,
		tx_no=$11, national_id=$12, phone=$13, inquiry=$14, office_done=$15, council_done=$16, service_no=$17
		WHERE id=$1 AND ($10 < 0 OR rev=$10) RETURNING `+taskColumns,
		in.ID, in.AssigneeID, in.Assignee, in.Title, in.Details, in.Start, in.End, in.UpdatedAt, in.Progress, expectRev,
		in.TxNo, in.NationalID, in.Phone, in.Inquiry, in.OfficeDone, in.CouncilDone, in.ServiceNo)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, s.staleOrMissing(in.ID)
	}
	return t, err
}

// staleOrMissing says whether a guarded update found nothing because the row is
// gone or because someone else saved a newer copy first.
func (s *pgStore) staleOrMissing(id string) error {
	if _, err := s.taskByID(id); err == nil {
		return errConflict
	}
	return errNotFound
}

func (s *pgStore) taskByID(id string) (Task, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT `+taskColumns+` FROM tasks WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errNotFound
	}
	return t, err
}

func (s *pgStore) SetDone(id string, done bool, day string) (Task, error) {
	row := s.db.QueryRow(`UPDATE tasks SET done=$2,
		progress = CASE WHEN $2::boolean THEN 100 ELSE LEAST(progress, 90) END,
		done_day = CASE WHEN $2::boolean THEN $3::date ELSE NULL END,
		current_day = GREATEST(COALESCE(current_day, day), $3::date),
		updated_at=now(), rev=rev+1
		WHERE id=$1 RETURNING `+taskColumns, id, done, day)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errNotFound
	}
	return t, err
}

// SetProgress moves a task along the ten-point scale. The percentage owns the
// done flag: 100 finishes the task, anything below it opens it again.
func (s *pgStore) SetProgress(id string, progress int, day string) (Task, error) {
	row := s.db.QueryRow(`UPDATE tasks SET progress=$2,
		done = ($2 >= 100),
		done_day = CASE WHEN $2 >= 100 THEN $3::date ELSE NULL END,
		current_day = GREATEST(COALESCE(current_day, day), $3::date),
		updated_at=now(), rev=rev+1
		WHERE id=$1 RETURNING `+taskColumns, id, progress, day)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errNotFound
	}
	return t, err
}

// SetProgressFrom only moves the percentage when the row still holds the value
// the page was showing; from < 0 means no guard.
func (s *pgStore) SetProgressFrom(id string, from, progress int, day string) (Task, error) {
	row := s.db.QueryRow(`UPDATE tasks SET progress=$2,
		done = ($2 >= 100),
		done_day = CASE WHEN $2 >= 100 THEN $3::date ELSE NULL END,
		current_day = GREATEST(COALESCE(current_day, day), $3::date),
		updated_at=now(), rev=rev+1
		WHERE id=$1 AND ($4 < 0 OR progress=$4) RETURNING `+taskColumns, id, progress, day, from)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, s.staleOrMissing(id)
	}
	return t, err
}

// SetTaskStage flips one of the three paper toggles: الزراعة، إفادة مجلس قروي،
// التتبع الزمني. It only touches that one column.
func (s *pgStore) SetTaskStage(id, stage string, done bool) (Task, error) {
	col := map[string]string{"plant": "stage_plant", "council": "stage_council", "track": "stage_track"}[stage]
	if col == "" {
		return Task{}, errNotFound
	}
	row := s.db.QueryRow(`UPDATE tasks SET `+col+`=$2, updated_at=now(), rev=rev+1
		WHERE id=$1 RETURNING `+taskColumns, id, done)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errNotFound
	}
	return t, err
}

// ExtendEnd pushes the deadline one day further, guarded by the deadline the
// page was showing, so a stale card cannot shift it twice.
func (s *pgStore) ExtendEnd(id, fromEnd, day string) (Task, error) {
	row := s.db.QueryRow(`UPDATE tasks SET end_date = end_date + 1,
		current_day = GREATEST(COALESCE(current_day, day), $3::date),
		updated_at=now(), rev=rev+1
		WHERE id=$1 AND ($2 = '' OR to_char(end_date,'YYYY-MM-DD')=$2) RETURNING `+taskColumns, id, fromEnd, day)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, s.staleOrMissing(id)
	}
	return t, err
}

func (s *pgStore) CarryOver(today string) (int, error) {
	res, err := s.db.Exec(`UPDATE tasks SET current_day=$1::date, updated_at=now()
		WHERE done = false AND current_day < $1::date
		  AND board NOT IN ($2,$3,$4,$5)`,
		today, BoardNileForms80, BoardNileImportant, BoardNileReady, BoardNileApproved)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *pgStore) SetStep(id, step string, on bool) (Task, error) {
	col := "office_done"
	if step == "council" {
		col = "council_done"
	}
	row := s.db.QueryRow(`UPDATE tasks SET `+col+`=$2, updated_at=now() WHERE id=$1 RETURNING `+taskColumns, id, on)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, errNotFound
	}
	return t, err
}

func (s *pgStore) DeleteTask(id string) error {
	res, err := s.db.Exec(`DELETE FROM tasks WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	type sqlStater interface{ SQLState() string }
	var se sqlStater
	if errors.As(err, &se) {
		return se.SQLState() == "23505"
	}
	return false
}
