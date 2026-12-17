package eventcenter

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"gorm.io/gorm"
)

// RetentionPolicy is how long each kind of record is kept. Everything is
// measured in days; 0 means "keep forever".
//
// The split matters:
//   - signals are high volume and cheap to lose, keep them short;
//   - action logs are the audit trail, keep them long;
//   - incidents are the narrative, keep them in between and never delete one
//     that is still open.
type RetentionPolicy struct {
	SignalDays     int `json:"signalDays"`
	IncidentDays   int `json:"incidentDays"`
	ActionDays     int `json:"actionDays"`
	RunDays        int `json:"runDays"`
	QuarantineDays int `json:"quarantineDays"`
	BlockDays      int `json:"blockDays"`
}

// DefaultRetention is what a fresh install uses.
func DefaultRetention() RetentionPolicy {
	return RetentionPolicy{
		SignalDays:     30,
		IncidentDays:   30,
		ActionDays:     180,
		RunDays:        30,
		QuarantineDays: 30,
		BlockDays:      30,
	}
}

// settingKeyRetention 是保留策略在 ec_settings 里的键。
const settingKeyRetention = "ec_retention"

// normalize clamps the values to a sane range so a typo cannot wipe history.
func (p *RetentionPolicy) normalize() {
	clamp := func(v int, min int) int {
		if v == 0 {
			return 0 // 0 = keep forever
		}
		if v < min {
			return min
		}
		if v > 3650 {
			return 3650
		}
		return v
	}
	p.SignalDays = clamp(p.SignalDays, 1)
	p.IncidentDays = clamp(p.IncidentDays, 7)
	p.ActionDays = clamp(p.ActionDays, 7)
	p.RunDays = clamp(p.RunDays, 7)
	p.QuarantineDays = clamp(p.QuarantineDays, 1)
	p.BlockDays = clamp(p.BlockDays, 1)
}

// RetentionStat describes one table for the UI.
type RetentionStat struct {
	Table  string     `json:"table"`
	Rows   int64      `json:"rows"`
	Oldest *time.Time `json:"oldest,omitempty"`
	Days   int        `json:"days"`
}

// PurgeResult reports how many rows each table lost.
type PurgeResult struct {
	Signals    int64 `json:"signals"`
	Incidents  int64 `json:"incidents"`
	Actions    int64 `json:"actions"`
	Runs       int64 `json:"runs"`
	Quarantine int64 `json:"quarantine"`
	Blocks     int64 `json:"blocks"`
	Total      int64 `json:"total"`
	DryRun     bool  `json:"dryRun"`
}

// ResetResult reports what a full reset removed.
type ResetResult struct {
	Signals    int64 `json:"signals"`
	Incidents  int64 `json:"incidents"`
	Actions    int64 `json:"actions"`
	Runs       int64 `json:"runs"`
	Quarantine int64 `json:"quarantine"`
	Blocks     int64 `json:"blocks"`
	Total      int64 `json:"total"`
	DryRun     bool  `json:"dryRun"`
}

// loadRetention 从配置表读取保留策略（缺省/损坏时回落默认值）。
func loadRetention(db *gorm.DB) RetentionPolicy {
	p := DefaultRetention()
	if db == nil {
		return p
	}
	var row Setting
	if err := db.First(&row, "key = ?", settingKeyRetention).Error; err != nil {
		return p
	}
	if err := json.Unmarshal([]byte(row.Value), &p); err != nil {
		return DefaultRetention()
	}
	p.normalize()
	return p
}

// saveRetention 把保留策略写回配置表。
func saveRetention(db *gorm.DB, p RetentionPolicy) error {
	p.normalize()
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return db.Exec(`INSERT INTO ec_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		settingKeyRetention, string(b), time.Now()).Error
}

// readSetting 读取一个配置值，缺失返回空串。
func readSetting(db *gorm.DB, key string) string {
	var s Setting
	if err := db.First(&s, "key = ?", key).Error; err != nil {
		return ""
	}
	return s.Value
}

// writeSetting 写入一个配置值（upsert）。
func writeSetting(db *gorm.DB, key, value string) error {
	return db.Exec(`INSERT INTO ec_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at`,
		key, value, time.Now()).Error
}

// closedStatuses are the incident states that are safe to age out.
var closedStatuses = []string{
	IncidentResolved, IncidentIgnored,
	IncidentTakenOver, IncidentFailed,
}

// RetentionStats returns the current row count and oldest record per table.
func (s *Service) RetentionStats() []RetentionStat {
	out := []RetentionStat{}
	add := func(table string, mdl any, col string, days int) {
		var n int64
		s.db.Model(mdl).Count(&n)
		st := RetentionStat{Table: table, Rows: n, Days: days}
		if n > 0 {
			var t time.Time
			if err := s.db.Model(mdl).Select(col).Order(col + " ASC").Limit(1).Scan(&t).Error; err == nil && !t.IsZero() {
				tt := t
				st.Oldest = &tt
			}
		}
		out = append(out, st)
	}
	p := s.Retention
	add("signals", &Signal{}, "observed_at", p.SignalDays)
	add("incidents", &Incident{}, "created_at", p.IncidentDays)
	add("actions", &ActionLog{}, "created_at", p.ActionDays)
	add("runs", &Run{}, "started_at", p.RunDays)
	add("quarantine", &QuarantineItem{}, "created_at", p.QuarantineDays)
	add("blocks", &BlockedIP{}, "created_at", p.BlockDays)
	return out
}

// Purge deletes rows older than the retention window. dryRun counts without
// deleting, which is what the UI shows before a manual cleanup.
func (s *Service) Purge(what string, dryRun bool) (PurgeResult, error) {
	res := PurgeResult{DryRun: dryRun}
	p := s.Retention
	now := time.Now()
	all := what == "" || what == "all"

	if all || what == "signals" {
		if p.SignalDays > 0 {
			cut := now.AddDate(0, 0, -p.SignalDays)
			// Only drop signals whose incident is already closed (or that never
			// became one). Signals of open incidents are evidence.
			sub := s.db.Model(&Incident{}).Select("id").Where("status IN ?", closedStatuses)
			q := s.db.Where("observed_at < ?", cut).
				Where("incident_id = '' OR incident_id IN (?)", sub)
			var n int64
			if dryRun {
				q.Model(&Signal{}).Count(&n)
				res.Signals = n
			} else {
				res.Signals = s.db.Where("observed_at < ?", cut).
					Where("incident_id = '' OR incident_id IN (?)", sub).
					Delete(&Signal{}).RowsAffected
			}
		}
	}

	if all || what == "incidents" {
		if p.IncidentDays > 0 {
			cut := now.AddDate(0, 0, -p.IncidentDays)
			q := s.db.Where("status IN ?", closedStatuses).
				Where("COALESCE(closed_at, updated_at) < ?", cut)
			var ids []string
			q.Model(&Incident{}).Pluck("id", &ids)
			if len(ids) > 0 {
				if dryRun {
					res.Incidents = int64(len(ids))
				} else {
					// Orphan the signals first so they are not left pointing at a
					// missing incident, then remove the incidents.
					s.db.Model(&Signal{}).Where("incident_id IN ?", ids).Update("incident_id", "")
					res.Incidents = s.db.Where("id IN ?", ids).Delete(&Incident{}).RowsAffected
				}
			}
		}
	}

	if all || what == "actions" {
		if p.ActionDays > 0 {
			cut := now.AddDate(0, 0, -p.ActionDays)
			if dryRun {
				var n int64
				s.db.Model(&ActionLog{}).Where("created_at < ?", cut).Count(&n)
				res.Actions = n
			} else {
				res.Actions = s.db.Where("created_at < ?", cut).Delete(&ActionLog{}).RowsAffected
			}
		}
	}

	if all || what == "runs" {
		if p.RunDays > 0 {
			cut := now.AddDate(0, 0, -p.RunDays)
			sub := s.db.Model(&Incident{}).Select("id").Where("status IN ?", closedStatuses)
			if dryRun {
				var n int64
				s.db.Model(&Run{}).Where("started_at < ?", cut).
					Where("incident_id = '' OR incident_id IN (?)", sub).Count(&n)
				res.Runs = n
			} else {
				res.Runs = s.db.Where("started_at < ?", cut).
					Where("incident_id = '' OR incident_id IN (?)", sub).
					Delete(&Run{}).RowsAffected
			}
		}
	}

	if all || what == "quarantine" {
		if p.QuarantineDays > 0 {
			cut := now.AddDate(0, 0, -p.QuarantineDays)
			// Only the bookkeeping row of an already restored item goes away.
			q := s.db.Model(&QuarantineItem{}).
				Where("restored_at IS NOT NULL AND restored_at < ?", cut)
			var n int64
			if dryRun {
				q.Count(&n)
				res.Quarantine = n
			} else {
				res.Quarantine = s.db.Where("restored_at IS NOT NULL AND restored_at < ?", cut).
					Delete(&QuarantineItem{}).RowsAffected
			}
		}
	}

	if all || what == "blocks" {
		if p.BlockDays > 0 {
			cut := now.AddDate(0, 0, -p.BlockDays)
			q := s.db.Model(&BlockedIP{}).
				Where("released_at IS NOT NULL AND released_at < ?", cut)
			var n int64
			if dryRun {
				q.Count(&n)
				res.Blocks = n
			} else {
				res.Blocks = s.db.Where("released_at IS NOT NULL AND released_at < ?", cut).
					Delete(&BlockedIP{}).RowsAffected
			}
		}
	}

	res.Total = res.Signals + res.Incidents + res.Actions + res.Runs + res.Quarantine + res.Blocks
	return res, nil
}

// Reset wipes the event history regardless of age or status.
//
// Purge deliberately protects anything still open; Reset is the opposite: the
// operator says "this history is noise, give me a clean slate". Scope "events"
// keeps the action audit trail and leaves bans alone; scope "all" drops the
// audit log too and removes every ban record.
func (s *Service) Reset(scope string, dryRun bool) (ResetResult, error) {
	res := ResetResult{DryRun: dryRun}
	all := scope == "" || scope == "all"

	countOf := func(mdl any) int64 {
		var n int64
		s.db.Model(mdl).Count(&n)
		return n
	}
	dropAll := func(mdl any) int64 {
		return s.db.Where("1 = 1").Delete(mdl).RowsAffected
	}

	if dryRun {
		res.Signals = countOf(&Signal{})
		res.Incidents = countOf(&Incident{})
		res.Runs = countOf(&Run{})
		if all {
			res.Actions = countOf(&ActionLog{})
			res.Quarantine = countOf(&QuarantineItem{})
			res.Blocks = countOf(&BlockedIP{})
		}
		res.Total = res.Signals + res.Incidents + res.Runs + res.Actions + res.Quarantine + res.Blocks
		return res, nil
	}

	res.Signals = dropAll(&Signal{})
	res.Incidents = dropAll(&Incident{})
	res.Runs = dropAll(&Run{})
	res.Quarantine = dropAll(&QuarantineItem{})
	if all {
		res.Actions = dropAll(&ActionLog{})
		res.Blocks = dropAll(&BlockedIP{})
	}

	// A reset means "start clean": clear the policy cooldowns too.
	s.db.Model(&TriggerPolicy{}).Where("1 = 1").Update("last_run_at", nil)

	res.Total = res.Signals + res.Incidents + res.Runs + res.Actions + res.Quarantine + res.Blocks
	return res, nil
}

// startRetention runs the cleanup once an hour.
func (s *Service) startRetention(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		first := time.After(3 * time.Minute)
		for {
			select {
			case <-ctx.Done():
				return
			case <-first:
				s.sweep()
			case <-t.C:
				s.sweep()
			}
		}
	}()
}

func (s *Service) sweep() {
	res, err := s.Purge("all", false)
	if err != nil {
		slog.Warn("eventcenter: retention purge failed", "error", err)
		return
	}
	if res.Total > 0 {
		slog.Info("eventcenter: retention removed",
			"signals", res.Signals, "incidents", res.Incidents, "actions", res.Actions,
			"runs", res.Runs, "quarantine", res.Quarantine, "blocks", res.Blocks)
	}
}
