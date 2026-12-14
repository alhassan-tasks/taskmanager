package main

// الحضور: attendance by location. The employee picks his name, taps «حاضر»,
// and the server stores the time it saw plus the coordinates the phone
// reported; «انصراف» closes the same day. One row per employee per day, so a
// second tap can only answer with the mark that is already there.

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// errAlready means the mark the caller asked for is already stored for that
// employee and day. The stored row comes back with it.
var errAlready = errors.New("already marked")

// attMarkCount only drives the periodic sweep of the rate limiter.
var attMarkCount atomic.Uint64

type Staff struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Phone     string    `json:"phone"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

// AttMark is one stamp: the server time it happened and the place the phone
// reported.
type AttMark struct {
	At  time.Time `json:"at"`
	Lat float64   `json:"lat"`
	Lon float64   `json:"lon"`
	Acc float64   `json:"acc"` // accuracy in metres as the phone reported it
}

type Attendance struct {
	ID      string   `json:"id"`
	StaffID string   `json:"staffId"`
	Staff   string   `json:"staff"` // the name at the time of the mark
	Day     string   `json:"day"`   // YYYY-MM-DD in Cairo
	In      *AttMark `json:"in"`
	Out     *AttMark `json:"out"`
}

func normName(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

func validMonth(m string) bool {
	if len(m) != 7 {
		return false
	}
	_, err := time.Parse("2006-01", m)
	return err == nil
}

/* ------------------------------ handlers ------------------------------ */

// attPeople is the public shape of the list: a name to pick and an id to send.
// No phone, no flags, nothing else leaves the server on the check-in screen.
type attPeople struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// attTimes is what anyone may see about a day: who has a mark and at what
// time. The coordinates stay for the manager.
type attTimes struct {
	StaffID string `json:"staffId"`
	InAt    string `json:"inAt,omitempty"`
	OutAt   string `json:"outAt,omitempty"`
}

// handleAttState is everything the app draws. Without a manager session it
// answers the check-in screen only: names, the times of today's marks, and the
// counts. The locations and the monthly rows come back only for the manager.
func (a *app) handleAttState(w http.ResponseWriter, r *http.Request) {
	me, signedIn := a.currentUser(r)
	isManager := signedIn && me.Role == RoleManager

	day := r.URL.Query().Get("day")
	if !validDay(day) {
		day = a.today()
	}
	month := r.URL.Query().Get("month")
	if !validMonth(month) {
		month = day[:7]
	}

	all, err := a.store.ListStaff()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	people := make([]attPeople, 0, len(all))
	active := 0
	myStaffID := ""
	for _, s := range all {
		if !s.Active {
			continue
		}
		people = append(people, attPeople{ID: s.ID, Name: s.Name})
		active++
		if signedIn && normName(s.Name) == normName(me.Name) {
			myStaffID = s.ID
		}
	}

	records, err := a.store.AttendanceDay(day)
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	times := make([]attTimes, 0, len(records))
	present := 0
	for _, rec := range records {
		t := attTimes{StaffID: rec.StaffID}
		if rec.In != nil {
			t.InAt = rec.In.At.UTC().Format(time.RFC3339)
			present++
		}
		if rec.Out != nil {
			t.OutAt = rec.Out.At.UTC().Format(time.RFC3339)
		}
		times = append(times, t)
	}

	out := map[string]any{
		"today":     a.today(),
		"day":       day,
		"month":     month,
		"isManager": isManager,
		"people":    people,
		"records":   times,
		"myStaffId": myStaffID,
		"counts": map[string]int{
			"present": present,
			"absent":  active - present,
			"total":   active,
		},
	}
	if signedIn {
		out["me"] = publicUser(me, false)
	} else {
		out["me"] = nil
	}

	if isManager {
		monthRecords, err := a.store.AttendanceMonth(month)
		if err != nil {
			fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
			return
		}
		if records == nil {
			records = []Attendance{}
		}
		if monthRecords == nil {
			monthRecords = []Attendance{}
		}
		if all == nil {
			all = []Staff{}
		}
		out["staff"] = all
		out["dayRecords"] = records
		out["monthRecords"] = monthRecords
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAttMark stores «حاضر» or «انصراف» with the location the phone sent.
// The check-in screen is open to the staff, so the marks are rate limited per
// address; a second mark of the same kind that day is refused with the mark
// that is already stored, so nothing is written twice silently.
func (a *app) handleAttMark(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if kind != "in" && kind != "out" {
		fail(w, http.StatusBadRequest, "نوع التسجيل غير معروف")
		return
	}
	key := probeKey(r)
	if !a.attRL.allow(key) {
		w.Header().Set("Retry-After", "600")
		fail(w, http.StatusTooManyRequests, "محاولات كتير من نفس الجهاز، استنى شوية وجرّب تاني")
		return
	}
	var in struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
		Acc float64  `json:"acc"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Lat == nil || in.Lon == nil {
		fail(w, http.StatusBadRequest, "لم يصل اللوكيشن، لم يتم تسجيل الحضور")
		return
	}
	lat, lon := *in.Lat, *in.Lon
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		fail(w, http.StatusBadRequest, "إحداثيات اللوكيشن غير صحيحة، لم يتم التسجيل")
		return
	}
	if in.Acc < 0 || in.Acc > 100000 {
		in.Acc = 0
	}
	staff, err := a.store.StaffByID(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "الاسم مش موجود في القائمة، راجع المدير")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if !staff.Active {
		fail(w, http.StatusBadRequest, "الاسم ده موقوف، راجع المدير")
		return
	}
	a.attRL.fail(key)
	if attMarkCount.Add(1)%512 == 0 {
		a.attRL.sweep()
	}

	rec, err := a.store.MarkAttendance(staff, a.today(), kind, AttMark{At: time.Now(), Lat: lat, Lon: lon, Acc: in.Acc})
	if errors.Is(err, errAlready) {
		msg := "سجلت حضورك النهارده بالفعل"
		when := ""
		if kind == "in" {
			if rec.In != nil {
				when = rec.In.At.In(a.cairo).Format("15:04")
			}
		} else {
			msg = "سجلت انصرافك النهارده بالفعل"
			if rec.Out != nil {
				when = rec.Out.At.In(a.cairo).Format("15:04")
			}
		}
		if when != "" {
			msg += " الساعة " + when
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": msg, "record": rec})
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ التسجيل، جرّب تاني")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (a *app) handleAttStaffCreate(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	var in Staff
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "اسم الموظف مطلوب")
		return
	}
	existing, err := a.store.ListStaff()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	for _, s := range existing {
		if normName(s.Name) == normName(in.Name) {
			fail(w, http.StatusConflict, "فيه موظف بالاسم ده بالفعل في القائمة")
			return
		}
	}
	saved, err := a.store.CreateStaff(Staff{
		ID: newID(), Name: in.Name, Phone: in.Phone, Active: true, CreatedAt: time.Now(),
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ الموظف")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleAttStaffUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	var in Staff
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Name == "" {
		fail(w, http.StatusBadRequest, "اسم الموظف مطلوب")
		return
	}
	saved, err := a.store.UpdateStaff(r.PathValue("id"), in.Name, in.Phone, in.Active)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "الموظف غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ التعديل")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleAttImport is the optional bridge to the task board: it copies the
// account names into the attendance list and skips the ones already there. It
// never runs on its own.
func (a *app) handleAttImport(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	users, err := a.store.ListUsers()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	existing, err := a.store.ListStaff()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	have := make(map[string]bool, len(existing))
	for _, s := range existing {
		have[normName(s.Name)] = true
	}
	added, skipped := 0, 0
	for _, u := range users {
		if !u.Active || normName(u.Name) == "" {
			continue
		}
		if have[normName(u.Name)] {
			skipped++
			continue
		}
		if _, err := a.store.CreateStaff(Staff{
			ID: newID(), Name: u.Name, Active: true, CreatedAt: time.Now(),
		}); err != nil {
			fail(w, http.StatusInternalServerError, "تعذّر حفظ الموظفين")
			return
		}
		have[normName(u.Name)] = true
		added++
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": added, "skipped": skipped})
}

func (a *app) handleAttDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	err := a.store.DeleteAttendance(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "التسجيل غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحذف")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

/* ------------------------------ postgres ------------------------------ */

const attendanceSchemaSQL = `
CREATE TABLE IF NOT EXISTS att_staff (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  phone      TEXT NOT NULL DEFAULT '',
  active     BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS attendance (
  id         TEXT PRIMARY KEY,
  staff_id   TEXT NOT NULL,
  staff      TEXT NOT NULL,
  day        DATE NOT NULL,
  in_at      TIMESTAMPTZ,
  in_lat     DOUBLE PRECISION,
  in_lon     DOUBLE PRECISION,
  in_acc     DOUBLE PRECISION,
  out_at     TIMESTAMPTZ,
  out_lat    DOUBLE PRECISION,
  out_lon    DOUBLE PRECISION,
  out_acc    DOUBLE PRECISION,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (staff_id, day)
);
CREATE INDEX IF NOT EXISTS attendance_day_idx ON attendance(day);
`

const staffColumns = `id,name,phone,active,created_at`

func scanStaff(sc interface{ Scan(...any) error }) (Staff, error) {
	var s Staff
	err := sc.Scan(&s.ID, &s.Name, &s.Phone, &s.Active, &s.CreatedAt)
	return s, err
}

func (s *pgStore) ListStaff() ([]Staff, error) {
	rows, err := s.db.Query(`SELECT ` + staffColumns + ` FROM att_staff ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Staff
	for rows.Next() {
		st, err := scanStaff(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *pgStore) StaffByID(id string) (Staff, error) {
	st, err := scanStaff(s.db.QueryRow(`SELECT `+staffColumns+` FROM att_staff WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Staff{}, errNotFound
	}
	return st, err
}

func (s *pgStore) CreateStaff(st Staff) (Staff, error) {
	row := s.db.QueryRow(`INSERT INTO att_staff (id,name,phone,active,created_at) VALUES ($1,$2,$3,$4,$5)
		RETURNING `+staffColumns, st.ID, st.Name, st.Phone, st.Active, st.CreatedAt)
	return scanStaff(row)
}

func (s *pgStore) UpdateStaff(id, name, phone string, active bool) (Staff, error) {
	row := s.db.QueryRow(`UPDATE att_staff SET name=$2, phone=$3, active=$4, updated_at=now()
		WHERE id=$1 RETURNING `+staffColumns, id, name, phone, active)
	st, err := scanStaff(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Staff{}, errNotFound
	}
	return st, err
}

const attendanceColumns = `id,staff_id,staff,to_char(day,'YYYY-MM-DD'),
	in_at,in_lat,in_lon,in_acc,out_at,out_lat,out_lon,out_acc`

func scanAttendance(sc interface{ Scan(...any) error }) (Attendance, error) {
	var (
		a                      Attendance
		inAt, outAt            sql.NullTime
		inLat, inLon, inAcc    sql.NullFloat64
		outLat, outLon, outAcc sql.NullFloat64
	)
	if err := sc.Scan(&a.ID, &a.StaffID, &a.Staff, &a.Day,
		&inAt, &inLat, &inLon, &inAcc, &outAt, &outLat, &outLon, &outAcc); err != nil {
		return Attendance{}, err
	}
	if inAt.Valid {
		a.In = &AttMark{At: inAt.Time, Lat: inLat.Float64, Lon: inLon.Float64, Acc: inAcc.Float64}
	}
	if outAt.Valid {
		a.Out = &AttMark{At: outAt.Time, Lat: outLat.Float64, Lon: outLon.Float64, Acc: outAcc.Float64}
	}
	return a, nil
}

func (s *pgStore) AttendanceDay(day string) ([]Attendance, error) {
	rows, err := s.db.Query(`SELECT `+attendanceColumns+` FROM attendance WHERE day=$1::date
		ORDER BY in_at NULLS LAST, out_at NULLS LAST, staff`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Attendance
	for rows.Next() {
		rec, err := scanAttendance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *pgStore) AttendanceMonth(month string) ([]Attendance, error) {
	rows, err := s.db.Query(`SELECT `+attendanceColumns+` FROM attendance
		WHERE day >= ($1||'-01')::date AND day < (($1||'-01')::date + interval '1 month')
		ORDER BY day, staff`, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Attendance
	for rows.Next() {
		rec, err := scanAttendance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *pgStore) MarkAttendance(staff Staff, day, kind string, m AttMark) (Attendance, error) {
	// The row for that employee and day exists after this, whoever gets there
	// first; the conditional UPDATE below is what actually writes the mark, so
	// two taps at the same moment cannot both land.
	if _, err := s.db.Exec(`INSERT INTO attendance (id,staff_id,staff,day) VALUES ($1,$2,$3,$4::date)
		ON CONFLICT (staff_id, day) DO NOTHING`, newID(), staff.ID, staff.Name, day); err != nil {
		return Attendance{}, err
	}
	var q string
	if kind == "in" {
		q = `UPDATE attendance SET in_at=$3, in_lat=$4, in_lon=$5, in_acc=$6, staff=$7, updated_at=now()
			WHERE staff_id=$1 AND day=$2::date AND in_at IS NULL RETURNING ` + attendanceColumns
	} else {
		q = `UPDATE attendance SET out_at=$3, out_lat=$4, out_lon=$5, out_acc=$6, staff=$7, updated_at=now()
			WHERE staff_id=$1 AND day=$2::date AND out_at IS NULL RETURNING ` + attendanceColumns
	}
	rec, err := scanAttendance(s.db.QueryRow(q, staff.ID, day, m.At, m.Lat, m.Lon, m.Acc, staff.Name))
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Attendance{}, err
	}
	// No row was written: the mark is already there. Hand back what is stored.
	cur, err := scanAttendance(s.db.QueryRow(`SELECT `+attendanceColumns+`
		FROM attendance WHERE staff_id=$1 AND day=$2::date`, staff.ID, day))
	if err != nil {
		return Attendance{}, err
	}
	return cur, errAlready
}

func (s *pgStore) DeleteAttendance(id string) error {
	res, err := s.db.Exec(`DELETE FROM attendance WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

/* ------------------------------ file store ------------------------------ */

func (s *fileStore) ListStaff() ([]Staff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Staff, len(s.data.Staff))
	copy(out, s.data.Staff)
	return out, nil
}

func (s *fileStore) StaffByID(id string) (Staff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.data.Staff {
		if st.ID == id {
			return st, nil
		}
	}
	return Staff{}, errNotFound
}

func (s *fileStore) CreateStaff(st Staff) (Staff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Staff = append(s.data.Staff, st)
	return st, s.saveLocked()
}

func (s *fileStore) UpdateStaff(id, name, phone string, active bool) (Staff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Staff {
		if s.data.Staff[i].ID == id {
			s.data.Staff[i].Name, s.data.Staff[i].Phone, s.data.Staff[i].Active = name, phone, active
			return s.data.Staff[i], s.saveLocked()
		}
	}
	return Staff{}, errNotFound
}

func (s *fileStore) AttendanceDay(day string) ([]Attendance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Attendance
	for _, r := range s.data.Attendance {
		if r.Day == day {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *fileStore) AttendanceMonth(month string) ([]Attendance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Attendance
	for _, r := range s.data.Attendance {
		if strings.HasPrefix(r.Day, month) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *fileStore) MarkAttendance(staff Staff, day, kind string, m AttMark) (Attendance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Attendance {
		r := &s.data.Attendance[i]
		if r.StaffID != staff.ID || r.Day != day {
			continue
		}
		if kind == "in" {
			if r.In != nil {
				return *r, errAlready
			}
			mark := m
			r.In = &mark
		} else {
			if r.Out != nil {
				return *r, errAlready
			}
			mark := m
			r.Out = &mark
		}
		r.Staff = staff.Name
		return *r, s.saveLocked()
	}
	rec := Attendance{ID: newID(), StaffID: staff.ID, Staff: staff.Name, Day: day}
	mark := m
	if kind == "in" {
		rec.In = &mark
	} else {
		rec.Out = &mark
	}
	s.data.Attendance = append(s.data.Attendance, rec)
	return rec, s.saveLocked()
}

func (s *fileStore) DeleteAttendance(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Attendance {
		if s.data.Attendance[i].ID == id {
			s.data.Attendance = append(s.data.Attendance[:i], s.data.Attendance[i+1:]...)
			return s.saveLocked()
		}
	}
	return errNotFound
}
