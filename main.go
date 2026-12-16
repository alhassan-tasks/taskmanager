package main

import (
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

//go:embed web
var webFS embed.FS

type app struct {
	store  Store
	jobs   JobStore
	cairo  *time.Location
	rl     *rateLimiter
	secure bool

	// NILE SAVE: limits for the /downloader page probe.
	probeRL     *rateLimiter
	attRL       *rateLimiter // marks per address on the attendance screen
	probeGlobal *rateLimiter
	probeSem    chan struct{}
	// helperRL caps the office program's calls per address, so a wrong token
	// cannot be guessed at speed
	helperRL *rateLimiter
}

// logWriter remembers the status code and the Arabic error message a handler
// sent, so one log line can say what went wrong.
type logWriter struct {
	http.ResponseWriter
	status int
	errMsg string
}

func (w *logWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *logWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.status >= 400 && w.errMsg == "" {
		var m map[string]any
		if json.Unmarshal(b, &m) == nil {
			if s, ok := m["error"].(string); ok {
				w.errMsg = s
			}
		}
	}
	return w.ResponseWriter.Write(b)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "البيانات غير مقروءة")
		return false
	}
	return true
}

/* ------------------------------ sessions ------------------------------ */

func (a *app) setSession(w http.ResponseWriter, userID string) error {
	tok := newToken()
	err := a.store.CreateSession(Session{
		TokenHash: tokenHash(tok),
		UserID:    userID,
		ExpiresAt: time.Now().Add(sessionTTL),
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   a.secure,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	return nil
}

func (a *app) currentUser(r *http.Request) (User, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return User{}, false
	}
	u, err := a.store.SessionUser(tokenHash(c.Value), time.Now())
	if err != nil {
		return User{}, false
	}
	return u, true
}

func (a *app) requireUser(w http.ResponseWriter, r *http.Request) (User, bool) {
	u, ok := a.currentUser(r)
	if !ok {
		fail(w, http.StatusUnauthorized, "يجب تسجيل الدخول أولًا")
		return User{}, false
	}
	return u, true
}

func (a *app) requireManager(w http.ResponseWriter, r *http.Request) (User, bool) {
	u, ok := a.requireUser(w, r)
	if !ok {
		return User{}, false
	}
	if u.Role != RoleManager {
		fail(w, http.StatusForbidden, "هذه الصفحة للمدير فقط")
		return User{}, false
	}
	return u, true
}

/* ------------------------------ handlers ------------------------------ */

func (a *app) handleMe(w http.ResponseWriter, r *http.Request) {
	n, err := a.store.CountUsers()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	u, ok := a.currentUser(r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"needsSetup": n == 0, "user": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"needsSetup": false, "user": publicUser(u, true)})
}

func publicUser(u User, withEmail bool) map[string]any {
	m := map[string]any{"id": u.ID, "name": u.Name, "role": u.Role, "active": u.Active}
	if withEmail {
		m["email"] = u.Email
	}
	return m
}

func (a *app) handleSetup(w http.ResponseWriter, r *http.Request) {
	n, err := a.store.CountUsers()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if n > 0 {
		fail(w, http.StatusForbidden, "تم إعداد البرنامج مسبقًا، سجّل الدخول بحساب المدير")
		return
	}
	var in struct{ Name, Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = normalizeEmail(in.Email)
	if in.Name == "" || !strings.Contains(in.Email, "@") || len(in.Password) < 8 {
		fail(w, http.StatusBadRequest, "أدخل الاسم وبريدًا إلكترونيًا صحيحًا وكلمة مرور من ثمانية أحرف على الأقل")
		return
	}
	u := User{ID: newID(), Name: in.Name, Email: in.Email, Role: RoleManager, Active: true, CreatedAt: time.Now()}
	if err := a.store.CreateUser(u, hashPassword(in.Password)); err != nil {
		if errors.Is(err, errEmailUse) {
			fail(w, http.StatusConflict, "هذا البريد الإلكتروني مستخدم")
			return
		}
		fail(w, http.StatusInternalServerError, "تعذّر إنشاء الحساب")
		return
	}
	if err := a.setSession(w, u.ID); err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر فتح جلسة الدخول")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": publicUser(u, true)})
}

func (a *app) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	key := clientIP(r) + "|" + normalizeEmail(in.Email)
	if !a.rl.allow(key) {
		fail(w, http.StatusTooManyRequests, "محاولات كثيرة، انتظر ربع ساعة ثم حاول مجددًا")
		return
	}
	u, hash, err := a.store.UserByEmail(normalizeEmail(in.Email))
	if err != nil || !verifyPassword(in.Password, hash) {
		a.rl.fail(key)
		fail(w, http.StatusUnauthorized, "البريد الإلكتروني أو كلمة المرور غير صحيحة")
		return
	}
	if !u.Active {
		fail(w, http.StatusForbidden, "هذا الحساب موقوف، تواصل مع المدير")
		return
	}
	a.rl.clear(key)
	if err := a.setSession(w, u.ID); err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر فتح جلسة الدخول")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": publicUser(u, true)})
}

func (a *app) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		_ = a.store.DeleteSession(tokenHash(c.Value))
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: a.secure,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) handleState(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	today := a.today()
	// Every page load catches the board up, so days nobody opened are not lost.
	// A failure here must not take the board down with it: the tasks are still
	// readable, so it is logged and the page is served.
	moved, err := a.store.CarryOver(today)
	if err != nil {
		log.Printf("carry-over %s failed: %v", today, err)
		moved = 0
	}
	day := r.URL.Query().Get("day")
	if !validDay(day) {
		day = today
	}
	board := boardParam(r)
	all, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	tasks := make([]Task, 0, len(all))
	for _, t := range all {
		if taskBoard(t) == board && t.OnDay(day) {
			tasks = append(tasks, t)
		}
	}
	counts, err := a.store.NotesCount()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	for i := range tasks {
		// a task's notes belong to its manager and to the person it is assigned to
		if me.Role == RoleManager || tasks[i].AssigneeID == me.ID {
			tasks[i].NotesCount = counts[tasks[i].ID]
		}
	}
	// نتيجة الاستعلام travels with the files on the page, so the card needs no
	// second request. Only the manager and the person the file belongs to see it.
	allInq, err := a.store.ListInquiries()
	if err != nil {
		log.Printf("inquiries: %v", err)
		allInq = nil
	}
	visible := map[string]bool{}
	for i := range tasks {
		if me.Role == RoleManager || tasks[i].AssigneeID == me.ID {
			visible[tasks[i].ID] = true
		}
	}
	inquiries := make([]Inquiry, 0, len(allInq))
	for _, q := range allInq {
		if visible[q.TaskID] {
			inquiries = append(inquiries, q)
		}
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
		"me":        publicUser(me, true),
		"users":     people,
		"tasks":     tasks,
		"inquiries": inquiries,
		"jobs":      a.jobsFor(visible),
		"day":       day,
		"today":     today,
		"carried":   moved,
		"board":     board,
		"isManager": isManager,
	})
}

// taskBoard reads the board a task lives on; rows written before the board
// column existed belong to the employees' board.
func taskBoard(t Task) string {
	switch t.Board {
	case BoardCases, BoardLicenses, BoardLegal,
		BoardNileImportant, BoardNileReady, BoardNileApproved, BoardNileForms80:
		return t.Board
	}
	return BoardTasks
}

// boardParam reads ?board=, defaulting to the employees' board.
func boardParam(r *http.Request) string {
	switch r.URL.Query().Get("board") {
	case BoardCases, BoardLicenses, BoardLegal,
		BoardNileImportant, BoardNileReady, BoardNileApproved, BoardNileForms80:
		return r.URL.Query().Get("board")
	}
	return BoardTasks
}

// today is the office day, always Egypt time, so every device agrees.
func (a *app) today() string { return time.Now().In(a.cairo).Format("2006-01-02") }

func validDay(d string) bool {
	if d == "" {
		return false
	}
	_, err := time.Parse("2006-01-02", d)
	return err == nil
}

// taskInput is what the form posts. Progress is a pointer so a request that
// does not mention it leaves the stored percentage alone: the «+ يوم» button
// and older pages send the other fields only.
type taskInput struct {
	AssigneeID string `json:"assigneeId"`
	Title      string `json:"title"`
	Details    string `json:"details"`
	Start      string `json:"start"`
	End        string `json:"end"`
	Day        string `json:"day"`
	Board      string `json:"board"`
	TxNo       string `json:"txNo"`
	ServiceNo  string `json:"serviceNo"`
	NationalID string `json:"nationalId"`
	Phone      string `json:"phone"`
	Inquiry    string `json:"inquiry"`
	Progress   *int   `json:"progress"`
	// OpID identifies one save attempt from the page. A retry after a dropped
	// connection reuses it, so the server answers with the row it already made
	// instead of adding a second one.
	OpID string `json:"opId"`
	// Rev is the version the page had on screen. A save built on an older copy
	// is refused rather than allowed to overwrite a newer one.
	Rev *int `json:"rev"`
}

func (in taskInput) task() Task {
	return Task{
		AssigneeID: in.AssigneeID, Title: in.Title, Details: in.Details,
		Start: in.Start, End: in.End, Day: in.Day, Board: in.Board,
		TxNo: in.TxNo, ServiceNo: in.ServiceNo, NationalID: in.NationalID, Phone: in.Phone, Inquiry: in.Inquiry,
	}
}

// handleTaskStep flips one of a file's two switches: مكتب (reached the office)
// or مجلس (reached the council). Each is independent of the other.
func (a *app) handleTaskStep(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	t, err := a.findTask(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "الملف غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if !isFileBoard(taskBoard(*t)) {
		fail(w, http.StatusBadRequest, "خطوات الملف خاصة بأقسام مكتب النيل")
		return
	}
	if me.Role != RoleManager && t.AssigneeID != me.ID {
		fail(w, http.StatusForbidden, "هذا الملف ليس مسندًا إليك")
		return
	}
	var in struct {
		Step string `json:"step"`
		On   bool   `json:"on"`
	}
	if !decode(w, r, &in) {
		return
	}
	step := strings.TrimSpace(in.Step)
	if step != "office" && step != "council" {
		fail(w, http.StatusBadRequest, "الخطوة لازم تكون المكتب أو المجلس")
		return
	}
	saved, err := a.store.SetStep(t.ID, step, in.On)
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ حالة الملف")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	var in taskInput
	if !decode(w, r, &in) {
		return
	}
	form := in.task()
	cleanTask(&form)
	records := isSimpleBoard(taskBoard(form))
	if records {
		// a record or a file is dated the day it is entered: no start, no end,
		// no percentage, so the page it lands on is the day he typed it
		day := form.Day
		if !validDay(day) {
			day = a.today()
		}
		form.Day, form.Start, form.End = day, day, day
	}
	if msg := validateTask(&form); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	assignee, err := a.store.UserByID(form.AssigneeID)
	if err != nil {
		fail(w, http.StatusBadRequest, "هذا الموظف غير موجود")
		return
	}
	now := time.Now()
	day := form.Day
	if !validDay(day) {
		day = a.today()
	}
	progress := 0
	if in.Progress != nil && !records {
		progress = clampProgress(*in.Progress)
	}
	t := Task{
		ID: newID(), Board: taskBoard(form), AssigneeID: assignee.ID, Assignee: assignee.Name,
		Title: form.Title, Details: form.Details, Start: form.Start, End: form.End,
		Day: day, CurrentDay: day, Progress: progress,
		TxNo: form.TxNo, ServiceNo: form.ServiceNo, NationalID: form.NationalID, Phone: form.Phone, Inquiry: form.Inquiry,
		CreatedAt: now, UpdatedAt: now, CreatedBy: me.ID, OpID: in.OpID,
	}
	saved, err := a.store.CreateTask(t)
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ المهمة")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	tasks, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	var cur *Task
	for i := range tasks {
		if tasks[i].ID == id {
			cur = &tasks[i]
			break
		}
	}
	if cur == nil {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	var in taskInput
	if !decode(w, r, &in) {
		return
	}
	form := in.task()
	cleanTask(&form)
	records := isSimpleBoard(taskBoard(form))
	if records {
		// an edit never moves a record to another day and never asks for dates
		form.Day, form.Start, form.End = cur.Day, cur.Day, cur.Day
	}
	if msg := validateTask(&form); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	assignee, err := a.store.UserByID(form.AssigneeID)
	if err != nil {
		fail(w, http.StatusBadRequest, "هذا الموظف غير موجود")
		return
	}
	cur.AssigneeID = assignee.ID
	cur.Assignee = assignee.Name
	cur.Title = form.Title
	cur.Details = form.Details
	cur.Start = form.Start
	cur.End = form.End
	// the four نماذج 8 fields are written only from that board, so a page that
	// does not carry them can never blank a number he already saved
	if taskBoard(form) == BoardNileForms80 {
		cur.TxNo = form.TxNo
		cur.ServiceNo = form.ServiceNo
		cur.NationalID = form.NationalID
		cur.Phone = form.Phone
		cur.Inquiry = form.Inquiry
	}
	if in.Progress != nil && !records {
		cur.Progress = clampProgress(*in.Progress)
	}
	cur.UpdatedAt = time.Now()
	expectRev := -1
	if in.Rev != nil {
		expectRev = *in.Rev
	}
	saved, err := a.store.UpdateTask(*cur, expectRev)
	if errors.Is(err, errConflict) {
		a.conflict(w, id, "عُدّل هذا البند من جهاز آخر بعد أن فتحت النموذج. حدّثنا البيانات، راجعها ثم احفظ مجددًا.")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ التعديل")
		return
	}
	// the percentage owns the done flag, so an edit to 100 finishes the task;
	// a نماذج 8 record has no percentage to move it
	if records {
		writeJSON(w, http.StatusOK, saved)
		return
	}
	if saved.Progress >= 100 && !saved.Done {
		saved, err = a.store.SetDone(saved.ID, true, a.today())
	} else if saved.Progress < 100 && saved.Done {
		saved, err = a.store.SetDone(saved.ID, false, a.today())
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ التعديل")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// conflict answers a save that lost a race: the row changed since the page
// read it. The current row travels with the answer so the page can show it
// instead of guessing.
func (a *app) conflict(w http.ResponseWriter, id, msg string) {
	tasks, err := a.store.ListTasks()
	body := map[string]any{"error": msg}
	if err == nil {
		for _, t := range tasks {
			if t.ID == id {
				body["task"] = t
				break
			}
		}
	}
	writeJSON(w, http.StatusConflict, body)
}

func (a *app) handleDone(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Done bool `json:"done"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	tasks, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	var cur *Task
	for i := range tasks {
		if tasks[i].ID == id {
			cur = &tasks[i]
			break
		}
	}
	if cur == nil {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if me.Role != RoleManager && cur.AssigneeID != me.ID {
		fail(w, http.StatusForbidden, "هذه المهمة ليست مسندة إليك")
		return
	}
	saved, err := a.store.SetDone(id, in.Done, a.today())
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحفظ")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleProgress moves a task along the ten-point scale: the «+10%» and
// «تم 100%» buttons post here. Reaching 100 marks it done, exactly like
// «تسجيل الإنجاز», and stepping back down below 100 opens it again.
func (a *app) handleProgress(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Progress int `json:"progress"`
		// From is the percentage the page was showing. When it no longer matches,
		// another device moved it and this press is refused instead of jumping
		// the number to the wrong place.
		From *int `json:"from"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	tasks, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	var cur *Task
	for i := range tasks {
		if tasks[i].ID == id {
			cur = &tasks[i]
			break
		}
	}
	if cur == nil {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if me.Role != RoleManager && cur.AssigneeID != me.ID {
		fail(w, http.StatusForbidden, "هذه المهمة ليست مسندة إليك")
		return
	}
	from := -1
	if in.From != nil {
		from = *in.From
	}
	saved, err := a.store.SetProgressFrom(id, from, clampProgress(in.Progress), a.today())
	if errors.Is(err, errConflict) {
		a.conflict(w, id, "تغيّرت نسبة الإنجاز من جهاز آخر. حدّثنا البيانات، راجعها ثم اضغط الزر مجددًا.")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ نسبة الإنجاز")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleTaskStage flips one of the three papers a reconciliation card carries:
// الزراعة، إفادة مجلس قروي، التتبع الزمني. Only that one column moves.
func (a *app) handleTaskStage(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var in struct {
		Stage string `json:"stage"`
		Done  bool   `json:"done"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Stage != "plant" && in.Stage != "council" && in.Stage != "track" {
		fail(w, http.StatusBadRequest, "مرحلة غير معروفة")
		return
	}
	id := r.PathValue("id")
	cur, err := a.findTask(id)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	if me.Role != RoleManager && cur.AssigneeID != me.ID {
		fail(w, http.StatusForbidden, "هذه المهمة ليست مسندة إليك")
		return
	}
	saved, err := a.store.SetTaskStage(id, in.Stage, in.Done)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ الحالة")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// handleExtend pushes the deadline one day further. It is its own small write
// instead of a full edit, so pressing «+ يوم» on a card can never overwrite a
// percentage or a title that changed since the card was drawn.
func (a *app) handleExtend(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	tasks, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	var cur *Task
	for i := range tasks {
		if tasks[i].ID == id {
			cur = &tasks[i]
			break
		}
	}
	if cur == nil {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if me.Role != RoleManager && cur.AssigneeID != me.ID {
		fail(w, http.StatusForbidden, "هذه المهمة ليست مسندة إليك")
		return
	}
	var in struct {
		From string `json:"from"`
	}
	if !decode(w, r, &in) {
		return
	}
	saved, err := a.store.ExtendEnd(id, strings.TrimSpace(in.From), a.today())
	if errors.Is(err, errConflict) {
		a.conflict(w, id, "تغيّر موعد هذا البند من جهاز آخر. حدّثنا البيانات، راجعها ثم أعد المحاولة.")
		return
	}
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر تأجيل الموعد")
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *app) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	err := a.store.DeleteTask(r.PathValue("id"))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المهمة غير موجودة")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحذف")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (a *app) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	var in struct {
		Name, Email, Password, Role string
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = normalizeEmail(in.Email)
	if in.Role != RoleManager {
		in.Role = RoleEmployee
	}
	if in.Name == "" || !strings.Contains(in.Email, "@") || len(in.Password) < 8 {
		fail(w, http.StatusBadRequest, "أدخل الاسم وبريدًا إلكترونيًا صحيحًا وكلمة مرور من ثمانية أحرف على الأقل")
		return
	}
	u := User{ID: newID(), Name: in.Name, Email: in.Email, Role: in.Role, Active: true, CreatedAt: time.Now()}
	if err := a.store.CreateUser(u, hashPassword(in.Password)); err != nil {
		if errors.Is(err, errEmailUse) {
			fail(w, http.StatusConflict, "هذا البريد الإلكتروني مستخدم بالفعل")
			return
		}
		fail(w, http.StatusInternalServerError, "تعذّر إنشاء الحساب")
		return
	}
	writeJSON(w, http.StatusOK, publicUser(u, true))
}

func (a *app) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	_, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	var in struct{ Password string }
	if !decode(w, r, &in) {
		return
	}
	if len(in.Password) < 8 {
		fail(w, http.StatusBadRequest, "يجب ألا تقل كلمة المرور عن ثمانية أحرف")
		return
	}
	err := a.store.SetPassword(r.PathValue("id"), hashPassword(in.Password))
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المستخدم غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر تغيير كلمة المرور")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) handleSetActive(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireManager(w, r)
	if !ok {
		return
	}
	var in struct {
		Active bool `json:"active"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	if id == me.ID {
		fail(w, http.StatusBadRequest, "لا يمكنك إيقاف حسابك بنفسك")
		return
	}
	err := a.store.SetActive(id, in.Active)
	if errors.Is(err, errNotFound) {
		fail(w, http.StatusNotFound, "المستخدم غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر الحفظ")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) handleMyPassword(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	var in struct{ Current, New string }
	if !decode(w, r, &in) {
		return
	}
	_, hash, err := a.store.UserByEmail(me.Email)
	if err != nil || !verifyPassword(in.Current, hash) {
		fail(w, http.StatusBadRequest, "كلمة المرور الحالية غير صحيحة")
		return
	}
	if len(in.New) < 8 {
		fail(w, http.StatusBadRequest, "يجب ألا تقل كلمة المرور الجديدة عن ثمانية أحرف")
		return
	}
	if err := a.store.SetPassword(me.ID, hashPassword(in.New)); err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر حفظ كلمة المرور")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleReport lists every task that was alive during a month, for the monthly
// review: what was done, what was not, and the counts.
func (a *app) handleReport(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireUser(w, r); !ok {
		return
	}
	month := r.URL.Query().Get("month")
	if len(month) != 7 || month[4] != '-' {
		month = a.today()[:7]
	}
	first, err := time.Parse("2006-01", month)
	if err != nil {
		fail(w, http.StatusBadRequest, "الشهر غير صحيح")
		return
	}
	start := first.Format("2006-01-02")
	end := first.AddDate(0, 1, -1).Format("2006-01-02")
	if _, err := a.store.CarryOver(a.today()); err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	all, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	rows := make([]Task, 0, len(all))
	for _, t := range all {
		// the monthly report covers the employees' board; التصالحات is its own list
		if taskBoard(t) == BoardTasks && t.Day <= end && t.CurrentDay >= start {
			rows = append(rows, t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"month": month, "from": start, "to": end, "tasks": rows, "today": a.today(),
	})
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	return r.RemoteAddr
}

/* ------------------------------ wiring ------------------------------ */

func main() {
	var (
		addr     = flag.String("addr", "", "listen address, default :$PORT or :8080")
		dataFile = flag.String("data", "", "JSON file used when DATABASE_URL is not set (default $DATA_FILE or data/app.json)")
	)
	flag.Parse()

	if *dataFile == "" {
		*dataFile = os.Getenv("DATA_FILE")
	}
	if *dataFile == "" {
		*dataFile = "data/app.json"
	}

	cairo, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		cairo = time.FixedZone("EET", 2*3600)
	}

	var store Store
	dsn := os.Getenv("DATABASE_URL")
	if dsn != "" {
		pg, err := newPGStore(dsn)
		if err != nil {
			log.Fatalf("database: %v", err)
		}
		store = pg
	} else {
		fsStore, err := newFileStore(*dataFile)
		if err != nil {
			log.Fatalf("data file: %v", err)
		}
		store = fsStore
	}
	log.Printf("store: %s", store.Kind())

	var jobs JobStore
	if pg, ok := store.(*pgStore); ok {
		if _, err := pg.db.Exec(jobsSchemaSQL); err != nil {
			log.Fatalf("jobs schema: %v", err)
		}
		jobs = &pgJobs{db: pg.db}
	} else {
		fj, err := newFileJobs(*dataFile + ".jobs.json")
		if err != nil {
			log.Fatalf("jobs file: %v", err)
		}
		jobs = fj
	}

	if pg, ok := store.(*pgStore); ok {
		// one read of each shape the app depends on: if a column is missing this
		// says so at startup instead of surfacing as a 500 in the middle of his work
		for name, q := range map[string]string{
			"tasks":     `SELECT ` + taskColumns + ` FROM tasks LIMIT 0`,
			"inquiries": `SELECT ` + inquiryColumns + ` FROM task_inquiries LIMIT 0`,
			"jobs":      `SELECT ` + jobColumns + ` FROM inquiry_jobs LIMIT 0`,
		} {
			rows, err := pg.db.Query(q)
			if err != nil {
				log.Printf("schema check %s: %v", name, err)
				continue
			}
			rows.Close()
		}
		log.Printf("schema check done")
	}

	a := &app{
		store:       store,
		jobs:        jobs,
		cairo:       cairo,
		rl:          newRateLimiter(10, 15*time.Minute),
		secure:      os.Getenv("COOKIE_SECURE") == "1",
		probeRL:     newRateLimiter(30, time.Minute),
		attRL:       newRateLimiter(60, 10*time.Minute),
		probeGlobal: newRateLimiter(90, time.Minute),
		probeSem:    make(chan struct{}, 4),
		helperRL:    newRateLimiter(120, time.Minute),
	}

	mux := http.NewServeMux()
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	// The page must never run yesterday's code after a deploy: the shell and its
	// script are revalidated every load, so a new build shows up on his phone and
	// his PC without a manual cache clear.
	static := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/" || strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".css") {
			w.Header().Set("Cache-Control", "no-cache, must-revalidate")
		}
		static.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /downloader/api/probe", a.handleProbe)

	mux.HandleFunc("GET /api/me", a.handleMe)
	mux.HandleFunc("POST /api/setup", a.handleSetup)
	mux.HandleFunc("POST /api/login", a.handleLogin)
	mux.HandleFunc("POST /api/logout", a.handleLogout)
	mux.HandleFunc("GET /api/state", a.handleState)
	mux.HandleFunc("GET /api/report", a.handleReport)
	mux.HandleFunc("GET /api/nile", a.handleNileSummary)
	mux.HandleFunc("POST /api/tasks", a.handleCreateTask)
	mux.HandleFunc("PUT /api/tasks/{id}", a.handleUpdateTask)
	mux.HandleFunc("POST /api/tasks/{id}/done", a.handleDone)
	mux.HandleFunc("POST /api/tasks/{id}/progress", a.handleProgress)
	mux.HandleFunc("POST /api/tasks/{id}/extend", a.handleExtend)
	mux.HandleFunc("POST /api/tasks/{id}/stage", a.handleTaskStage)
	mux.HandleFunc("POST /api/tasks/{id}/step", a.handleTaskStep)
	mux.HandleFunc("POST /api/tasks/{id}/job", a.handleTaskJobCreate)
	mux.HandleFunc("GET /api/helper/token", a.handleHelperToken)
	mux.HandleFunc("POST /api/helper/token", a.handleHelperToken)
	mux.HandleFunc("POST /api/helper/poll", a.handleHelperPoll)
	mux.HandleFunc("POST /api/helper/result", a.handleHelperResult)
	mux.HandleFunc("DELETE /api/tasks/{id}", a.handleDeleteTask)
	mux.HandleFunc("GET /api/tasks/{id}/notes", a.handleNotesList)
	mux.HandleFunc("POST /api/tasks/{id}/notes", a.handleNoteCreate)
	mux.HandleFunc("DELETE /api/notes/{id}", a.handleNoteDelete)
	mux.HandleFunc("POST /api/tasks/{id}/inquiries", a.handleInquiryCreate)
	mux.HandleFunc("PUT /api/inquiries/{id}", a.handleInquiryUpdate)
	mux.HandleFunc("DELETE /api/inquiries/{id}", a.handleInquiryDelete)
	mux.HandleFunc("POST /api/users", a.handleCreateUser)
	mux.HandleFunc("POST /api/users/{id}/password", a.handleResetPassword)
	mux.HandleFunc("POST /api/users/{id}/active", a.handleSetActive)
	mux.HandleFunc("POST /api/me/password", a.handleMyPassword)
	// الحضور: the attendance app, served at /attendance/ with its own API.
	mux.HandleFunc("GET /api/att/state", a.handleAttState)
	mux.HandleFunc("POST /api/att/staff", a.handleAttStaffCreate)
	mux.HandleFunc("PUT /api/att/staff/{id}", a.handleAttStaffUpdate)
	mux.HandleFunc("DELETE /api/att/staff/{id}", a.handleAttStaffDelete)
	mux.HandleFunc("POST /api/att/import", a.handleAttImport)
	mux.HandleFunc("PUT /api/att/settings", a.handleAttSettingsSave)
	mux.HandleFunc("POST /api/att/{id}/{kind}", a.handleAttMark)
	mux.HandleFunc("DELETE /api/att/{id}", a.handleAttDelete)

	mux.HandleFunc("GET /api/tracking", a.handleTrackingList)
	mux.HandleFunc("POST /api/tracking", a.handleTrackingCreate)
	mux.HandleFunc("PUT /api/tracking/{id}", a.handleTrackingUpdate)
	mux.HandleFunc("POST /api/tracking/{id}/stage", a.handleTrackingStage)
	mux.HandleFunc("DELETE /api/tracking/{id}", a.handleTrackingDelete)
	mux.HandleFunc("GET /healthz", handleHealthz)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if p := r.URL.Path; p == "/downloader" || strings.HasPrefix(p, "/downloader/") {
			w.Header().Set("Content-Security-Policy", downloaderCSP)
		}
		// A failed write has to leave a trace: without this line a 500 in the
		// logs is invisible and a bug like this one cannot be found again.
		start := time.Now()
		lw := &logWriter{ResponseWriter: w}
		mux.ServeHTTP(lw, r)
		dur := time.Since(start)
		if lw.status >= 500 || lw.status == http.StatusConflict || dur > 3*time.Second {
			log.Printf("%s %s -> %d in %s %s", r.Method, r.URL.Path, lw.status, dur.Round(time.Millisecond), lw.errMsg)
		}
	})

	go func() {
		for {
			time.Sleep(6 * time.Hour)
			_ = a.store.PruneSessions(time.Now())
		}
	}()

	listen := *addr
	if listen == "" {
		port := os.Getenv("PORT")
		if port == "" {
			port = "8080"
		}
		if _, err := strconv.Atoi(port); err != nil {
			log.Fatalf("bad PORT %q", port)
		}
		listen = ":" + port
	}
	log.Printf("listening on %s", listen)
	srv := &http.Server{
		Addr:              listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// A save that is slow because the free instance is waking up should
		// still finish: killing the response at 30s left the page unsure whether
		// the row was written.
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	// The listener is open before the keep-alive starts, so its first ping has
	// something to answer it.
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		log.Fatal(err)
	}
	startKeepAlive()
	if err := srv.Serve(ln); err != nil {
		log.Fatal(err)
	}
}
