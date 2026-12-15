package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// fileStore keeps everything in one JSON file. It is what runs when no
// DATABASE_URL is set: trying the app on a laptop, or a single small server
// with a persistent disk. Same interface as the Postgres store.

type fileUser struct {
	User
	PassHash string `json:"passHash"`
}

type fileSession struct {
	TokenHash string    `json:"tokenHash"`
	UserID    string    `json:"userId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type fileData struct {
	Users       []fileUser    `json:"users"`
	Sessions    []fileSession `json:"sessions"`
	Tasks       []Task        `json:"tasks"`
	Tracking    []Tracking    `json:"tracking"`
	Staff       []Staff       `json:"staff"`
	Attendance  []Attendance  `json:"attendance"`
	AttSettings AttSettings   `json:"attSettings"`
	Notes       []Note        `json:"notes"`
	Inquiries   []Inquiry     `json:"inquiries"`
}

type fileStore struct {
	mu   sync.Mutex
	path string
	data fileData
}

func newFileStore(path string) (*fileStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	s := &fileStore{path: path}
	raw, err := os.ReadFile(path)
	if err == nil {
		if jsonErr := json.Unmarshal(raw, &s.data); jsonErr != nil {
			_ = os.WriteFile(path+".broken-"+time.Now().Format("20060102-150405"), raw, 0o644)
			s.data = fileData{}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *fileStore) Kind() string { return "file:" + s.path }
func (s *fileStore) Close() error { return nil }

func (s *fileStore) saveLocked() error {
	data, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *fileStore) CountUsers() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data.Users), nil
}

func (s *fileStore) CreateUser(u User, passHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Users {
		if x.Email == u.Email {
			return errEmailUse
		}
	}
	s.data.Users = append(s.data.Users, fileUser{User: u, PassHash: passHash})
	return s.saveLocked()
}

func (s *fileStore) UserByEmail(email string) (User, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Users {
		if x.Email == email {
			return x.User, x.PassHash, nil
		}
	}
	return User{}, "", errNotFound
}

func (s *fileStore) UserByID(id string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Users {
		if x.ID == id {
			return x.User, nil
		}
	}
	return User{}, errNotFound
}

func (s *fileStore) ListUsers() ([]User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]User, 0, len(s.data.Users))
	for _, x := range s.data.Users {
		out = append(out, x.User)
	}
	return out, nil
}

func (s *fileStore) SetPassword(id, passHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Users {
		if s.data.Users[i].ID == id {
			s.data.Users[i].PassHash = passHash
			return s.saveLocked()
		}
	}
	return errNotFound
}

func (s *fileStore) SetActive(id string, active bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Users {
		if s.data.Users[i].ID == id {
			s.data.Users[i].Active = active
			return s.saveLocked()
		}
	}
	return errNotFound
}

func (s *fileStore) CreateSession(sess Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Sessions = append(s.data.Sessions, fileSession{sess.TokenHash, sess.UserID, sess.ExpiresAt})
	return s.saveLocked()
}

func (s *fileStore) SessionUser(hash string, now time.Time) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sess := range s.data.Sessions {
		if sess.TokenHash == hash && sess.ExpiresAt.After(now) {
			for _, u := range s.data.Users {
				if u.ID == sess.UserID && u.Active {
					return u.User, nil
				}
			}
			return User{}, errNotFound
		}
	}
	return User{}, errNotFound
}

func (s *fileStore) DeleteSession(hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.data.Sessions[:0]
	for _, sess := range s.data.Sessions {
		if sess.TokenHash != hash {
			out = append(out, sess)
		}
	}
	s.data.Sessions = out
	return s.saveLocked()
}

func (s *fileStore) PruneSessions(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.data.Sessions[:0]
	for _, sess := range s.data.Sessions {
		if sess.ExpiresAt.After(now) {
			out = append(out, sess)
		}
	}
	s.data.Sessions = out
	return s.saveLocked()
}

func (s *fileStore) ListTasks() ([]Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Task, len(s.data.Tasks))
	copy(out, s.data.Tasks)
	return out, nil
}

func (s *fileStore) CreateTask(t Task) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.OpID != "" {
		for _, x := range s.data.Tasks {
			if x.OpID == t.OpID {
				return x, nil
			}
		}
	}
	s.data.Tasks = append(s.data.Tasks, t)
	return t, s.saveLocked()
}

func (s *fileStore) UpdateTask(in Task, expectRev int) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == in.ID {
			if expectRev >= 0 && s.data.Tasks[i].Rev != expectRev {
				return Task{}, errConflict
			}
			in.Rev = s.data.Tasks[i].Rev + 1
			in.OpID = s.data.Tasks[i].OpID
			s.data.Tasks[i] = in
			return in, s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

func (s *fileStore) SetProgressFrom(id string, from, progress int, day string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			t := &s.data.Tasks[i]
			if from >= 0 && t.Progress != from {
				return Task{}, errConflict
			}
			t.Progress = progress
			t.Done = progress >= 100
			if t.Done {
				t.DoneAt = day
			} else {
				t.DoneAt = ""
			}
			if t.CurrentDay < day {
				t.CurrentDay = day
			}
			t.UpdatedAt = time.Now()
			t.Rev++
			return *t, s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

func (s *fileStore) SetTaskStage(id, stage string, done bool) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			t := &s.data.Tasks[i]
			switch stage {
			case "plant":
				t.Plant = done
			case "council":
				t.Council = done
			case "track":
				t.Track = done
			default:
				return Task{}, errNotFound
			}
			t.UpdatedAt = time.Now()
			t.Rev++
			return *t, s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

func (s *fileStore) ExtendEnd(id, fromEnd, day string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			t := &s.data.Tasks[i]
			if fromEnd != "" && t.End != fromEnd {
				return Task{}, errConflict
			}
			t.End = addOneDay(t.End)
			if t.CurrentDay < day {
				t.CurrentDay = day
			}
			t.UpdatedAt = time.Now()
			t.Rev++
			return *t, s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

// addOneDay is the date arithmetic the «+ يوم» button needs on the file store.
func addOneDay(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return d
	}
	return t.AddDate(0, 0, 1).Format("2006-01-02")
}

func (s *fileStore) SetDone(id string, done bool, day string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			t := &s.data.Tasks[i]
			t.Done = done
			if done {
				t.DoneAt = day
				t.Progress = 100
			} else {
				t.DoneAt = ""
				if t.Progress >= 100 {
					t.Progress = 90
				}
			}
			if t.CurrentDay < day {
				t.CurrentDay = day
			}
			t.UpdatedAt = time.Now()
			t.Rev++
			return *t, s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

func (s *fileStore) SetProgress(id string, progress int, day string) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			t := &s.data.Tasks[i]
			t.Progress = progress
			t.Done = progress >= 100
			if t.Done {
				t.DoneAt = day
			} else {
				t.DoneAt = ""
			}
			if t.CurrentDay < day {
				t.CurrentDay = day
			}
			t.UpdatedAt = time.Now()
			t.Rev++
			return *t, s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

func (s *fileStore) CarryOver(today string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := 0
	for i := range s.data.Tasks {
		t := &s.data.Tasks[i]
		if isSimpleBoard(t.Board) {
			continue // a record keeps its own day
		}
		if !t.Done && t.CurrentDay < today {
			t.CurrentDay = today
			t.UpdatedAt = time.Now()
			moved++
		}
	}
	if moved == 0 {
		return 0, nil
	}
	return moved, s.saveLocked()
}

func (s *fileStore) SetStep(id, step string, on bool) (Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			if step == "council" {
				s.data.Tasks[i].CouncilDone = on
			} else {
				s.data.Tasks[i].OfficeDone = on
			}
			s.data.Tasks[i].UpdatedAt = time.Now()
			return s.data.Tasks[i], s.saveLocked()
		}
	}
	return Task{}, errNotFound
}

func (s *fileStore) DeleteTask(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Tasks {
		if s.data.Tasks[i].ID == id {
			s.data.Tasks = append(s.data.Tasks[:i], s.data.Tasks[i+1:]...)
			kept := s.data.Notes[:0]
			for _, n := range s.data.Notes {
				if n.TaskID != id {
					kept = append(kept, n)
				}
			}
			s.data.Notes = kept
			return s.saveLocked()
		}
	}
	return errNotFound
}
