package main

// مكتب النيل: the office's client files, in three lists — الهامة، الجاهزة
// للاعتماد، المعتمدة. Each one is an ordinary board (same card, notes,
// progress, dates), so the only thing this file adds is the count that the
// three icons show on the landing screen.

import (
	"net/http"
	"time"
)

// NileBoard is one of the three lists behind مكتب النيل.
type NileBoard struct {
	Board  string `json:"board"`
	Title  string `json:"title"`
	Total  int    `json:"total"`
	Done   int    `json:"done"`
	Late   int    `json:"late"`
	Active int    `json:"active"`
	Soon   int    `json:"soon"`
}

var nileBoards = []struct {
	Board string
	Title string
}{
	{BoardNileImportant, "الملفات الهامة"},
	{BoardNileReady, "الملفات الجاهزة للاعتماد"},
	{BoardNileApproved, "الملفات المعتمدة"},
	{BoardNileForms80, "نماذج 8"},
}

// handleNileSummary answers the three icons with how many files each holds.
func (a *app) handleNileSummary(w http.ResponseWriter, r *http.Request) {
	me, ok := a.requireUser(w, r)
	if !ok {
		return
	}
	all, err := a.store.ListTasks()
	if err != nil {
		fail(w, http.StatusInternalServerError, "حدثت مشكلة في قاعدة البيانات")
		return
	}
	today := a.today()
	out := make([]NileBoard, 0, len(nileBoards))
	for _, nb := range nileBoards {
		row := NileBoard{Board: nb.Board, Title: nb.Title}
		for _, t := range all {
			if taskBoard(t) != nb.Board {
				continue
			}
			if me.Role != RoleManager && t.AssigneeID != me.ID {
				continue // an employee sees his own files only
			}
			row.Total++
			switch {
			case t.Done:
				row.Done++
			case today > t.End:
				row.Late++
			case today < t.Start:
				row.Soon++
			default:
				row.Active++
			}
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"me":        publicUser(me, true),
		"isManager": me.Role == RoleManager,
		"today":     today,
		"boards":    out,
		"stamp":     time.Now().In(a.cairo).Format("15:04"),
	})
}
