package main

// Data layer. Everything goes through Store, so the local JSON file used for
// trying the app on a laptop and the Postgres database used when it is hosted
// are interchangeable: no handler or page knows which one is behind it.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	errNotFound = errors.New("not found")
	errEmailUse = errors.New("email already used")
	// errConflict means the row changed under the caller: someone else saved a
	// newer version. The caller must not overwrite it blindly.
	errConflict = errors.New("conflict")
)

const (
	RoleManager  = "manager"
	RoleEmployee = "employee"
)

type User struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

// Board names the list a task belongs to: the employees' board («المهام») or
// the reconciliation board («التصالحات»). Both use the very same task and card.
const (
	BoardTasks    = "tasks"
	BoardCases    = "cases"
	BoardLicenses = "licenses"
	BoardLegal    = "legal"
	// مكتب النيل: the office's client files, three lists of the same board.
	BoardNileImportant = "nile_important"
	BoardNileReady     = "nile_ready"
	BoardNileApproved  = "nile_approved"
	BoardNileForms80   = "nile_forms80"
)

type Task struct {
	ID         string    `json:"id"`
	Board      string    `json:"board"` // tasks | cases
	AssigneeID string    `json:"assigneeId"`
	Assignee   string    `json:"assignee"`
	Title      string    `json:"title"`
	Details    string    `json:"details"`
	Start      string    `json:"start"`      // YYYY-MM-DD, the due window he sets
	End        string    `json:"end"`        // YYYY-MM-DD
	Day        string    `json:"day"`        // the day page the task was added on
	CurrentDay string    `json:"currentDay"` // last day it is present (moves with carry-over)
	Done       bool      `json:"done"`
	DoneAt     string    `json:"doneAt,omitempty"` // the day it was completed
	Progress   int       `json:"progress"`         // how far it got: 0..100 in steps of ten
	NotesCount int       `json:"notesCount"`       // how many notes the task carries
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	CreatedBy  string    `json:"createdBy"`
	// Rev goes up on every write. The page sends the rev it was looking at, so
	// a save built on an old copy is refused instead of silently winning.
	Rev int `json:"rev"`
	// OpID is the id of the save attempt that created the row: a retry after a
	// dropped connection carries the same one, so it cannot create a second row.
	OpID string `json:"-"`
	// نماذج 8 carries the client's three numbers next to his name. They live
	// in their own columns so each one can be copied on its own.
	TxNo       string `json:"txNo"`
	// ServiceNo is the number the portal calls «رقم الخدمة». It is not always
	// the same as رقم المعاملة, so it is its own field: when it is filled it is
	// what the office program sends, and the card says so before anything goes.
	ServiceNo  string `json:"serviceNo"`
	NationalID string `json:"nationalId"`
	Phone      string `json:"phone"`
	// A ملف has two steps, each a switch of its own: مكتب is green once the file
	// reached the office, مجلس once it reached the council. Both can be on, both
	// can be off, and neither follows from the other.
	OfficeDone  bool `json:"officeDone"`
	CouncilDone bool `json:"councilDone"`
	// نتيجة الاستعلام: what the government site answered. He types it himself,
	// so it stays free text and is never fetched.
	Inquiry string `json:"inquiry"`
	// The three papers a reconciliation file needs, each a toggle of its own:
	// الزراعة، إفادة مجلس قروي، التتبع الزمني.
	Plant   bool `json:"plant"`
	Council bool `json:"council"`
	Track   bool `json:"track"`
}

// OnDay reports whether the task belongs to day d: it was added on or before d
// and it had not been finished or carried past d.
// isSimpleBoard marks the boards that are a register of what was entered that
// day rather than a task with dates and a percentage: نماذج 8 and the three
// مكتب النيل file lists.
func isSimpleBoard(board string) bool {
	switch board {
	case BoardNileForms80, BoardNileImportant, BoardNileReady, BoardNileApproved:
		return true
	}
	return false
}

// isFileBoard marks the three مكتب النيل file lists, the ones that carry a place.
func isFileBoard(board string) bool {
	switch board {
	case BoardNileImportant, BoardNileReady, BoardNileApproved:
		return true
	}
	return false
}

func (t Task) OnDay(d string) bool {
	// a record or a file belongs to the day it was entered and to no other day,
	// so it is never carried forward like an unfinished task
	if isSimpleBoard(t.Board) {
		return t.Day == d
	}
	return t.Day <= d && d <= t.CurrentDay
}

type Session struct {
	TokenHash string
	UserID    string
	ExpiresAt time.Time
}

type Store interface {
	Kind() string
	Close() error

	CountUsers() (int, error)
	CreateUser(u User, passHash string) error
	UserByEmail(email string) (User, string, error) // user, password hash
	UserByID(id string) (User, error)
	ListUsers() ([]User, error)
	SetPassword(id, passHash string) error
	SetActive(id string, active bool) error

	CreateSession(s Session) error
	SessionUser(tokenHash string, now time.Time) (User, error)
	DeleteSession(tokenHash string) error
	PruneSessions(now time.Time) error

	ListTasks() ([]Task, error)
	CreateTask(t Task) (Task, error)
	UpdateTask(t Task, expectRev int) (Task, error)
	SetDone(id string, done bool, day string) (Task, error)
	SetProgress(id string, progress int, day string) (Task, error)
	// SetProgressFrom moves the percentage only if it is still `from`, so two
	// devices pressing «+10%» cannot make it jump or go backwards.
	SetProgressFrom(id string, from, progress int, day string) (Task, error)
	// ExtendEnd adds a day to the deadline, guarded by the deadline the page
	// was looking at.
	ExtendEnd(id, fromEnd, day string) (Task, error)
	// SetTaskStage flips one of the three paper toggles on a task.
	SetTaskStage(id, stage string, done bool) (Task, error)
	DeleteTask(id string) error
	ListInquiries() ([]Inquiry, error)
	CreateInquiry(i Inquiry) (Inquiry, error)
	InquiryByID(id string) (Inquiry, error)
	UpdateInquiryText(id, text string, at time.Time) (Inquiry, error)
	DeleteInquiry(id string) error

	ListNotes(taskID string) ([]Note, error)
	CreateNote(n Note) (Note, error)
	NoteByID(id string) (Note, error)
	DeleteNote(id string) error
	NotesCount() (map[string]int, error)
	// الحضور: the attendance list, the marks, and the rows behind them.
	ListStaff() ([]Staff, error)
	StaffByID(id string) (Staff, error)
	CreateStaff(s Staff) (Staff, error)
	UpdateStaff(id, name, phone string, active bool, code string, requireCode bool) (Staff, error)
	DeleteStaff(id string) error
	GetAttSettings() (AttSettings, error)
	SaveAttSettings(a AttSettings) (AttSettings, error)
	AttendanceDay(day string) ([]Attendance, error)
	AttendanceMonth(month string) ([]Attendance, error)
	// MarkAttendance stores «حاضر» or «انصراف». When that mark is already
	// there it returns the stored row with errAlready and writes nothing.
	MarkAttendance(staff Staff, day, kind string, m AttMark, outside bool, dist float64) (Attendance, error)
	DeleteAttendance(id string) error

	ListTracking() ([]Tracking, error)
	CreateTracking(t Tracking) (Tracking, error)
	UpdateTracking(id, assigneeID, assignee, name string) (Tracking, error)
	SetTrackingStage(id, stage string, done bool) (Tracking, error)
	DeleteTracking(id string) error
	// CarryOver moves every unfinished task that is behind up to today and
	// returns how many moved. It runs on every page load, so a day nobody
	// opened is caught up on the next visit.
	CarryOver(today string) (int, error)
	// SetStep flips one of the two file switches: مكتب or مجلس.
	SetStep(id, step string, on bool) (Task, error)
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// clampProgress keeps a percentage on the ten-point scale the cards use.
func clampProgress(p int) int {
	if p <= 0 {
		return 0
	}
	if p >= 100 {
		return 100
	}
	return ((p + 5) / 10) * 10
}

func cleanTask(t *Task) {
	t.Title = strings.TrimSpace(t.Title)
	t.Details = strings.TrimSpace(t.Details)
	t.Start = strings.TrimSpace(t.Start)
	t.End = strings.TrimSpace(t.End)
	t.TxNo = strings.TrimSpace(t.TxNo)
	t.NationalID = strings.TrimSpace(t.NationalID)
	t.Phone = strings.TrimSpace(t.Phone)
	t.Inquiry = strings.TrimSpace(t.Inquiry)
	if len([]rune(t.Inquiry)) > 2000 {
		t.Inquiry = string([]rune(t.Inquiry)[:2000])
	}
}

// digitsOnly and plainRef keep the three numbers on a نماذج 8 file to what a
// number can hold, so a copied value is never a sentence.
func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func plainRef(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z',
			r == '-', r == '/', r == '.':
		default:
			return false
		}
	}
	return true
}

func validateTask(t *Task) string {
	if t.AssigneeID == "" {
		return "اختر الموظف المسؤول عن المهمة"
	}
	if t.Title == "" {
		return "اسم المهمة مطلوب"
	}
	if t.Start == "" || t.End == "" {
		return "تاريخا البداية والنهاية مطلوبان"
	}
	if _, err := time.Parse("2006-01-02", t.Start); err != nil {
		return "تاريخ البداية غير صحيح"
	}
	if _, err := time.Parse("2006-01-02", t.End); err != nil {
		return "تاريخ النهاية غير صحيح"
	}
	if t.End < t.Start {
		return "يجب أن يكون تاريخ النهاية بعد تاريخ البداية"
	}
	if t.ServiceNo != "" && !plainRef(t.ServiceNo) {
		return "رقم الخدمة يكون أرقام أو حروف إنجليزية فقط"
	}
	if t.Board == BoardNileForms80 {
		if !plainRef(t.TxNo) {
			return "رقم المعاملة يكون أرقام أو حروف إنجليزية فقط"
		}
		if !digitsOnly(t.NationalID) {
			return "الرقم القومي يكون أرقام فقط"
		}
		if !digitsOnly(t.Phone) {
			return "رقم التليفون يكون أرقام فقط"
		}
	}
	return ""
}
