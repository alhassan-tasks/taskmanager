package main

// ملاحظات المهام: every task can carry a running list of notes/comments.
// The manager writes on any task; an employee writes on the task assigned to
// him. Each note keeps its author and the moment it was written, so the board
// shows who said what and when.

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type Note struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"taskId"`
	UserID    string    `json:"userId"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	// OpID marks the save attempt: a retry after a dropped connection sends the
	// same one, so the note is written once.
	OpID string `json:"-"`
}

const maxNoteLen = 2000

const notesSchemaSQL = `
CREATE TABLE IF NOT EXISTS task_notes (
  id         TEXT PRIMARY KEY,
  task_id    TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  user_id    TEXT NOT NULL,
  author     TEXT NOT NULL,
  body       TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS task_notes_task_idx ON task_notes(task_id);
`

const noteColumns = `id,task_id,user_id,author,body,created_at`

func scanNote(sc interface{ Scan(...any) error }) (Note, error) {
	var n Note
	err := sc.Scan(&n.ID, &n.TaskID, &n.UserID, &n.Author, &n.Body, &n.CreatedAt)
	return n, err
}

/* ------------------------------ postgres ------------------------------ */

func (s *pgStore) ListNotes(taskID string) ([]Note, error) {
	rows, err := s.db.Query(`SELECT `+noteColumns+` FROM task_notes WHERE task_id=$1 ORDER BY created_at`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *pgStore) CreateNote(n Note) (Note, error) {
	if n.OpID != "" {
		if existing, err := scanNote(s.db.QueryRow(`SELECT `+noteColumns+` FROM task_notes WHERE op_id=$1`, n.OpID)); err == nil {
			return existing, nil
		}
	}
	row := s.db.QueryRow(`INSERT INTO task_notes (id,task_id,user_id,author,body,created_at,op_id)
		VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,'')) RETURNING `+noteColumns,
		n.ID, n.TaskID, n.UserID, n.Author, n.Body, n.CreatedAt, n.OpID)
	saved, err := scanNote(row)
	if err != nil && n.OpID != "" && isUniqueViolation(err) {
		return scanNote(s.db.QueryRow(`SELECT `+noteColumns+` FROM task_notes WHERE op_id=$1`, n.OpID))
	}
	return saved, err
}

func (s *pgStore) NoteByID(id string) (Note, error) {
	n, err := scanNote(s.db.QueryRow(`SELECT `+noteColumns+` FROM task_notes WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, errNotFound
	}
	return n, err
}

func (s *pgStore) DeleteNote(id string) error {
	res, err := s.db.Exec(`DELETE FROM task_notes WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *pgStore) NotesCount() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT task_id, count(*) FROM task_notes GROUP BY task_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

/* ------------------------------ json file ------------------------------ */

func (s *fileStore) ListNotes(taskID string) ([]Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Note{}
	for _, n := range s.data.Notes {
		if n.TaskID == taskID {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *fileStore) CreateNote(n Note) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n.OpID != "" {
		for _, x := range s.data.Notes {
			if x.OpID == n.OpID {
				return x, nil
			}
		}
	}
	s.data.Notes = append(s.data.Notes, n)
	return n, s.saveLocked()
}

func (s *fileStore) NoteByID(id string) (Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.data.Notes {
		if n.ID == id {
			return n, nil
		}
	}
	return Note{}, errNotFound
}

func (s *fileStore) DeleteNote(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Notes {
		if s.data.Notes[i].ID == id {
			s.data.Notes = append(s.data.Notes[:i], s.data.Notes[i+1:]...)
			return s.saveLocked()
		}
	}
	return errNotFound
}

func (s *fileStore) NotesCount() (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for _, n := range s.data.Notes {
		out[n.TaskID]++
	}
	return out, nil
}

/* ------------------------------ handlers ------------------------------ */

// findTask looks one task up by id, for the note handlers.
func (a *app) findTask(id string) (*Task, error) {
	tasks, err := a.store.ListTasks()
	if err != nil {
		return nil, err
	}
	for i := range tasks {
		if tasks[i].ID == id {
			return &tasks[i], nil
		}
	}
	return nil, errNotFound
}

func (a *app) canWriteNotes(u User, t *Task) bool {
	return u.Role == RoleManager || t.AssigneeID == u.ID
}

func (a *app) handleNotesList(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	t, err := a.findTask(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if !a.canWriteNotes(me, t) {
		fail(w, http.StatusForbidden, "لا يمكنك عرض ملاحظات مهمة ليست مسندة إليك")
		return
	}
	notes, err := a.store.ListNotes(t.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task":     map[string]any{"id": t.ID, "title": t.Title, "assignee": t.Assignee},
		"notes":    notes,
		"canWrite": a.canWriteNotes(me, t),
	})
}

func (a *app) handleNoteCreate(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	t, err := a.findTask(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if !a.canWriteNotes(me, t) {
		fail(w, http.StatusForbidden, "هذه المهمة ليست مسندة إليك")
		return
	}
	var in struct {
		Body string `json:"body"`
		OpID string `json:"opId"`
	}
	if !decode(w, r, &in) {
		return
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		fail(w, http.StatusBadRequest, "اكتب نص الملاحظة أولًا")
		return
	}
	if utf8.RuneCountInString(body) > maxNoteLen {
		fail(w, http.StatusBadRequest, "الملاحظة أطول من المسموح، اختصرها قليلًا")
		return
	}
	saved, err := a.store.CreateNote(Note{
		ID: newID(), TaskID: t.ID, UserID: me.ID, Author: me.Name,
		Body: body, CreatedAt: time.Now(), OpID: in.OpID,
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ الملاحظة")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleNoteDelete(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	n, err := a.store.NoteByID(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "الملاحظة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if me.Role != RoleManager && n.UserID != me.ID {
		fail(w, http.StatusForbidden, "لا يمكنك حذف ملاحظة كتبها غيرك")
		return
	}
	if err := a.store.DeleteNote(n.ID); err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حذف الملاحظة")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
