package core

import (
	"database/sql"
	"errors"
	"time"
)

type TaskTime struct {
	TaskID int64 `json:"taskId"`
	Sec    int64 `json:"sec"`
}

type Span struct {
	TaskID int64 `json:"taskId"`
	WsID   int64 `json:"wsId"`
	Start  int64 `json:"start"`
	End    int64 `json:"end"`
}

type LastSession struct {
	WsID  int64      `json:"wsId"`
	Start int64      `json:"start"`
	End   int64      `json:"end"`
	Note  string     `json:"note"`
	Tasks []TaskTime `json:"tasks"`
}

// State adalah seluruh keadaan yang dibutuhkan tampilan.
type State struct {
	Now        int64        `json:"now"`
	Today      string       `json:"today"`
	Workspaces []Workspace  `json:"workspaces"`
	Projects   []Project    `json:"projects"`
	Tasks      []Task       `json:"tasks"`
	Active     *Active      `json:"active"`
	ActiveTime []TaskTime   `json:"activeTime"`
	TodaySpans []Span       `json:"todaySpans"`
	Last       *LastSession `json:"last"`
}

func (s *Service) State() (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	st := &State{Now: now.Unix(), Today: now.Format(time.DateOnly), ActiveTime: []TaskTime{}}
	var err error
	if st.Active, err = active(s.db); err != nil {
		return nil, err
	}
	limit := capAt(st.Active, now.Unix())
	if st.Workspaces, err = collect(s.db, func(r *sql.Rows, w *Workspace) error {
		return r.Scan(&w.ID, &w.Name, &w.TargetMin, &w.DefaultMin, &w.Archived)
	}, `SELECT id,name,target_min,default_min,archived FROM workspaces ORDER BY id`); err != nil {
		return nil, err
	}
	if st.Tasks, err = s.tasks(limit); err != nil {
		return nil, err
	}
	if st.Projects, err = s.projects(st.Tasks); err != nil {
		return nil, err
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if st.TodaySpans, err = s.spans(day.Unix(), day.AddDate(0, 0, 1).Unix(), limit); err != nil {
		return nil, err
	}
	for _, x := range st.TodaySpans {
		for i := range st.Workspaces {
			if st.Workspaces[i].ID == x.WsID {
				st.Workspaces[i].TodaySec += x.End - x.Start
			}
		}
	}
	if st.Active != nil {
		st.ActiveTime, err = s.sessionTimes(st.Active.ID, limit)
		return st, err
	}
	var l LastSession
	var id int64
	err = s.db.QueryRow(`SELECT id,ws_id,start,end,note FROM sessions WHERE end>=? ORDER BY end DESC,id DESC LIMIT 1`, day.Unix()).
		Scan(&id, &l.WsID, &l.Start, &l.End, &l.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	st.Last = &l
	l.Tasks, err = s.sessionTimes(id, limit)
	return st, err
}

func (s *Service) sessionTimes(session, limit int64) ([]TaskTime, error) {
	return collect(s.db, func(r *sql.Rows, x *TaskTime) error { return r.Scan(&x.TaskID, &x.Sec) },
		`SELECT COALESCE(task_id,0),sum(max(0,COALESCE(end,?)-start)) FROM entries WHERE session_id=? GROUP BY 1 ORDER BY min(start)`, limit, session)
}

func (s *Service) tasks(limit int64) ([]Task, error) {
	out, err := collect(s.db, func(r *sql.Rows, k *Task) error {
		k.Steps = []Step{}
		return r.Scan(&k.ID, &k.WsID, &k.Kind, &k.ProjectID, &k.MilestoneID, &k.Title, &k.Label, &k.Stage, &k.EstMin, &k.Due, &k.Requester, &k.CreatedAt, &k.DoneAt, &k.Sec)
	}, `SELECT t.id,ws_id,kind,COALESCE(project_id,0),COALESCE(milestone_id,0),title,label,stage,est_min,due,requester,created_at,COALESCE(done_at,0),
		COALESCE((SELECT sum(max(0,COALESCE(e.end,?)-e.start)) FROM entries e WHERE e.task_id=t.id),0) FROM tasks t ORDER BY t.id`, limit)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*Task{}
	for i := range out {
		byID[out[i].ID] = &out[i]
	}
	type row struct {
		Step
		task int64
	}
	steps, err := collect(s.db, func(r *sql.Rows, x *row) error { return r.Scan(&x.ID, &x.task, &x.Title, &x.Done) },
		`SELECT id,task_id,title,done FROM steps ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for _, x := range steps {
		if k := byID[x.task]; k != nil {
			k.Steps = append(k.Steps, x.Step)
		}
	}
	return out, nil
}

func (s *Service) projects(tasks []Task) ([]Project, error) {
	out, err := collect(s.db, func(r *sql.Rows, p *Project) error {
		p.Milestones = []Milestone{}
		return r.Scan(&p.ID, &p.WsID, &p.Name, &p.Due, &p.Ongoing)
	}, `SELECT p.id,p.ws_id,p.name,p.due,p.ongoing FROM projects p JOIN workspaces w ON w.id=p.ws_id WHERE p.archived=0 AND w.archived=0 ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	type row struct {
		Milestone
		project int64
	}
	ms, err := collect(s.db, func(r *sql.Rows, m *row) error {
		return r.Scan(&m.ID, &m.project, &m.Name, &m.Weight, &m.Due, &m.DoneAt)
	}, `SELECT id,project_id,name,weight,due,COALESCE(done_at,0) FROM milestones ORDER BY project_id,pos`)
	if err != nil {
		return nil, err
	}
	perProject, perMilestone := map[int64]int64{}, map[int64]int64{}
	for _, k := range tasks {
		perProject[k.ProjectID] += k.Sec
		perMilestone[k.MilestoneID] += k.Sec
	}
	for i := range out {
		p := &out[i]
		for _, m := range ms {
			if m.project == p.ID {
				m.Sec = perMilestone[m.ID]
				p.Milestones = append(p.Milestones, m.Milestone)
			}
		}
		p.Sec, p.Progress = perProject[p.ID], Progress(p.Milestones)
	}
	return out, nil
}

// spans mengambil catatan waktu di antara from dan to, dipotong pada kedua ujungnya.
func (s *Service) spans(from, to, limit int64) ([]Span, error) {
	return collect(s.db, func(r *sql.Rows, x *Span) error { return r.Scan(&x.TaskID, &x.WsID, &x.Start, &x.End) },
		`SELECT COALESCE(e.task_id,0),s.ws_id,max(e.start,?1),min(COALESCE(e.end,?3),?2) FROM entries e JOIN sessions s ON s.id=e.session_id
		 WHERE e.start<?2 AND COALESCE(e.end,?3)>?1 AND COALESCE(e.end,?3)>e.start ORDER BY e.start`, from, to, limit)
}

// ---- Rekap ----

type Seg struct {
	WsID int64 `json:"wsId"`
	From int   `json:"from"` // menit sejak tengah malam
	To   int   `json:"to"`
}

type WsSec struct {
	WsID int64 `json:"wsId"`
	Sec  int64 `json:"sec"`
}

// Bucket adalah satu baris grafik: satu hari di rekap minggu, satu minggu di rekap bulan.
type Bucket struct {
	From  string  `json:"from"`
	To    string  `json:"to"`
	Segs  []Seg   `json:"segs"`
	PerWs []WsSec `json:"perWs"`
	Total int64   `json:"total"`
}

type RecapRow struct {
	WsID    int64 `json:"wsId"`
	Project int64 `json:"project"`
	Todo    int64 `json:"todo"`
	Adhoc   int64 `json:"adhoc"`
	None    int64 `json:"none"`
	Total   int64 `json:"total"`
}

type Recap struct {
	From    string     `json:"from"`
	To      string     `json:"to"`
	Buckets []Bucket   `json:"buckets"`
	Rows    []RecapRow `json:"rows"`
	Total   int64      `json:"total"`
}

func monday(x time.Time) time.Time { return x.AddDate(0, 0, -(int(x.Weekday())+6)%7) }

// edges membagi rentang menjadi hari (week) atau minggu yang terpotong bulan (month).
func edges(kind string, d time.Time) ([]time.Time, error) {
	var from, to time.Time
	step := 1
	switch kind {
	case "week":
		from = monday(d)
		to = from.AddDate(0, 0, 7)
	case "month":
		from = d.AddDate(0, 0, 1-d.Day())
		to = from.AddDate(0, 1, 0)
		step = 7
	default:
		return nil, errors.New("rentang tidak dikenal")
	}
	out := []time.Time{from}
	for x := monday(from); x.Before(to); x = x.AddDate(0, 0, step) {
		if x.After(from) {
			out = append(out, x)
		}
	}
	return append(out, to), nil
}

// Recap merangkum minggu (Senin sampai Minggu) atau bulan yang memuat tanggal anchor.
func (s *Service) Recap(kind, anchor string) (*Recap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	d, err := time.ParseInLocation(time.DateOnly, anchor, now.Location())
	if err != nil {
		return nil, errors.New("tanggal tidak valid")
	}
	cut, err := edges(kind, d)
	if err != nil {
		return nil, err
	}
	a, err := active(s.db)
	if err != nil {
		return nil, err
	}
	limit := capAt(a, now.Unix())
	tasks, err := s.tasks(limit)
	if err != nil {
		return nil, err
	}
	kinds := map[int64]string{}
	for _, k := range tasks {
		kinds[k.ID] = k.Kind
	}
	day := func(x time.Time) string { return x.Format(time.DateOnly) }
	out := &Recap{From: day(cut[0]), To: day(cut[len(cut)-1].AddDate(0, 0, -1)), Rows: []RecapRow{}}
	rowOf := map[int64]int{}
	for i := 0; i+1 < len(cut); i++ {
		base := cut[i].Unix()
		b := Bucket{From: day(cut[i]), To: day(cut[i+1].AddDate(0, 0, -1)), Segs: []Seg{}, PerWs: []WsSec{}}
		spans, err := s.spans(base, cut[i+1].Unix(), limit)
		if err != nil {
			return nil, err
		}
		barOf := map[int64]int{}
		for _, x := range spans {
			sec := x.End - x.Start
			b.Total += sec
			j, ok := barOf[x.WsID]
			if !ok {
				j = len(b.PerWs)
				barOf[x.WsID] = j
				b.PerWs = append(b.PerWs, WsSec{WsID: x.WsID})
			}
			b.PerWs[j].Sec += sec
			if kind == "week" {
				b.Segs = joinSeg(b.Segs, Seg{x.WsID, int(x.Start-base) / 60, int(x.End-base+59) / 60})
			}
			n, ok := rowOf[x.WsID]
			if !ok {
				n = len(out.Rows)
				rowOf[x.WsID] = n
				out.Rows = append(out.Rows, RecapRow{WsID: x.WsID})
			}
			addTo(&out.Rows[n], kinds[x.TaskID], sec)
		}
		out.Total += b.Total
		out.Buckets = append(out.Buckets, b)
	}
	return out, nil
}

// joinSeg menyatukan catatan berurutan di workspace yang sama menjadi satu batang.
func joinSeg(segs []Seg, x Seg) []Seg {
	if n := len(segs); n > 0 && segs[n-1].WsID == x.WsID && x.From <= segs[n-1].To {
		segs[n-1].To = max(x.To, segs[n-1].To)
		return segs
	}
	return append(segs, x)
}

func addTo(r *RecapRow, kind string, sec int64) {
	r.Total += sec
	switch kind {
	case "card":
		r.Project += sec
	case "todo":
		r.Todo += sec
	case "adhoc":
		r.Adhoc += sec
	default:
		r.None += sec
	}
}

// TaskLog mengembalikan catatan waktu satu tugas, dari yang paling lama.
func (s *Service) TaskLog(taskID int64) ([]Span, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := active(s.db)
	if err != nil {
		return nil, err
	}
	return collect(s.db, func(r *sql.Rows, x *Span) error { return r.Scan(&x.TaskID, &x.WsID, &x.Start, &x.End) },
		`SELECT e.task_id,s.ws_id,e.start,COALESCE(e.end,?) FROM entries e JOIN sessions s ON s.id=e.session_id WHERE e.task_id=? ORDER BY e.start`,
		capAt(a, s.now().Unix()), taskID)
}
