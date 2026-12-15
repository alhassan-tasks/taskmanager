package main

// The server side of the office helper: the manager presses «استعلام» on a
// نماذج 8 record, a job lands in the queue, and the small program on his office
// PC asks the portal from inside Egypt and posts the answer back. Everything
// here is plain HTTP so the helper can be a tiny Go program with no framework.

import (
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

const (
	helperHeader  = "X-Helper-Token"
	helperBatch   = 10
	jobMaxTextLen = 4000
)

// handleTaskJobCreate queues one inquiry for the helper. One waiting job per
// record is enough: pressing the button again while it waits does nothing new.
func (a *app) handleTaskJobCreate(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if a.jobs == nil {
		fail(w, http.StatusServiceUnavailable, "طابور الاستعلام غير مفعّل على السيرفر")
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
	if taskBoard(*t) != BoardNileForms80 {
		fail(w, http.StatusBadRequest, "الاستعلام متاح في نماذج 8 فقط")
		return
	}
	if me.Role != RoleManager && t.AssigneeID != me.ID {
		fail(w, http.StatusForbidden, "هذا الملف ليس مسندًا إليك")
		return
	}
	txNo := strings.TrimSpace(t.TxNo)
	nid := strings.TrimSpace(t.NationalID)
	if txNo == "" || nid == "" {
		fail(w, http.StatusBadRequest, "لازم رقم المعاملة والرقم القومي قبل الاستعلام")
		return
	}
	latest, err := a.jobs.LatestByTask()
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر قراءة طابور الاستعلام")
		return
	}
	if j, ok := latest[t.ID]; ok && j.Waiting() {
		writeJSON(w, http.StatusOK, map[string]any{"job": j, "already": true})
		return
	}
	job := newJob(*t)
	if _, err := a.jobs.CreateJob(job); err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر إنشاء طلب الاستعلام")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job})
}

// handleHelperPoll hands the office program its next jobs. The token is the
// only thing that lets a caller in here.
func (a *app) handleHelperPoll(w http.ResponseWriter, r *http.Request) {
	if a.jobs == nil {
		fail(w, http.StatusServiceUnavailable, "طابور الاستعلام غير مفعّل")
		return
	}
	if a.helperRL != nil && !a.helperRL.allow(clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "محاولات كثيرة على الطابور")
		return
	}
	if !a.helperTokenOK(r) {
		fail(w, http.StatusUnauthorized, "التوكن غير صحيح")
		return
	}
	now := time.Now().UTC()
	if _, err := a.jobs.ExpireStale(now); err != nil {
		log.Printf("expire jobs: %v", err)
	}
	pending, err := a.jobs.PendingJobs(now, helperBatch)
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر قراءة طابور الاستعلام")
		return
	}
	out := make([]Job, 0, len(pending))
	for _, j := range pending {
		claimed, err := a.jobs.ClaimJob(j.ID, now)
		if err != nil {
			continue
		}
		out = append(out, claimed)
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": out, "at": now})
}

// handleHelperResult writes the portal's answer into the record as a نتيجة
// استعلام entry, dated today, then closes the job.
func (a *app) handleHelperResult(w http.ResponseWriter, r *http.Request) {
	if a.jobs == nil {
		fail(w, http.StatusServiceUnavailable, "طابور الاستعلام غير مفعّل")
		return
	}
	if a.helperRL != nil && !a.helperRL.allow(clientIP(r)) {
		fail(w, http.StatusTooManyRequests, "محاولات كثيرة على الطابور")
		return
	}
	if !a.helperTokenOK(r) {
		fail(w, http.StatusUnauthorized, "التوكن غير صحيح")
		return
	}
	var in struct {
		JobID     string `json:"jobId"`
		OK        bool   `json:"ok"`
		Text      string `json:"text"`
		Error     string `json:"error"`
		UsedService string `json:"usedService"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.JobID) == "" {
		fail(w, http.StatusBadRequest, "طلب غير مكتمل")
		return
	}
	job, err := a.jobs.JobByID(in.JobID)
	if errors.Is(err, errNoJob) {
		fail(w, http.StatusNotFound, "طلب الاستعلام غير موجود")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر قراءة طلب الاستعلام")
		return
	}
	now := time.Now().UTC()
	if job.Status == jobDone {
		// a helper that retried after a dropped answer must not write the same
		// result into the record twice
		writeJSON(w, http.StatusOK, map[string]any{"saved": false, "already": true, "job": job})
		return
	}
	if !in.OK {
		msg := strings.TrimSpace(in.Error)
		if msg == "" {
			msg = "البوابة لم ترجع نتيجة"
		}
		if len([]rune(msg)) > jobMaxTextLen {
			msg = string([]rune(msg)[:jobMaxTextLen])
		}
		if _, err := a.jobs.FinishJob(job.ID, jobFailed, "", msg, in.UsedService, now); err != nil {
			fail(w, http.StatusInternalServerError, "تعذّر إغلاق طلب الاستعلام")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"saved": false, "job": job})
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, http.StatusBadRequest, "النتيجة فاضية")
		return
	}
	if len([]rune(text)) > jobMaxTextLen {
		text = string([]rune(text)[:jobMaxTextLen])
	}
	// the answer may only land on the record this job was made for, and only
	// while that record still exists as a نماذج 8 record
	task, err := a.findTask(job.TaskID)
	if errors.Is(err, errNotFound) || (err == nil && taskBoard(*task) != BoardNileForms80) {
		_, _ = a.jobs.FinishJob(job.ID, jobFailed, "", "الملف صاحب الطلب اتشال أو اتنقل", in.UsedService, now)
		fail(w, http.StatusConflict, "الملف صاحب الطلب اتشال أو اتنقل")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر قراءة الملف")
		return
	}
	// the answer lands on the record as a normal, dated نتيجة استعلام entry
	entry, err := a.store.CreateInquiry(Inquiry{
		TaskID: job.TaskID,
		Text:   text,
		Day:    a.today(),
		Author: "البوابة",
		Source: "portal",
	})
	if err != nil {
		log.Printf("portal inquiry: %v", err)
		fail(w, http.StatusInternalServerError, "تعذّر حفظ نتيجة الاستعلام في الملف")
		return
	}
	if _, err := a.jobs.FinishJob(job.ID, jobDone, text, "", in.UsedService, now); err != nil {
		log.Printf("finish job: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "inquiry": entry})
}

// handleHelperToken reads or rotates the pairing token. Only the manager sees it.
func (a *app) handleHelperToken(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	if me.Role != RoleManager {
		fail(w, http.StatusForbidden, "التوكن للمدير فقط")
		return
	}
	if a.jobs == nil {
		fail(w, http.StatusServiceUnavailable, "طابور الاستعلام غير مفعّل")
		return
	}
	if r.Method == http.MethodPost {
		token := newJobToken()
		if err := a.jobs.SetToken(token); err != nil {
			fail(w, http.StatusInternalServerError, "تعذّر حفظ التوكن")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"token": token})
		return
	}
	token, err := a.jobs.GetToken()
	if err != nil {
		fail(w, http.StatusInternalServerError, "تعذّر قراءة التوكن")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

func (a *app) helperTokenOK(r *http.Request) bool {
	want, err := a.jobs.GetToken()
	if err != nil || want == "" {
		return false
	}
	got := strings.TrimSpace(r.Header.Get(helperHeader))
	if got == "" {
		got = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if got == "" || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// jobsFor hands the page the latest job of each visible record, so a card can
// say «جاري الاستعلام» without a second request.
func (a *app) jobsFor(visible map[string]bool) map[string]Job {
	out := map[string]Job{}
	if a.jobs == nil {
		return out
	}
	latest, err := a.jobs.LatestByTask()
	if err != nil {
		log.Printf("jobs: %v", err)
		return out
	}
	for taskID, j := range latest {
		if visible[taskID] {
			out[taskID] = j
		}
	}
	return out
}
