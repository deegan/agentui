// Package sources reads local agent files and combines them into usage snapshots.
package sources

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"agentui/internal/config"
	"agentui/internal/hosts"
	"agentui/internal/usage"
)

// Collector reuses incremental readers between successive scans.
type Collector struct {
	logs     logReader
	agy      agyReader
	openCode openCodeReader
}

// Scan reads local agent activity and quotas. Calls on one collector must be serialized.
func (c *Collector) Scan(p config.Paths) usage.Snapshot {
	var result usage.Snapshot
	var sessions []usage.Session
	add := func(name string, read func(string) ([]usage.Session, error), root string) {
		list, err := read(root)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			result.Warnings = append(result.Warnings, name+" logs: "+err.Error())
		}
		sessions = append(sessions, list...)
	}
	add(usage.Claude, c.logs.readClaude, p.Claude)
	add(usage.Codex, c.logs.readCodex, p.Codex)
	add(usage.Agy, c.agy.readAgy, p.Agy)
	add(usage.OpenCode, c.openCode.readOpenCode, p.OpenCode)
	project, _ := os.Getwd()
	oc, err := readOpenCodeConfig(p.OpenCodeConfig, project)
	result.OpenCode = oc
	if err != nil {
		result.Warnings = append(result.Warnings, "OpenCode config: "+err.Error())
	}
	sessions = hosts.Mark(sessions, p.Herdr, p.Claude, p.Codex, p.Agy)
	result.At = time.Now()
	for _, name := range usage.Providers {
		a := usage.Account{Provider: name}
		if err := readLimits(&a, filepath.Join(p.Usage, name+".json")); err != nil && !os.IsNotExist(err) {
			result.Warnings = append(result.Warnings, name+" quotas: "+err.Error())
		}
		// Omarchy also writes empty records for agents that aren't installed.
		// The optional last card needs real configuration, a session or a quota.
		if name == usage.OpenCode && !oc.Found && a.Short == nil && a.Weekly == nil && a.Monthly == nil &&
			!slices.ContainsFunc(sessions, func(s usage.Session) bool { return s.Provider == usage.OpenCode }) {
			continue
		}
		result.Accounts = append(result.Accounts, a)
	}
	result.Aggregate(sessions)
	return result
}

// Omarchy stores fractions used, while Codex logs store percentages.
// Only use general account windows, excluding model-specific limits.
func readLimits(a *usage.Account, path string) error {
	var record struct {
		TierLabel       string
		UpdatedAt       time.Time
		LimitsFetchedAt int64
		LimitsStale     bool
		Limits          []struct {
			Label    string
			Percent  *float64
			ResetsAt string
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &record); err != nil {
		return err
	}
	a.Tier = record.TierLabel
	at := record.UpdatedAt
	if record.LimitsFetchedAt > 0 {
		at = time.UnixMilli(record.LimitsFetchedAt)
	}
	for _, v := range record.Limits {
		if v.Percent == nil || *v.Percent < 0 {
			continue
		}
		reset, _ := time.Parse(time.RFC3339, v.ResetsAt)
		l := &usage.Limit{Used: *v.Percent, At: at, Reset: reset, Stale: record.LimitsStale}
		switch strings.ToLower(strings.Split(v.Label, " (")[0]) {
		case "session", "rolling":
			a.Short = l
		case "weekly":
			a.Weekly = l
		case "monthly":
			a.Monthly = l
		}
	}
	return nil
}
