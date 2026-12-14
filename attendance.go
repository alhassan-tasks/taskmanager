package main

// الحضور: attendance by location. The employee picks his name, taps «حاضر»,
// and the server stores the time it saw plus the coordinates the phone
// reported; «انصراف» closes the same day. One row per employee per day, so a
// second tap can only answer with the mark that is already there.

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strconv"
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
	// A short personal code the employee types with his name, so nobody can
	// check in as someone else. RequireCode decides whether it is asked for;
	// an employee without a code is never asked.
	Code        string `json:"code,omitempty"`
	RequireCode bool   `json:"requireCode"`
}

// AttSettings is the work location every mark is measured against. When it is
// not set, no mark is ever outside.
type AttSettings struct {
	Lat    float64 `json:"lat"`
	Lon    float64 `json:"lon"`
	Radius float64 `json:"radius"` // metres
	Set    bool    `json:"set"`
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
	// Outside is true when a mark of that day fell outside the work location.
	// It never refuses the mark, it only says so. Dist is the distance of the
	// check-in from that location in metres, -1 when no location is set.
	Outside bool    `json:"outside"`
	Dist    float64 `json:"dist"`
}

// metersBetween is the distance on the ground between two points.
func metersBetween(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat := (lat2 - lat1) * rad
	dLon := (lon2 - lon1) * rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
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
	ID           string `json:"id"`
	Name         string `json:"name"`
	CodeRequired bool   `json:"codeRequired"`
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
	isActive := map[string]bool{}
	for _, s := range all {
		if !s.Active {
			continue
		}
		isActive[s.ID] = true
		people = append(people, attPeople{ID: s.ID, Name: s.Name, CodeRequired: s.RequireCode && s.Code != ""})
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
			if isActive[rec.StaffID] {
				present++
			}
		}
		if rec.Out != nil {
			t.OutAt = rec.Out.At.UTC().Format(time.RFC3339)
		}
		times = append(times, t)
	}

	// The open screen gets names and nothing else: no times, no counts, no
	// staff list. A colleague's hours are the manager's business.
	out := map[string]any{
		"today":     a.today(),
		"day":       day,
		"month":     month,
		"isManager": isManager,
		"people":    people,
		"myStaffId": myStaffID,
	}
	if signedIn {
		out["me"] = publicUser(me, false)
	} else {
		out["me"] = nil
	}

	if isManager {
		out["records"] = times
		out["counts"] = map[string]int{
			"present": present,
			"absent":  active - present,
			"total":   active,
		}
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
		settings, err := a.store.GetAttSettings()
		if err != nil {
			fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
			return
		}
		out["staff"] = all
		out["dayRecords"] = records
		out["monthRecords"] = monthRecords
		out["settings"] = settings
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
		Lat  *float64 `json:"lat"`
		Lon  *float64 `json:"lon"`
		Acc  float64  `json:"acc"`
		Code string   `json:"code"`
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
	// A personal code, where the employee has one, is checked before anything is
	// written. The comparison is constant time so a wrong code tells nothing.
	if staff.RequireCode && staff.Code != "" {
		got := strings.TrimSpace(in.Code)
		if subtle.ConstantTimeCompare([]byte(got), []byte(staff.Code)) != 1 {
			fail(w, http.StatusForbidden, "الكود غلط، جرّب تاني")
			return
		}
	}
	a.attRL.fail(key)
	if attMarkCount.Add(1)%512 == 0 {
		a.attRL.sweep()
	}

	// The work location, when the manager has set one, only labels the mark: a
	// check-in from outside it is stored and says خارج النطاق.
	settings, err := a.store.GetAttSettings()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	outside, dist := false, -1.0
	if settings.Set {
		dist = metersBetween(settings.Lat, settings.Lon, lat, lon)
		outside = settings.Radius > 0 && dist > settings.Radius
	}

	rec, err := a.store.MarkAttendance(staff, a.today(), kind, AttMark{At: time.Now(), Lat: lat, Lon: lon, Acc: in.Acc}, outside, dist)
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
	in.Code = strings.TrimSpace(in.Code)
	if in.RequireCode && in.Code == "" {
		fail(w, http.StatusBadRequest, "لو الكود مطلوب لازم تكتبه")
		return
	}
	saved, err := a.store.CreateStaff(Staff{
		ID: newID(), Name: in.Name, Phone: in.Phone, Active: true, CreatedAt: time.Now(),
		Code: in.Code, RequireCode: in.RequireCode,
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
	// Active is a pointer: a request that does not mention it must not switch
	// the employee off by accident.
	var in struct {
		Name        string `json:"name"`
		Phone       string `json:"phone"`
		Code        string `json:"code"`
		RequireCode bool   `json:"requireCode"`
		Active      *bool  `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	cur, err := a.store.StaffByID(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "الموظف غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	name := strings.TrimSpace(in.Name)
	phone := strings.TrimSpace(in.Phone)
	code := strings.TrimSpace(in.Code)
	if name == "" {
		fail(w, http.StatusBadRequest, "اسم الموظف مطلوب")
		return
	}
	if in.RequireCode && code == "" {
		fail(w, http.StatusBadRequest, "لو الكود مطلوب لازم تكتبه")
		return
	}
	active := cur.Active
	if in.Active != nil {
		active = *in.Active
	}
	saved, err := a.store.UpdateStaff(r.PathValue("id"), name, phone, active, code, in.RequireCode)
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
// handleAttStaffDelete removes an employee together with his attendance rows:
// a name added by mistake should not stay on the list for ever.
func (a *app) handleAttStaffDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	err := a.store.DeleteStaff(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "الموظف غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحذف")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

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

// handleAttSettingsSave stores the work location every mark is measured
// against: the manager can take it from his own phone or type it.
func (a *app) handleAttSettingsSave(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireManager(w, r); !ok {
		return
	}
	var in struct {
		Lat    *float64 `json:"lat"`
		Lon    *float64 `json:"lon"`
		Radius *float64 `json:"radius"`
		Clear  bool     `json:"clear"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Clear {
		saved, err := a.store.SaveAttSettings(AttSettings{})
		if err != nil {
			fail(w, http.StatusInternalServerError, "تعذّر مسح موقع العمل")
			return
		}
		writeJSON(w, http.StatusOK, saved)
		return
	}
	if in.Lat == nil || in.Lon == nil {
		fail(w, http.StatusBadRequest, "حدّد موقع العمل الأول")
		return
	}
	lat, lon := *in.Lat, *in.Lon
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		fail(w, http.StatusBadRequest, "إحداثيات موقع العمل غير صحيحة")
		return
	}
	radius := 150.0
	if in.Radius != nil && *in.Radius > 0 {
		radius = *in.Radius
	}
	if radius > 50000 {
		radius = 50000
	}
	saved, err := a.store.SaveAttSettings(AttSettings{Lat: lat, Lon: lon, Radius: radius, Set: true})
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ موقع العمل")
		return
	}
	writeJSON(w, http.StatusOK, saved)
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
ALTER TABLE att_staff ADD COLUMN IF NOT EXISTS code TEXT NOT NULL DEFAULT '';
ALTER TABLE att_staff ADD COLUMN IF NOT EXISTS require_code BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE attendance ADD COLUMN IF NOT EXISTS outside BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE attendance ADD COLUMN IF NOT EXISTS dist DOUBLE PRECISION;
CREATE TABLE IF NOT EXISTS att_settings (
  k TEXT PRIMARY KEY,
  v TEXT NOT NULL
);
`

const staffColumns = `id,name,phone,active,created_at,code,require_code`

func scanStaff(sc interface{ Scan(...any) error }) (Staff, error) {
	var s Staff
	err := sc.Scan(&s.ID, &s.Name, &s.Phone, &s.Active, &s.CreatedAt, &s.Code, &s.RequireCode)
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
	row := s.db.QueryRow(`INSERT INTO att_staff (id,name,phone,active,created_at,code,require_code)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING `+staffColumns,
		st.ID, st.Name, st.Phone, st.Active, st.CreatedAt, st.Code, st.RequireCode)
	return scanStaff(row)
}

func (s *pgStore) UpdateStaff(id, name, phone string, active bool, code string, requireCode bool) (Staff, error) {
	row := s.db.QueryRow(`UPDATE att_staff SET name=$2, phone=$3, active=$4, code=$5, require_code=$6, updated_at=now()
		WHERE id=$1 RETURNING `+staffColumns, id, name, phone, active, code, requireCode)
	st, err := scanStaff(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Staff{}, errNotFound
	}
	return st, err
}

const attendanceColumns = `id,staff_id,staff,to_char(day,'YYYY-MM-DD'),
	in_at,in_lat,in_lon,in_acc,out_at,out_lat,out_lon,out_acc,outside,COALESCE(dist,-1)`

func scanAttendance(sc interface{ Scan(...any) error }) (Attendance, error) {
	var (
		a                      Attendance
		inAt, outAt            sql.NullTime
		inLat, inLon, inAcc    sql.NullFloat64
		outLat, outLon, outAcc sql.NullFloat64
	)
	if err := sc.Scan(&a.ID, &a.StaffID, &a.Staff, &a.Day,
		&inAt, &inLat, &inLon, &inAcc, &outAt, &outLat, &outLon, &outAcc, &a.Outside, &a.Dist); err != nil {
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

func (s *pgStore) MarkAttendance(staff Staff, day, kind string, m AttMark, outside bool, dist float64) (Attendance, error) {
	// The row for that employee and day exists after this, whoever gets there
	// first; the conditional UPDATE below is what actually writes the mark, so
	// two taps at the same moment cannot both land.
	if _, err := s.db.Exec(`INSERT INTO attendance (id,staff_id,staff,day) VALUES ($1,$2,$3,$4::date)
		ON CONFLICT (staff_id, day) DO NOTHING`, newID(), staff.ID, staff.Name, day); err != nil {
		return Attendance{}, err
	}
	var q string
	if kind == "in" {
		q = `UPDATE attendance SET in_at=$3, in_lat=$4, in_lon=$5, in_acc=$6, staff=$7,
				outside=$8, dist=$9, updated_at=now()
			WHERE staff_id=$1 AND day=$2::date AND in_at IS NULL RETURNING ` + attendanceColumns
	} else {
		q = `UPDATE attendance SET out_at=$3, out_lat=$4, out_lon=$5, out_acc=$6, staff=$7,
				outside=(outside OR $8), dist=CASE WHEN in_at IS NULL THEN $9 ELSE dist END, updated_at=now()
			WHERE staff_id=$1 AND day=$2::date AND out_at IS NULL RETURNING ` + attendanceColumns
	}
	rec, err := scanAttendance(s.db.QueryRow(q, staff.ID, day, m.At, m.Lat, m.Lon, m.Acc, staff.Name, outside, dist))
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

func (s *pgStore) DeleteStaff(id string) error {
	if _, err := s.db.Exec(`DELETE FROM attendance WHERE staff_id=$1`, id); err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM att_staff WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errNotFound
	}
	return nil
}

func (s *pgStore) GetAttSettings() (AttSettings, error) {
	rows, err := s.db.Query(`SELECT k,v FROM att_settings WHERE k IN ('work_lat','work_lon','work_radius')`)
	if err != nil {
		return AttSettings{}, err
	}
	defer rows.Close()
	var out AttSettings
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return AttSettings{}, err
		}
		f, _ := strconv.ParseFloat(v, 64)
		switch k {
		case "work_lat":
			out.Lat, out.Set = f, true
		case "work_lon":
			out.Lon = f
		case "work_radius":
			out.Radius = f
		}
	}
	return out, rows.Err()
}

func (s *pgStore) SaveAttSettings(a AttSettings) (AttSettings, error) {
	if !a.Set {
		if _, err := s.db.Exec(`DELETE FROM att_settings WHERE k IN ('work_lat','work_lon','work_radius')`); err != nil {
			return AttSettings{}, err
		}
		return AttSettings{}, nil
	}
	pairs := map[string]float64{"work_lat": a.Lat, "work_lon": a.Lon, "work_radius": a.Radius}
	for k, v := range pairs {
		if _, err := s.db.Exec(`INSERT INTO att_settings (k,v) VALUES ($1,$2)
			ON CONFLICT (k) DO UPDATE SET v=EXCLUDED.v`, k, strconv.FormatFloat(v, 'f', -1, 64)); err != nil {
			return AttSettings{}, err
		}
	}
	return a, nil
}

/* ------------------------------ file store ------------------------------ */

func (s *fileStore) DeleteStaff(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	staff := s.data.Staff[:0]
	for _, st := range s.data.Staff {
		if st.ID == id {
			found = true
			continue
		}
		staff = append(staff, st)
	}
	if !found {
		return errNotFound
	}
	s.data.Staff = staff
	rows := s.data.Attendance[:0]
	for _, rec := range s.data.Attendance {
		if rec.StaffID != id {
			rows = append(rows, rec)
		}
	}
	s.data.Attendance = rows
	return s.saveLocked()
}

func (s *fileStore) GetAttSettings() (AttSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.AttSettings, nil
}

func (s *fileStore) SaveAttSettings(a AttSettings) (AttSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.AttSettings = a
	return a, s.saveLocked()
}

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

func (s *fileStore) UpdateStaff(id, name, phone string, active bool, code string, requireCode bool) (Staff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Staff {
		if s.data.Staff[i].ID == id {
			st := &s.data.Staff[i]
			st.Name, st.Phone, st.Active = name, phone, active
			st.Code, st.RequireCode = code, requireCode
			return *st, s.saveLocked()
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

func (s *fileStore) MarkAttendance(staff Staff, day, kind string, m AttMark, outside bool, dist float64) (Attendance, error) {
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
		r.Outside = r.Outside || outside
		if kind == "in" || r.In == nil {
			r.Dist = dist
		}
		return *r, s.saveLocked()
	}
	rec := Attendance{ID: newID(), StaffID: staff.ID, Staff: staff.Name, Day: day, Outside: outside, Dist: dist}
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
