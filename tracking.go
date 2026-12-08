package main

// التتبع الزمني: one item per tracking certificate owner, with the three
// stages (توريد، معاينة، تسلم). Each stage is a toggle the manager flips:
// done shows green, not done shows red (the default).

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

type Tracking struct {
	ID         string    `json:"id"`
	AssigneeID string    `json:"assigneeId"`
	Assignee   string    `json:"assignee"`
	Name       string    `json:"name"` // certificate owner
	Supply     bool      `json:"supply"`
	Inspect    bool      `json:"inspect"`
	Receive    bool      `json:"receive"`
	Day        string    `json:"day"` // creation date, set automatically
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	CreatedBy  string    `json:"createdBy"`
}

/* ------------------------------ handlers ------------------------------ */

func (a *app) handleTrackingList(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	items, err := a.store.ListTracking()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if items == nil {
		items = []Tracking{}
	}
	users, err := a.store.ListUsers()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	isManager := me.Role == RoleManager
	people := make([]map[string]any, 0, len(users))
	for _, u := range users {
		people = append(people, publicUser(u, isManager))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"me": publicUser(me, true), "users": people, "items": items,
		"today": a.today(), "isManager": isManager,
	})
}

func (a *app) handleTrackingCreate(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	var in Tracking
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "اسم صاحب شهادة التتبع مطلوب")
		return
	}
	if in.AssigneeID == "" {
		fail(w, http.StatusBadRequest, "اختر الموظف المسؤول")
		return
	}
	assignee, err := a.store.UserByID(in.AssigneeID)
	if err != nil {
		fail(w, http.StatusBadRequest, "هذا الموظف غير موجود")
		return
	}
	now := time.Now()
	t := Tracking{
		ID: newID(), AssigneeID: assignee.ID, Assignee: assignee.Name, Name: in.Name,
		Day: a.today(), CreatedAt: now, UpdatedAt: now, CreatedBy: me.ID,
	}
	saved, err := a.store.CreateTracking(t)
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ البند")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleTrackingUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	var in Tracking
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "اسم صاحب شهادة التتبع مطلوب")
		return
	}
	assignee, err := a.store.UserByID(in.AssigneeID)
	if err != nil {
		fail(w, http.StatusBadRequest, "هذا الموظف غير موجود")
		return
	}
	saved, err := a.store.UpdateTracking(r.PathValue("id"), assignee.ID, assignee.Name, in.Name)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "البند غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ التعديل")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleTrackingStage(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	var in struct {
		Stage string `json:"stage"`
		Done  bool   `json:"done"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Stage != "supply" && in.Stage != "inspect" && in.Stage != "receive" {
		fail(w, http.StatusBadRequest, "مرحلة غير معروفة")
		return
	}
	saved, err := a.store.SetTrackingStage(r.PathValue("id"), in.Stage, in.Done)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "البند غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحفظ")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleTrackingDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	err := a.store.DeleteTracking(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "البند غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحذف")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

/* ------------------------------ postgres ------------------------------ */

const trackingSchemaSQL = `
CREATE TABLE IF NOT EXISTS tracking (
  id          TEXT PRIMARY KEY,
  assignee_id TEXT NOT NULL,
  assignee    TEXT NOT NULL,
  name        TEXT NOT NULL,
  supply      BOOLEAN NOT NULL DEFAULT FALSE,
  inspect     BOOLEAN NOT NULL DEFAULT FALSE,
  receive     BOOLEAN NOT NULL DEFAULT FALSE,
  day         DATE NOT NULL,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  created_by  TEXT NOT NULL
);
`

const trackingColumns = `id,assignee_id,assignee,name,supply,inspect,receive,
	to_char(day,'YYYY-MM-DD'),created_at,updated_at,created_by`

func scanTracking(sc interface{ Scan(...any) error }) (Tracking, error) {
	var t Tracking
	err := sc.Scan(&t.ID, &t.AssigneeID, &t.Assignee, &t.Name, &t.Supply, &t.Inspect, &t.Receive,
		&t.Day, &t.CreatedAt, &t.UpdatedAt, &t.CreatedBy)
	return t, err
}

func (s *pgStore) ListTracking() ([]Tracking, error) {
	rows, err := s.db.Query(`SELECT ` + trackingColumns + ` FROM tracking ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tracking
	for rows.Next() {
		t, err := scanTracking(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *pgStore) CreateTracking(t Tracking) (Tracking, error) {
	row := s.db.QueryRow(`INSERT INTO tracking (id,assignee_id,assignee,name,day,created_at,updated_at,created_by)
		VALUES ($1,$2,$3,$4,$5::date,$6,$7,$8) RETURNING `+trackingColumns,
		t.ID, t.AssigneeID, t.Assignee, t.Name, t.Day, t.CreatedAt, t.UpdatedAt, t.CreatedBy)
	return scanTracking(row)
}

func (s *pgStore) UpdateTracking(id, assigneeID, assignee, name string) (Tracking, error) {
	row := s.db.QueryRow(`UPDATE tracking SET assignee_id=$2, assignee=$3, name=$4, updated_at=now()
		WHERE id=$1 RETURNING `+trackingColumns, id, assigneeID, assignee, name)
	t, err := scanTracking(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Tracking{}, errNotFound
	}
	return t, err
}

func (s *pgStore) SetTrackingStage(id, stage string, done bool) (Tracking, error) {
	col := map[string]string{"supply": "supply", "inspect": "inspect", "receive": "receive"}[stage]
	if col == "" {
		return Tracking{}, errNotFound
	}
	row := s.db.QueryRow(`UPDATE tracking SET `+col+`=$2, updated_at=now() WHERE id=$1 RETURNING `+trackingColumns, id, done)
	t, err := scanTracking(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Tracking{}, errNotFound
	}
	return t, err
}

func (s *pgStore) DeleteTracking(id string) error {
	res, err := s.db.Exec(`DELETE FROM tracking WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

/* ------------------------------ file store ------------------------------ */

func (s *fileStore) ListTracking() ([]Tracking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Tracking, len(s.data.Tracking))
	for i, t := range s.data.Tracking {
		out[len(out)-1-i] = t // newest first
	}
	return out, nil
}

func (s *fileStore) CreateTracking(t Tracking) (Tracking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Tracking = append(s.data.Tracking, t)
	return t, s.saveLocked()
}

func (s *fileStore) UpdateTracking(id, assigneeID, assignee, name string) (Tracking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tracking {
		if s.data.Tracking[i].ID == id {
			t := &s.data.Tracking[i]
			t.AssigneeID, t.Assignee, t.Name, t.UpdatedAt = assigneeID, assignee, name, time.Now()
			return *t, s.saveLocked()
		}
	}
	return Tracking{}, errNotFound
}

func (s *fileStore) SetTrackingStage(id, stage string, done bool) (Tracking, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tracking {
		if s.data.Tracking[i].ID == id {
			t := &s.data.Tracking[i]
			switch stage {
			case "supply":
				t.Supply = done
			case "inspect":
				t.Inspect = done
			case "receive":
				t.Receive = done
			default:
				return Tracking{}, errNotFound
			}
			t.UpdatedAt = time.Now()
			return *t, s.saveLocked()
		}
	}
	return Tracking{}, errNotFound
}

func (s *fileStore) DeleteTracking(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tracking {
		if s.data.Tracking[i].ID == id {
			s.data.Tracking = append(s.data.Tracking[:i], s.data.Tracking[i+1:]...)
			return s.saveLocked()
		}
	}
	return errNotFound
}
