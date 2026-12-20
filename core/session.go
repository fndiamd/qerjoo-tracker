package core

import (
	"database/sql"
	"errors"
	"time"
)

const (
	maxSession = 16 * time.Hour
	warnBefore = int64(10 * time.Minute / time.Second)
)

var (
	errNoSession = errors.New("belum ada sesi. Clock-in dulu")
	errExpired   = errors.New("jam kerja sudah habis. Pilih clock-out atau tambah jam")
)

// Active adalah sesi yang belum clock-out.
type Active struct {
	ID         int64 `json:"id"`
	WsID       int64 `json:"wsId"`
	Start      int64 `json:"start"`
	PlannedEnd int64 `json:"plannedEnd"`
	TaskID     int64 `json:"taskId"`
}

func active(q querier) (*Active, error) {
	var a Active
	err := q.QueryRow(`SELECT s.id,s.ws_id,s.start,s.planned_end,
		COALESCE((SELECT task_id FROM entries WHERE session_id=s.id AND end IS NULL),0)
		FROM sessions s WHERE s.end IS NULL`).Scan(&a.ID, &a.WsID, &a.Start, &a.PlannedEnd, &a.TaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func checkEnd(now, end int64) error {
	if end <= now {
		return errors.New("jam selesai harus sesudah sekarang")
	}
	if end-now > int64(maxSession/time.Second) {
		return errors.New("satu sesi paling lama 16 jam")
	}
	return nil
}

func (s *Service) ClockIn(wsID, end, taskID int64) error {
	return s.tx(func(t *sql.Tx) error {
		a, err := active(t)
		if err != nil {
			return err
		}
		if a != nil {
			return errors.New("masih ada sesi berjalan. Clock-out dulu")
		}
		now := s.now().Unix()
		if err := checkEnd(now, end); err != nil {
			return err
		}
		return openSession(t, wsID, now, end, taskID)
	})
}

func openSession(t *sql.Tx, wsID, now, end, taskID int64) error {
	var ok int
	if err := t.QueryRow(`SELECT count(*) FROM workspaces WHERE id=? AND archived=0`, wsID).Scan(&ok); err != nil {
		return err
	}
	if ok == 0 {
		return errors.New("pilih workspace dulu")
	}
	r, err := t.Exec(`INSERT INTO sessions(ws_id,start,planned_end) VALUES(?,?,?)`, wsID, now, end)
	if err != nil {
		return err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return err
	}
	return startEntry(t, id, wsID, taskID, now)
}

func startEntry(t *sql.Tx, sessionID, wsID, taskID, now int64) error {
	if taskID != 0 {
		r, err := t.Exec(`UPDATE tasks SET stage=CASE stage WHEN 'plan' THEN 'doing' ELSE stage END WHERE id=? AND ws_id=? AND stage<>'done'`, taskID, wsID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return errors.New("tugas ini sudah selesai atau milik workspace lain")
		}
	}
	_, err := t.Exec(`INSERT INTO entries(session_id,task_id,start) VALUES(?,?,?)`, sessionID, null(taskID), now)
	return err
}

func switchTask(t *sql.Tx, a *Active, taskID, now int64) error {
	if err := cutEntries(t, a.ID, now); err != nil {
		return err
	}
	return startEntry(t, a.ID, a.WsID, taskID, now)
}

// cutEntries menutup catatan yang terbuka pada end dan membuang yang nol detik.
func cutEntries(t *sql.Tx, sessionID, end int64) error {
	if _, err := t.Exec(`UPDATE entries SET end=? WHERE session_id=? AND end IS NULL`, end, sessionID); err != nil {
		return err
	}
	_, err := t.Exec(`DELETE FROM entries WHERE session_id=? AND end<=start`, sessionID)
	return err
}

func (s *Service) running(t *sql.Tx) (*Active, int64, error) {
	a, err := active(t)
	if err != nil {
		return nil, 0, err
	}
	if a == nil {
		return nil, 0, errNoSession
	}
	now := s.now().Unix()
	if now >= a.PlannedEnd {
		return nil, 0, errExpired
	}
	return a, now, nil
}

// StartTask memindahkan timer ke tugas lain. taskID 0 berarti tanpa tugas.
func (s *Service) StartTask(taskID int64) error {
	return s.tx(func(t *sql.Tx) error {
		a, now, err := s.running(t)
		if err != nil {
			return err
		}
		if a.TaskID == taskID {
			return nil
		}
		return switchTask(t, a, taskID, now)
	})
}

// StartAdhoc mencatat pekerjaan mendadak dan langsung memindahkan timer ke sana.
func (s *Service) StartAdhoc(title, requester string) error {
	return s.tx(func(t *sql.Tx) error {
		a, now, err := s.running(t)
		if err != nil {
			return err
		}
		id, err := s.saveTask(t, Task{WsID: a.WsID, Kind: "adhoc", Title: title, Requester: requester})
		if err != nil {
			return err
		}
		return switchTask(t, a, id, now)
	})
}

// Extend mengubah jam selesai. Jika sesi sudah lewat dan countGap false,
// waktu sesudah jam selesai tidak dihitung: sesi lama ditutup dan sesi baru dibuka.
func (s *Service) Extend(end int64, countGap bool) error {
	return s.tx(func(t *sql.Tx) error {
		a, err := active(t)
		if err != nil {
			return err
		}
		if a == nil {
			return errNoSession
		}
		now := s.now().Unix()
		if err := checkEnd(now, end); err != nil {
			return err
		}
		if end <= a.PlannedEnd {
			return errors.New("jam selesai baru harus lebih lama dari yang sekarang")
		}
		if now <= a.PlannedEnd || countGap {
			_, err = t.Exec(`UPDATE sessions SET planned_end=? WHERE id=?`, end, a.ID)
			return err
		}
		if err := closeSession(t, a, a.PlannedEnd, ""); err != nil {
			return err
		}
		task := a.TaskID
		if task != 0 {
			var stage string
			if err := t.QueryRow(`SELECT stage FROM tasks WHERE id=?`, task).Scan(&stage); err != nil {
				return err
			}
			if stage == "done" {
				task = 0
			}
		}
		return openSession(t, a.WsID, now, end, task)
	})
}

func closeSession(t *sql.Tx, a *Active, end int64, note string) error {
	if err := cutEntries(t, a.ID, end); err != nil {
		return err
	}
	_, err := t.Exec(`UPDATE sessions SET end=?,note=? WHERE id=?`, end, note, a.ID)
	return err
}

// ClockOut menutup sesi. Waktu yang lewat dari jam selesai hanya dihitung jika countGap true.
// doneIDs adalah tugas yang ditandai selesai di ringkasan.
func (s *Service) ClockOut(countGap bool, note string, doneIDs []int64) error {
	return s.tx(func(t *sql.Tx) error {
		a, err := active(t)
		if err != nil {
			return err
		}
		if a == nil {
			return errNoSession
		}
		end := s.now().Unix()
		if !countGap {
			end = capAt(a, end)
		}
		if err := closeSession(t, a, end, note); err != nil {
			return err
		}
		for _, id := range doneIDs {
			if _, err := t.Exec(`UPDATE tasks SET stage='done',done_at=? WHERE id=? AND stage<>'done'`, end, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// capAt membatasi sesi berjalan pada jam selesainya: waktu lewat belum dihitung.
func capAt(a *Active, now int64) int64 {
	if a != nil && now > a.PlannedEnd {
		return a.PlannedEnd
	}
	return now
}

// ---- Pengingat ----

type Signal int

const (
	Nothing Signal = iota
	Warn
	Expired
)

// Reminder memutuskan kapan peringatan dikirim, sekali untuk setiap jam selesai.
type Reminder struct {
	svc             *Service
	session, end    int64
	warned, expired bool
}

func NewReminder(s *Service) *Reminder { return &Reminder{svc: s} }

func (r *Reminder) Check() (Signal, *Active, error) {
	r.svc.mu.Lock()
	a, err := active(r.svc.db)
	now := r.svc.now().Unix()
	r.svc.mu.Unlock()
	if err != nil || a == nil {
		r.session = 0
		return Nothing, a, err
	}
	left := a.PlannedEnd - now
	if a.ID != r.session || a.PlannedEnd != r.end {
		// Sesi yang memang pendek tidak perlu peringatan begitu dimulai.
		short := a.ID != r.session && now-a.Start < 5 && left <= warnBefore
		r.session, r.end, r.warned, r.expired = a.ID, a.PlannedEnd, short, false
	}
	switch {
	case left <= 0 && !r.expired:
		r.expired, r.warned = true, true
		return Expired, a, nil
	case left > 0 && left <= warnBefore && !r.warned:
		r.warned = true
		return Warn, a, nil
	}
	return Nothing, a, nil
}
