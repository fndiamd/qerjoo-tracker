// Package core berisi data dan aturan aplikasi, tanpa ketergantungan pada jendela.
package core

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS workspaces(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, target_min INTEGER NOT NULL DEFAULT 0,
  default_min INTEGER NOT NULL DEFAULT 180, archived INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS projects(
  id INTEGER PRIMARY KEY, ws_id INTEGER NOT NULL REFERENCES workspaces(id),
  name TEXT NOT NULL, due TEXT NOT NULL DEFAULT '', archived INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS milestones(
  id INTEGER PRIMARY KEY, project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  pos INTEGER NOT NULL, name TEXT NOT NULL, weight INTEGER NOT NULL, due TEXT NOT NULL DEFAULT '', done_at INTEGER);
CREATE TABLE IF NOT EXISTS tasks(
  id INTEGER PRIMARY KEY, ws_id INTEGER NOT NULL REFERENCES workspaces(id), kind TEXT NOT NULL,
  project_id INTEGER REFERENCES projects(id), milestone_id INTEGER REFERENCES milestones(id) ON DELETE SET NULL,
  title TEXT NOT NULL, stage TEXT NOT NULL DEFAULT 'plan', est_min INTEGER NOT NULL DEFAULT 0,
  due TEXT NOT NULL DEFAULT '', requester TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, done_at INTEGER);
CREATE TABLE IF NOT EXISTS steps(
  id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  title TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS sessions(
  id INTEGER PRIMARY KEY, ws_id INTEGER NOT NULL REFERENCES workspaces(id),
  start INTEGER NOT NULL, planned_end INTEGER NOT NULL, end INTEGER, note TEXT NOT NULL DEFAULT '');
CREATE UNIQUE INDEX IF NOT EXISTS one_open_session ON sessions((end IS NULL)) WHERE end IS NULL;
CREATE TABLE IF NOT EXISTS entries(
  id INTEGER PRIMARY KEY, session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
  task_id INTEGER REFERENCES tasks(id) ON DELETE SET NULL, start INTEGER NOT NULL, end INTEGER);
CREATE INDEX IF NOT EXISTS entries_session ON entries(session_id);
CREATE INDEX IF NOT EXISTS entries_task ON entries(task_id);
`

// Service adalah pintu masuk semua aksi dari tampilan.
type Service struct {
	mu  sync.Mutex
	db  *sql.DB
	now func() time.Time
}

func Open(path string, now func() time.Time) (*Service, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	q := url.Values{"_pragma": {"foreign_keys(1)", "busy_timeout(3000)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("data tidak bisa dibuka: %w", err)
	}
	return &Service{db: db, now: now}, nil
}

// columns ditambahkan ke data lama; data baru langsung memilikinya.
var columns = []struct{ table, name, def string }{
	{"projects", "ongoing", "INTEGER NOT NULL DEFAULT 0"},
	{"tasks", "label", "TEXT NOT NULL DEFAULT ''"},
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	for _, c := range columns {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM pragma_table_info(?) WHERE name=?`, c.table, c.name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.name + ` ` + c.def); err != nil {
				return err
			}
		}
	}
	return nil
}

// Close menutup data saat aplikasi berhenti.
func Close(s *Service) error { return s.db.Close() }

// tx menjalankan satu aksi secara utuh: semua tersimpan, atau tidak sama sekali.
func (s *Service) tx(f func(*sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer t.Rollback()
	if err := f(t); err != nil {
		return err
	}
	return t.Commit()
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func collect[T any](q querier, scan func(*sql.Rows, *T) error, query string, args ...any) ([]T, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func required(v, label string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New(label + " belum diisi")
	}
	return v, nil
}

func validDate(v string) error {
	if v == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, v); err != nil {
		return errors.New("tanggal tidak valid")
	}
	return nil
}

func null(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// ---- Workspace ----

type Workspace struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	TargetMin  int    `json:"targetMin"`
	DefaultMin int    `json:"defaultMin"`
	Archived   bool   `json:"archived"`
	TodaySec   int64  `json:"todaySec"`
}

func (s *Service) SaveWorkspace(w Workspace) (int64, error) {
	name, err := required(w.Name, "Nama workspace")
	if err != nil {
		return 0, err
	}
	if w.TargetMin < 0 || w.TargetMin > 168*60 {
		return 0, errors.New("target jam per minggu harus antara 0 dan 168")
	}
	if w.DefaultMin <= 0 {
		w.DefaultMin = 180
	}
	id := w.ID
	err = s.tx(func(t *sql.Tx) error {
		var same int
		if err := t.QueryRow(`SELECT count(*) FROM workspaces WHERE lower(name)=lower(?) AND id<>? AND archived=0`, name, w.ID).Scan(&same); err != nil {
			return err
		}
		if same > 0 {
			return errors.New("nama workspace sudah dipakai")
		}
		if id != 0 {
			_, err := t.Exec(`UPDATE workspaces SET name=?,target_min=?,default_min=? WHERE id=?`, name, w.TargetMin, w.DefaultMin, id)
			return err
		}
		r, err := t.Exec(`INSERT INTO workspaces(name,target_min,default_min) VALUES(?,?,?)`, name, w.TargetMin, w.DefaultMin)
		if err != nil {
			return err
		}
		id, err = r.LastInsertId()
		return err
	})
	return id, err
}

// ArchiveWorkspace menyembunyikan workspace. Jam yang sudah tercatat tetap masuk rekap.
func (s *Service) ArchiveWorkspace(id int64) error {
	return s.tx(func(t *sql.Tx) error {
		a, err := active(t)
		if err != nil {
			return err
		}
		if a != nil && a.WsID == id {
			return errors.New("clock-out dulu sebelum mengarsipkan workspace ini")
		}
		_, err = t.Exec(`UPDATE workspaces SET archived=1 WHERE id=?`, id)
		return err
	})
}

// ---- Project dan milestone ----

type Milestone struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Weight int    `json:"weight"`
	Due    string `json:"due"`
	DoneAt int64  `json:"doneAt"`
	Sec    int64  `json:"sec"`
}

type Project struct {
	ID         int64       `json:"id"`
	WsID       int64       `json:"wsId"`
	Name       string      `json:"name"`
	Due        string      `json:"due"`
	Ongoing    bool        `json:"ongoing"` // project berjalan: tanpa milestone, misalnya maintenance rutin
	Milestones []Milestone `json:"milestones"`
	Progress   int         `json:"progress"`
	Sec        int64       `json:"sec"`
}

// Progress hanya menghitung bobot milestone yang sudah ditandai selesai.
func Progress(ms []Milestone) int {
	n := 0
	for _, m := range ms {
		if m.DoneAt != 0 {
			n += m.Weight
		}
	}
	return n
}

func (s *Service) SaveProject(p Project) (int64, error) {
	name, err := required(p.Name, "Nama project")
	if err != nil {
		return 0, err
	}
	if p.WsID == 0 {
		return 0, errors.New("pilih workspace dulu")
	}
	if err := validDate(p.Due); err != nil {
		return 0, err
	}
	if p.Ongoing {
		// Milestone lama ikut terhapus; kartunya tetap ada, tanpa milestone.
		p.Milestones = nil
	} else if len(p.Milestones) == 0 {
		return 0, errors.New("tambahkan minimal satu milestone")
	}
	total := 0
	for i := range p.Milestones {
		m := &p.Milestones[i]
		if m.Name, err = required(m.Name, fmt.Sprintf("Nama milestone %d", i+1)); err != nil {
			return 0, err
		}
		if m.Weight < 1 {
			return 0, fmt.Errorf("bobot milestone %d minimal 1%%", i+1)
		}
		if err := validDate(m.Due); err != nil {
			return 0, err
		}
		total += m.Weight
	}
	if !p.Ongoing && total != 100 {
		return 0, fmt.Errorf("total bobot harus 100%%, sekarang %d%%", total)
	}
	id := p.ID
	err = s.tx(func(t *sql.Tx) error {
		if id == 0 {
			r, err := t.Exec(`INSERT INTO projects(ws_id,name,due,ongoing) VALUES(?,?,?,?)`, p.WsID, name, p.Due, p.Ongoing)
			if err != nil {
				return err
			}
			if id, err = r.LastInsertId(); err != nil {
				return err
			}
		} else {
			r, err := t.Exec(`UPDATE projects SET name=?,due=?,ongoing=? WHERE id=? AND ws_id=?`, name, p.Due, p.Ongoing, id, p.WsID)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return errors.New("project tidak ditemukan di workspace ini")
			}
		}
		keep := []any{id}
		for i, m := range p.Milestones {
			if m.ID != 0 {
				r, err := t.Exec(`UPDATE milestones SET pos=?,name=?,weight=?,due=? WHERE id=? AND project_id=?`, i, m.Name, m.Weight, m.Due, m.ID, id)
				if err != nil {
					return err
				}
				if n, _ := r.RowsAffected(); n == 0 {
					return errors.New("milestone tidak ditemukan")
				}
			} else {
				r, err := t.Exec(`INSERT INTO milestones(project_id,pos,name,weight,due) VALUES(?,?,?,?,?)`, id, i, m.Name, m.Weight, m.Due)
				if err != nil {
					return err
				}
				if m.ID, err = r.LastInsertId(); err != nil {
					return err
				}
			}
			keep = append(keep, m.ID)
		}
		if len(keep) == 1 {
			_, err := t.Exec(`DELETE FROM milestones WHERE project_id=?`, id)
			return err
		}
		_, err := t.Exec(`DELETE FROM milestones WHERE project_id=? AND id NOT IN (?`+strings.Repeat(",?", len(keep)-2)+`)`, keep...)
		return err
	})
	return id, err
}

func (s *Service) ArchiveProject(id int64) error {
	return s.tx(func(t *sql.Tx) error {
		_, err := t.Exec(`UPDATE projects SET archived=1 WHERE id=?`, id)
		return err
	})
}

func (s *Service) SetMilestoneDone(id int64, done bool) error {
	return s.tx(func(t *sql.Tx) error {
		var at any
		if done {
			at = s.now().Unix()
		}
		_, err := t.Exec(`UPDATE milestones SET done_at=? WHERE id=?`, at, id)
		return err
	})
}

// ---- Tugas: kartu Kanban, to-do, dan adhoc ----

type Step struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type Task struct {
	ID          int64  `json:"id"`
	WsID        int64  `json:"wsId"`
	Kind        string `json:"kind"`
	ProjectID   int64  `json:"projectId"`
	MilestoneID int64  `json:"milestoneId"`
	Title       string `json:"title"`
	Label       string `json:"label"` // jenis kartu, lihat Labels
	Stage       string `json:"stage"`
	EstMin      int    `json:"estMin"`
	Due         string `json:"due"`
	Requester   string `json:"requester"`
	CreatedAt   int64  `json:"createdAt"`
	DoneAt      int64  `json:"doneAt"`
	Sec         int64  `json:"sec"`
	Steps       []Step `json:"steps"`
}

var stages = map[string]bool{"plan": true, "doing": true, "review": true, "done": true}

// Labels adalah jenis kartu Kanban yang boleh dipilih. Kosong berarti tanpa jenis.
var Labels = []string{"feature", "bug", "improve", "other"}

func (s *Service) SaveTask(k Task) (int64, error) {
	var id int64
	err := s.tx(func(t *sql.Tx) (err error) {
		id, err = s.saveTask(t, k)
		return
	})
	return id, err
}

func (s *Service) saveTask(t *sql.Tx, k Task) (int64, error) {
	title, err := required(k.Title, "Judul")
	if err != nil {
		return 0, err
	}
	if err := validDate(k.Due); err != nil {
		return 0, err
	}
	if k.EstMin < 0 {
		return 0, errors.New("estimasi tidak boleh negatif")
	}
	if k.Label != "" && !slices.Contains(Labels, k.Label) {
		return 0, errors.New("jenis kartu tidak dikenal")
	}
	switch k.Kind {
	case "card":
		if err := t.QueryRow(`SELECT ws_id FROM projects WHERE id=?`, k.ProjectID).Scan(&k.WsID); err != nil {
			return 0, errors.New("pilih project dulu")
		}
		if k.MilestoneID != 0 {
			var n int
			if err := t.QueryRow(`SELECT count(*) FROM milestones WHERE id=? AND project_id=?`, k.MilestoneID, k.ProjectID).Scan(&n); err != nil {
				return 0, err
			}
			if n == 0 {
				return 0, errors.New("milestone bukan bagian dari project ini")
			}
		}
	case "todo", "adhoc":
		k.ProjectID, k.MilestoneID, k.Label = 0, 0, ""
		if k.WsID == 0 {
			return 0, errors.New("pilih workspace dulu")
		}
	default:
		return 0, errors.New("jenis tugas tidak dikenal")
	}
	if k.ID != 0 {
		r, err := t.Exec(`UPDATE tasks SET title=?,label=?,project_id=?,milestone_id=?,est_min=?,due=?,requester=? WHERE id=? AND kind=? AND ws_id=?`,
			title, k.Label, null(k.ProjectID), null(k.MilestoneID), k.EstMin, k.Due, strings.TrimSpace(k.Requester), k.ID, k.Kind, k.WsID)
		if err != nil {
			return 0, err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return 0, errors.New("tugas tidak ditemukan di workspace ini")
		}
		return k.ID, nil
	}
	r, err := t.Exec(`INSERT INTO tasks(ws_id,kind,project_id,milestone_id,title,label,est_min,due,requester,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		k.WsID, k.Kind, null(k.ProjectID), null(k.MilestoneID), title, k.Label, k.EstMin, k.Due, strings.TrimSpace(k.Requester), s.now().Unix())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// DeleteTask menghapus tugas. Jam yang sudah tercatat pindah ke "tanpa tugas".
func (s *Service) DeleteTask(id int64) error {
	return s.tx(func(t *sql.Tx) error {
		_, err := t.Exec(`DELETE FROM tasks WHERE id=?`, id)
		return err
	})
}

func (s *Service) SetStage(id int64, stage string) error {
	if !stages[stage] {
		return errors.New("tahap tidak dikenal")
	}
	return s.tx(func(t *sql.Tx) error {
		now := s.now().Unix()
		var at any
		if stage == "done" {
			at = now
			// Tugas yang selesai berhenti dihitung; sesi tetap berjalan.
			a, err := active(t)
			if err != nil {
				return err
			}
			if a != nil && a.TaskID == id && now < a.PlannedEnd {
				if err := switchTask(t, a, 0, now); err != nil {
					return err
				}
			}
		}
		_, err := t.Exec(`UPDATE tasks SET stage=?,done_at=? WHERE id=?`, stage, at, id)
		return err
	})
}

func (s *Service) AddStep(taskID int64, title string) error {
	title, err := required(title, "Langkah")
	if err != nil {
		return err
	}
	return s.tx(func(t *sql.Tx) error {
		_, err := t.Exec(`INSERT INTO steps(task_id,title) VALUES(?,?)`, taskID, title)
		return err
	})
}

func (s *Service) SetStep(id int64, done bool) error {
	return s.tx(func(t *sql.Tx) error {
		_, err := t.Exec(`UPDATE steps SET done=? WHERE id=?`, done, id)
		return err
	})
}

func (s *Service) DeleteStep(id int64) error {
	return s.tx(func(t *sql.Tx) error {
		_, err := t.Exec(`DELETE FROM steps WHERE id=?`, id)
		return err
	})
}
