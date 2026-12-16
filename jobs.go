package main

// استعلام on a نماذج 8 record needs lgs.gov.eg, and that site answers only from
// inside Egypt. The server cannot reach it, so the server keeps a small queue:
// the manager presses «استعلام» on a card, a job lands here as pending, and the
// helper program on his office PC picks it up, asks the portal from his own
// machine, and posts the answer back. The card shows the answer like any other
// نتيجة استعلام entry, dated the day it arrived.

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
	"time"
)

const (
	jobPending = "pending"
	jobRunning = "running"
	jobDone    = "done"
	jobFailed  = "failed"
	// a job nobody finished is dropped after this long, so a card cannot wait
	// forever on a helper that is switched off
	jobTTL = 6 * time.Hour
	// a helper that took a job and then died leaves it running; after this long
	// another poll may take it again
	jobRunningTimeout = 4 * time.Minute
)

var errNoJob = errors.New("لا يوجد طلب استعلام بهذا الرقم")

type Job struct {
	ID     string `json:"id"`
	TaskID string `json:"taskId"`
	// what the office program needs and nothing else: the two numbers the portal
	// asks for. The client's name never leaves the record.
	TxNo       string `json:"txNo"`
	ServiceNo  string `json:"serviceNo"`
	NationalID string `json:"nationalId"`
	// UsedService is what the office program actually sent as رقم الخدمة, so a
	// wrong match shows on the card instead of passing silently.
	UsedService string `json:"usedService"`
	Status     string    `json:"status"`
	Result     string    `json:"result"`
	Error      string    `json:"error"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (j Job) Waiting() bool { return j.Status == jobPending || j.Status == jobRunning }

// JobStore is kept apart from Store: the queue is small, it has its own
// lifetime, and nothing else in the app needs to know about it.
type JobStore interface {
	CreateJob(j Job) (Job, error)
	JobByID(id string) (Job, error)
	PendingJobs(now time.Time, limit int) ([]Job, error)
	ClaimJob(id string, now time.Time) (Job, error)
	FinishJob(id, status, result, errText, used string, now time.Time) (Job, error)
	LatestByTask() (map[string]Job, error)
	ExpireStale(now time.Time) (int, error)
	GetToken() (string, error)
	SetToken(token string) error
}

func newJobToken() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return newID() + newID()
	}
	return hex.EncodeToString(b)
}

func newJob(t Task) Job {
	now := time.Now().UTC()
	return Job{
		ID:         newID(),
		TaskID:     t.ID,
		TxNo:       t.TxNo,
		ServiceNo:  t.ServiceNo,
		NationalID: t.NationalID,
		Status:     jobPending,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

/* ---------- Postgres ---------- */

const jobsSchemaSQL = `
CREATE TABLE IF NOT EXISTS inquiry_jobs (
  id          TEXT PRIMARY KEY,
  task_id     TEXT NOT NULL,
  tx_no       TEXT NOT NULL DEFAULT '',
  service_no  TEXT NOT NULL DEFAULT '',
  national_id TEXT NOT NULL DEFAULT '',
  used_service TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL DEFAULT 'pending',
  result      TEXT NOT NULL DEFAULT '',
  err_text    TEXT NOT NULL DEFAULT '',
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
ALTER TABLE inquiry_jobs ADD COLUMN IF NOT EXISTS service_no TEXT NOT NULL DEFAULT '';
ALTER TABLE inquiry_jobs ADD COLUMN IF NOT EXISTS used_service TEXT NOT NULL DEFAULT '';
ALTER TABLE inquiry_jobs ADD COLUMN IF NOT EXISTS result TEXT NOT NULL DEFAULT '';
ALTER TABLE inquiry_jobs ADD COLUMN IF NOT EXISTS err_text TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS inquiry_jobs_status_idx ON inquiry_jobs(status, created_at);
CREATE INDEX IF NOT EXISTS inquiry_jobs_task_idx ON inquiry_jobs(task_id);
CREATE TABLE IF NOT EXISTS helper_settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL DEFAULT ''
);
`

type pgJobs struct{ db *sql.DB }

const jobColumns = `id,task_id,tx_no,service_no,national_id,used_service,status,result,err_text,created_at,updated_at`

func scanJob(sc interface{ Scan(...any) error }) (Job, error) {
	var j Job
	err := sc.Scan(&j.ID, &j.TaskID, &j.TxNo, &j.ServiceNo, &j.NationalID, &j.UsedService, &j.Status, &j.Result, &j.Error, &j.CreatedAt, &j.UpdatedAt)
	return j, err
}

func (p *pgJobs) CreateJob(j Job) (Job, error) {
	_, err := p.db.Exec(`INSERT INTO inquiry_jobs (`+jobColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		j.ID, j.TaskID, j.TxNo, j.ServiceNo, j.NationalID, j.UsedService, j.Status, j.Result, j.Error, j.CreatedAt, j.UpdatedAt)
	return j, err
}

func (p *pgJobs) JobByID(id string) (Job, error) {
	row := p.db.QueryRow(`SELECT `+jobColumns+` FROM inquiry_jobs WHERE id=$1`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, errNoJob
	}
	return j, err
}

func (p *pgJobs) PendingJobs(now time.Time, limit int) ([]Job, error) {
	rows, err := p.db.Query(`SELECT `+jobColumns+` FROM inquiry_jobs
		WHERE status='pending' OR (status='running' AND updated_at < $1)
		ORDER BY created_at ASC LIMIT $2`, now.Add(-jobRunningTimeout), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (p *pgJobs) ClaimJob(id string, now time.Time) (Job, error) {
	row := p.db.QueryRow(`UPDATE inquiry_jobs SET status='running', updated_at=$2 WHERE id=$1 RETURNING `+jobColumns, id, now)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, errNoJob
	}
	return j, err
}

func (p *pgJobs) FinishJob(id, status, result, errText, used string, now time.Time) (Job, error) {
	// the numbers are only needed while the job waits: once it is finished the
	// row keeps the outcome and the reason, not the national ID
	row := p.db.QueryRow(`UPDATE inquiry_jobs SET status=$2, result='', err_text=$3, used_service=$4, updated_at=$5,
		national_id='', tx_no='', service_no='' WHERE id=$1 RETURNING `+jobColumns,
		id, status, errText, used, now)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, errNoJob
	}
	return j, err
}

func (p *pgJobs) LatestByTask() (map[string]Job, error) {
	rows, err := p.db.Query(`SELECT DISTINCT ON (task_id) ` + jobColumns + ` FROM inquiry_jobs ORDER BY task_id, created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out[j.TaskID] = j
	}
	return out, rows.Err()
}

func (p *pgJobs) ExpireStale(now time.Time) (int, error) {
	res, err := p.db.Exec(`UPDATE inquiry_jobs SET status='failed', err_text='انتهت مدة الانتظار', updated_at=$2,
		national_id='', tx_no='', service_no=''
		WHERE status IN ('pending','running') AND created_at < $1`, now.Add(-jobTTL), now)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (p *pgJobs) GetToken() (string, error) {
	var v string
	err := p.db.QueryRow(`SELECT value FROM helper_settings WHERE key='helper_token'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (p *pgJobs) SetToken(token string) error {
	_, err := p.db.Exec(`INSERT INTO helper_settings (key,value) VALUES ('helper_token',$1)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, token)
	return err
}

/* ---------- local JSON file ---------- */

type jobFileData struct {
	Jobs  []Job  `json:"jobs"`
	Token string `json:"token"`
}

type fileJobs struct {
	mu   sync.Mutex
	path string
	data jobFileData
}

func newFileJobs(path string) (*fileJobs, error) {
	f := &fileJobs{path: path}
	raw, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(raw, &f.data)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return f, nil
}

func (f *fileJobs) save() error {
	raw, err := json.MarshalIndent(f.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(f.path, raw, 0o644)
}

func (f *fileJobs) find(id string) int {
	for i := range f.data.Jobs {
		if f.data.Jobs[i].ID == id {
			return i
		}
	}
	return -1
}

func (f *fileJobs) CreateJob(j Job) (Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data.Jobs = append(f.data.Jobs, j)
	return j, f.save()
}

func (f *fileJobs) JobByID(id string) (Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := f.find(id); i >= 0 {
		return f.data.Jobs[i], nil
	}
	return Job{}, errNoJob
}

func (f *fileJobs) PendingJobs(now time.Time, limit int) ([]Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []Job{}
	for _, j := range f.data.Jobs {
		ready := j.Status == jobPending || (j.Status == jobRunning && j.UpdatedAt.Before(now.Add(-jobRunningTimeout)))
		if ready {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].CreatedAt.Before(out[b].CreatedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fileJobs) ClaimJob(id string, now time.Time) (Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(id)
	if i < 0 {
		return Job{}, errNoJob
	}
	f.data.Jobs[i].Status = jobRunning
	f.data.Jobs[i].UpdatedAt = now
	return f.data.Jobs[i], f.save()
}

func (f *fileJobs) FinishJob(id, status, result, errText, used string, now time.Time) (Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(id)
	if i < 0 {
		return Job{}, errNoJob
	}
	f.data.Jobs[i].Status = status
	f.data.Jobs[i].Result = ""
	f.data.Jobs[i].Error = errText
	f.data.Jobs[i].UsedService = used
	f.data.Jobs[i].NationalID = ""
	f.data.Jobs[i].TxNo = ""
	f.data.Jobs[i].ServiceNo = ""
	f.data.Jobs[i].UpdatedAt = now
	return f.data.Jobs[i], f.save()
}

func (f *fileJobs) LatestByTask() (map[string]Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]Job{}
	for _, j := range f.data.Jobs {
		if cur, ok := out[j.TaskID]; !ok || j.CreatedAt.After(cur.CreatedAt) {
			out[j.TaskID] = j
		}
	}
	return out, nil
}

func (f *fileJobs) ExpireStale(now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for i := range f.data.Jobs {
		j := &f.data.Jobs[i]
		if j.Waiting() && j.CreatedAt.Before(now.Add(-jobTTL)) {
			j.Status = jobFailed
			j.Error = "انتهت مدة الانتظار"
			j.NationalID = ""
			j.TxNo = ""
			j.ServiceNo = ""
			j.UpdatedAt = now
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, f.save()
}

func (f *fileJobs) GetToken() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data.Token, nil
}

func (f *fileJobs) SetToken(token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data.Token = token
	return f.save()
}
