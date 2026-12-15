package main

// استعلام تلقائي من بوابة خدمات المحليات (lgs.gov.eg).
//
// The portal's own page does exactly this, and we do the same two calls from the
// server because the browser cannot cross origins:
//   POST  {base}INSTANCES/GetInstancesSearch       {"serviceID","nationalID"} -> [ {Id, ...} ]
//   GET   {base}INSTANCES/GetInstancesSteps/{Id}   -> [ step, step, ... ]
// Both are no-token endpoints. Nothing is written when the portal does not
// answer with a record.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

const portalBaseURL = "https://lgs.gov.eg/api-app/api/"

var portalClient = &http.Client{Timeout: 15 * time.Second}

type portalOutcome struct {
	RecordID string
	Record   map[string]any
	Steps    []map[string]any
}

// portalErr separates what went wrong so the page can say it in plain Arabic.
type portalErr struct {
	Kind string // "unreachable", "notfound", "badanswer"
	Msg  string
	Err  error
}

func (e *portalErr) Error() string {
	if e.Err != nil {
		return e.Kind + ": " + e.Err.Error()
	}
	return e.Kind + ": " + e.Msg
}

func portalRequest(method, url string, body any) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "NILE-TASK/1.0 (office records; one query per tap)")
	resp, err := portalClient.Do(req)
	if err != nil {
		return 0, nil, &portalErr{Kind: "unreachable", Err: err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, &portalErr{Kind: "unreachable", Err: err}
	}
	return resp.StatusCode, raw, nil
}

// lookupPortal runs the two calls and returns the record with its steps.
func lookupPortal(serviceID, nationalID string) (portalOutcome, error) {
	status, raw, err := portalRequest("POST", portalBaseURL+"INSTANCES/GetInstancesSearch",
		map[string]string{"serviceID": serviceID, "nationalID": nationalID})
	if err != nil {
		return portalOutcome{}, err
	}
	switch {
	case status == http.StatusNotFound:
		// the portal answers an empty 404 for a number pair it has no record for
		return portalOutcome{}, &portalErr{Kind: "notfound"}
	case status < 200 || status > 299:
		return portalOutcome{}, &portalErr{Kind: "badanswer",
			Msg: fmt.Sprintf("البوابة ردّت بحالة %d", status)}
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return portalOutcome{}, &portalErr{Kind: "badanswer", Msg: "رد البوابة مش مفهوم", Err: err}
	}
	if len(rows) == 0 {
		return portalOutcome{}, &portalErr{Kind: "notfound"}
	}
	out := portalOutcome{Record: rows[0]}
	out.RecordID = anyString(rows[0], "Id", "ID", "id")
	if out.RecordID == "" {
		return portalOutcome{}, &portalErr{Kind: "badanswer", Msg: "البوابة مبعتتش رقم المعاملة"}
	}
	st, sraw, err := portalRequest("GET", portalBaseURL+"INSTANCES/GetInstancesSteps/"+out.RecordID, nil)
	if err != nil {
		return out, err
	}
	if st >= 200 && st <= 299 {
		var steps []map[string]any
		if err := json.Unmarshal(sraw, &steps); err == nil {
			out.Steps = steps
		}
	}
	return out, nil
}

// anyString finds the first non-empty value among the given keys, ignoring case.
func anyString(m map[string]any, keys ...string) string {
	for _, want := range keys {
		for k, v := range m {
			if !strings.EqualFold(k, want) {
				continue
			}
			switch t := v.(type) {
			case string:
				if strings.TrimSpace(t) != "" {
					return strings.TrimSpace(t)
				}
			case float64:
				return fmt.Sprintf("%.0f", t)
			}
		}
	}
	return ""
}

// portalText turns the portal's answer into the line we keep in the history.
func portalText(o portalOutcome, serviceID string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "استعلام البوابة — رقم الخدمة %s", serviceID)
	if name := anyString(o.Record, "ServiceName", "Service", "Name"); name != "" {
		fmt.Fprintf(&b, " (%s)", name)
	}
	b.WriteString("\n")
	if st := anyString(o.Record, "StatusName", "Status", "CurrentStatus", "RequestStatus"); st != "" {
		fmt.Fprintf(&b, "الحالة: %s\n", st)
	}
	for i, s := range o.Steps {
		name := anyString(s, "StepName", "Name", "Step", "StatusName")
		status := anyString(s, "StatusName", "Status", "StepStatus")
		date := anyString(s, "Date", "StepDate", "CreatedDate", "ActionDate", "InsertDate")
		line := strings.TrimSpace(strings.Join(nonEmpty(name, status, date), " — "))
		if line == "" {
			continue
		}
		fmt.Fprintf(&b, "%d) %s\n", i+1, line)
	}
	text := strings.TrimSpace(b.String())
	if len([]rune(text)) > maxInquiryLen {
		text = string([]rune(text)[:maxInquiryLen])
	}
	return text
}

func nonEmpty(parts ...string) []string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

/* ------------------------------ handler ------------------------------ */

// handlePortalInquiry asks the portal for this record's own numbers and, when it
// answers with a record, appends the answer to the record's inquiry history.
func (a *app) handlePortalInquiry(w http.ResponseWriter, r *http.Request) {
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
		fail(w, http.StatusBadRequest, "الاستعلام التلقائي خاص بنماذج 8")
		return
	}
	if !a.canTouchInquiry(me, t) {
		fail(w, http.StatusForbidden, "هذا النموذج ليس مسندًا إليك")
		return
	}
	serviceID := strings.TrimSpace(t.TxNo)
	nationalID := strings.TrimSpace(t.NationalID)
	if serviceID == "" || nationalID == "" {
		fail(w, http.StatusBadRequest, "اكتب رقم المعاملة والرقم القومي الأول، والاستعلام هيشتغل لوحده")
		return
	}
	if !digitsOnly(nationalID) || len(nationalID) != 14 {
		fail(w, http.StatusBadRequest, "الرقم القومي لازم يكون ١٤ رقم")
		return
	}

	out, err := lookupPortal(serviceID, nationalID)
	if err != nil {
		var pe *portalErr
		if errors.As(err, &pe) {
			switch pe.Kind {
			case "notfound":
				fail(w, http.StatusNotFound, "البوابة مردّت إن مفيش معاملة بالأرقام دي. راجع رقم المعاملة والرقم القومي.")
				return
			case "unreachable":
				log.Printf("portal unreachable: %v", pe.Err)
				fail(w, http.StatusBadGateway, "مش قادر أوصل لبوابة المحليات من السيرفر دلوقتي. جرّب تاني بعد شوية.")
				return
			default:
				log.Printf("portal bad answer: %v", pe.Err)
				fail(w, http.StatusBadGateway, "البوابة ردّت برد مش مفهوم، فمفيش حاجة اتسجلت. جرّب تاني.")
				return
			}
		}
		log.Printf("portal error: %v", err)
		fail(w, http.StatusBadGateway, "حصلت مشكلة في الاستعلام، ومفيش حاجة اتسجلت.")
		return
	}

	now := time.Now()
	text := portalText(out, serviceID)
	saved, err := a.store.CreateInquiry(Inquiry{
		ID: newID(), TaskID: t.ID, Text: text, Day: a.today(), Author: me.Name,
		Source: "portal", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		fail(w, http.StatusInternalServerError, "البوابة ردّت، لكن تعذّر حفظ النتيجة")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entry":  saved,
		"record": out.Record,
		"steps":  out.Steps,
	})
}
