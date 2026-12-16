package main

// نتيجة الاستعلام on a نماذج 8 file is a history, not one field: every time he
// runs the inquiry again he adds an entry, and the earlier ones stay with the
// day they were recorded. An entry can be corrected or removed on its own.

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type Inquiry struct {
	ID     string `json:"id"`
	TaskID string `json:"taskId"`
	Text   string `json:"text"`
	Day    string `json:"day"`
	Author string `json:"author"`
	// Source says where the text came from: typed by hand, or fetched from the
	// local-government portal by the استعلام button.
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// OpID marks one save attempt, so a retry after a dropped connection
	// writes the entry once.
	OpID string `json:"-"`
}

const maxInquiryLen = 2000

const inquiriesSchemaSQL = `
CREATE TABLE IF NOT EXISTS task_inquiries (
  id         TEXT PRIMARY KEY,
  task_id    TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  text       TEXT NOT NULL,
  day        DATE NOT NULL,
  author     TEXT NOT NULL,
  source     TEXT NOT NULL DEFAULT 'manual',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  op_id      TEXT
);
-- a table created before هذه الأعمدة existed must be brought up to date, not
-- left half-migrated: CREATE TABLE IF NOT EXISTS does nothing to an old table
ALTER TABLE task_inquiries ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE task_inquiries ADD COLUMN IF NOT EXISTS op_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS task_inquiries_op_idx ON task_inquiries(op_id) WHERE op_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS task_inquiries_task_idx ON task_inquiries(task_id);
`

const inquiryColumns = `id,task_id,text,to_char(day,'YYYY-MM-DD'),author,COALESCE(source,'manual'),created_at,updated_at`

func scanInquiry(sc interface{ Scan(...any) error }) (Inquiry, error) {
	var i Inquiry
	err := sc.Scan(&i.ID, &i.TaskID, &i.Text, &i.Day, &i.Author, &i.Source, &i.CreatedAt, &i.UpdatedAt)
	return i, err
}

func sourceOrManual(s string) string {
	if s == "" {
		return "manual"
	}
	return s
}

/* ------------------------------ postgres ------------------------------ */

func (s *pgStore) ListInquiries() ([]Inquiry, error) {
	rows, err := s.db.Query(`SELECT ` + inquiryColumns + ` FROM task_inquiries ORDER BY day, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Inquiry{}
	for rows.Next() {
		i, err := scanInquiry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *pgStore) CreateInquiry(i Inquiry) (Inquiry, error) {
	if i.OpID != "" {
		if existing, err := scanInquiry(s.db.QueryRow(`SELECT `+inquiryColumns+` FROM task_inquiries WHERE op_id=$1`, i.OpID)); err == nil {
			return existing, nil
		}
	}
	row := s.db.QueryRow(`INSERT INTO task_inquiries (id,task_id,text,day,author,source,created_at,updated_at,op_id)
		VALUES ($1,$2,$3,$4::date,$5,$6,$7,$7,NULLIF($8,'')) RETURNING `+inquiryColumns,
		i.ID, i.TaskID, i.Text, i.Day, i.Author, sourceOrManual(i.Source), i.CreatedAt, i.OpID)
	saved, err := scanInquiry(row)
	if err != nil && i.OpID != "" && isUniqueViolation(err) {
		return scanInquiry(s.db.QueryRow(`SELECT `+inquiryColumns+` FROM task_inquiries WHERE op_id=$1`, i.OpID))
	}
	return saved, err
}

func (s *pgStore) InquiryByID(id string) (Inquiry, error) {
	i, err := scanInquiry(s.db.QueryRow(`SELECT `+inquiryColumns+` FROM task_inquiries WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Inquiry{}, errNotFound
	}
	return i, err
}

func (s *pgStore) UpdateInquiryText(id, text string, at time.Time) (Inquiry, error) {
	row := s.db.QueryRow(`UPDATE task_inquiries SET text=$2, updated_at=$3 WHERE id=$1 RETURNING `+inquiryColumns, id, text, at)
	i, err := scanInquiry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Inquiry{}, errNotFound
	}
	return i, err
}

func (s *pgStore) DeleteInquiry(id string) error {
	res, err := s.db.Exec(`DELETE FROM task_inquiries WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

/* ------------------------------ json file ------------------------------ */

func (s *fileStore) ListInquiries() ([]Inquiry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Inquiry{}
	out = append(out, s.data.Inquiries...)
	return out, nil
}

func (s *fileStore) CreateInquiry(i Inquiry) (Inquiry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i.OpID != "" {
		for _, x := range s.data.Inquiries {
			if x.OpID == i.OpID {
				return x, nil
			}
		}
	}
	i.Source = sourceOrManual(i.Source)
	s.data.Inquiries = append(s.data.Inquiries, i)
	return i, s.saveLocked()
}

func (s *fileStore) InquiryByID(id string) (Inquiry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Inquiries {
		if x.ID == id {
			return x, nil
		}
	}
	return Inquiry{}, errNotFound
}

func (s *fileStore) UpdateInquiryText(id, text string, at time.Time) (Inquiry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.data.Inquiries {
		if s.data.Inquiries[k].ID == id {
			s.data.Inquiries[k].Text = text
			s.data.Inquiries[k].UpdatedAt = at
			return s.data.Inquiries[k], s.saveLocked()
		}
	}
	return Inquiry{}, errNotFound
}

func (s *fileStore) DeleteInquiry(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.data.Inquiries {
		if s.data.Inquiries[k].ID == id {
			s.data.Inquiries = append(s.data.Inquiries[:k], s.data.Inquiries[k+1:]...)
			return s.saveLocked()
		}
	}
	return errNotFound
}

/* ------------------------------ handlers ------------------------------ */

// an inquiry entry belongs to the manager and to the person the file is
// assigned to, the same rule the notes follow
func (a *app) canTouchInquiry(u User, t *Task) bool {
	return u.Role == RoleManager || t.AssigneeID == u.ID
}

func (a *app) handleInquiryCreate(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	t, err := a.findTask(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "النموذج غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if taskBoard(*t) != BoardNileForms80 {
		fail(w, http.StatusBadRequest, "نتيجة الاستعلام خاصة بنماذج 8")
		return
	}
	if !a.canTouchInquiry(me, t) {
		fail(w, http.StatusForbidden, "هذا النموذج ليس مسندًا إليك")
		return
	}
	var in struct {
		Text string `json:"text"`
		OpID string `json:"opId"`
	}
	if !decode(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, "اكتب نتيجة الاستعلام أولًا")
		return
	}
	if utf8.RuneCountInString(text) > maxInquiryLen {
		fail(w, http.StatusBadRequest, "نتيجة الاستعلام أطول من المسموح، اختصرها قليلًا")
		return
	}
	now := time.Now()
	saved, err := a.store.CreateInquiry(Inquiry{
		ID: newID(), TaskID: t.ID, Text: text, Day: a.today(),
		Author: me.Name, Source: "manual", CreatedAt: now, UpdatedAt: now, OpID: in.OpID,
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ نتيجة الاستعلام")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleInquiryUpdate(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	cur, err := a.store.InquiryByID(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "نتيجة الاستعلام غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	t, err := a.findTask(cur.TaskID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if !a.canTouchInquiry(me, t) {
		fail(w, http.StatusForbidden, "لا يمكنك تعديل نتيجة استعلام على نموذج ليس مسندًا إليك")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, "اكتب نتيجة الاستعلام أولًا")
		return
	}
	if utf8.RuneCountInString(text) > maxInquiryLen {
		fail(w, http.StatusBadRequest, "نتيجة الاستعلام أطول من المسموح، اختصرها قليلًا")
		return
	}
	saved, err := a.store.UpdateInquiryText(cur.ID, text, time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ التعديل")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleInquiryDelete(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	cur, err := a.store.InquiryByID(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "نتيجة الاستعلام غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	t, err := a.findTask(cur.TaskID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if !a.canTouchInquiry(me, t) {
		fail(w, http.StatusForbidden, "لا يمكنك حذف نتيجة استعلام على نموذج ليس مسندًا إليك")
		return
	}
	if err := a.store.DeleteInquiry(cur.ID); err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حذف نتيجة الاستعلام")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}
