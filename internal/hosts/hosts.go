// Package hosts matches local agent sessions to terminal panes and open clients.
package hosts

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"agentui/internal/usage"
)

type hostKey struct{ provider, id string }

type hostIndex struct {
	rows   []usage.Session
	byID   map[hostKey]int
	byPane map[hostKey]string
}

func (h *hostIndex) row(provider, id string) *usage.Session {
	key := hostKey{provider, id}
	if i, ok := h.byID[key]; ok {
		return &h.rows[i]
	}
	h.byID[key] = len(h.rows)
	h.rows = append(h.rows, usage.Session{Provider: provider, ID: id})
	return &h.rows[len(h.rows)-1]
}

// Mark updates known sessions in place and appends any additional sessions
// discovered from saved panes, locks, registries, and visible clients.
func Mark(sessions []usage.Session, herdrFile, claudeRoot, codexRoot, agyRoot string) []usage.Session {
	markOpenCodeTabs(sessions)
	return discoverHosts(sessions, herdrFile, claudeRoot, codexRoot, agyRoot, "/proc")
}

// OpenCode 2 persists its TUI tabs after exit. Only mark IDs that also
// exist in the configured data store. A tab alone is not proof of liveness.
func markOpenCodeTabs(sessions []usage.Session) {
	byID := make(map[string]*usage.Session)
	for i := range sessions {
		if s := &sessions[i]; s.Provider == usage.OpenCode && s.Parent == "" {
			byID[s.ID] = s
		}
	}
	if len(byID) == 0 {
		return
	}
	root := os.Getenv("XDG_STATE_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		root = filepath.Join(home, ".local", "state")
	}
	type group struct {
		Tabs []struct{ SessionID string }
	}
	var tabs struct {
		Global group
		Cwd    map[string]group
	}
	b, err := os.ReadFile(filepath.Join(root, "opencode/latest/tui/tabs.json"))
	if err != nil || json.Unmarshal(b, &tabs) != nil {
		return
	}
	mark := func(g group) {
		for _, t := range g.Tabs {
			if s := byID[t.SessionID]; s != nil {
				s.Saved = true
			}
		}
	}
	mark(tabs.Global)
	for _, g := range tabs.Cwd {
		mark(g)
	}
}

func discoverHosts(sessions []usage.Session, herdrFile, claudeRoot, codexRoot, agyRoot, proc string) []usage.Session {
	h := hostIndex{sessions, make(map[hostKey]int), make(map[hostKey]string)}
	for i, s := range sessions {
		h.byID[hostKey{s.Provider, s.ID}] = i
	}
	h.herdr(herdrFile)
	h.locks(usage.Codex, codexRoot, "thread-writer-locks")
	h.locks(usage.Agy, agyRoot, "presence")
	h.scanProcesses(claudeRoot, proc)
	return h.rows
}

func (h *hostIndex) herdr(path string) {
	var data struct {
		Workspaces []struct {
			ID      string
			Numbers map[string]int `json:"public_pane_numbers"`
			Tabs    []struct {
				Panes map[string]struct {
					Cwd     string
					Name    string                              `json:"agent_name"`
					Session struct{ Agent, Kind, Value string } `json:"agent_session"`
				}
			}
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &data) != nil {
		return
	}
	for _, w := range data.Workspaces {
		for _, t := range w.Tabs {
			for k, p := range t.Panes {
				a := p.Session
				if a.Kind != "id" || a.Value == "" || !slices.Contains(usage.Providers[:], a.Agent) {
					continue
				}
				s := h.row(a.Agent, a.Value)
				s.Saved, s.Host = true, "Herdr"
				if p.Name != "" {
					s.Name = p.Name
				}
				if n := w.Numbers[k]; n > 0 {
					s.Pane = w.ID + ":p" + strconv.Itoa(n)
					h.byPane[hostKey{a.Agent, s.Pane}] = s.ID
				}
				if s.Dir == "" {
					s.Dir = p.Cwd
				}
			}
		}
	}
}

// A lock file may outlive its owner. Only a conflicting exclusive lock
// indicates an open conversation, which can include an idle app-server thread.
func (h *hostIndex) locks(provider, root, subdir string) {
	if root == "" {
		return
	}
	dir := filepath.Join(root, subdir)
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".lock")
		if !ok || id == "" || id[0] == '.' || !file.Type().IsRegular() {
			continue
		}
		f, err := os.Open(filepath.Join(dir, file.Name()))
		if err != nil {
			continue
		}
		held := hasExclusiveLock(f)
		f.Close()
		if held {
			s := h.row(provider, id)
			s.Live = true
			if s.Status == "" {
				s.Status = "open"
			}
		}
	}
}

// /proc/PID/stat has a parenthesized comm field that can contain spaces.
func processStat(dir string) []string {
	raw, _ := os.ReadFile(filepath.Join(dir, "stat"))
	fields := strings.Fields(string(raw[bytes.LastIndexByte(raw, ')')+1:]))
	if len(fields) < 20 || fields[0] == "Z" {
		return nil
	}
	return fields
}

func (h *hostIndex) claudeRegistry(root, proc string) map[int]string {
	registered := make(map[int]string)
	if root == "" {
		return registered
	}
	dir := filepath.Join(root, "sessions")
	var ns string
	if proc != "" {
		ns, _ = os.Readlink(filepath.Join(proc, "self/ns/pid"))
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		pid, err := strconv.Atoi(strings.TrimSuffix(f.Name(), ".json"))
		if err != nil || pid <= 0 || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		var r struct {
			SessionID, Kind, Cwd, Status, ProcStart, PIDDomain string
			PID                                                int
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil || json.Unmarshal(b, &r) != nil || r.PID != pid || r.SessionID == "" || r.Kind != "interactive" {
			continue
		}
		// In a sandbox the PID can refer to an unrelated process or be invisible.
		if ns == "" || strings.Contains(r.PIDDomain, "pid:[") && !strings.HasSuffix(r.PIDDomain, ns) {
			s := h.row(usage.Claude, r.SessionID)
			s.Saved = true
			if s.Dir == "" {
				s.Dir = r.Cwd
			}
			continue
		}
		stat := processStat(filepath.Join(proc, strconv.Itoa(pid)))
		if stat == nil || r.ProcStart != "" && stat[19] != r.ProcStart {
			continue
		}
		registered[pid] = r.SessionID
		s := h.row(usage.Claude, r.SessionID)
		s.Status, s.Live, s.PID = r.Status, true, pid
		if s.Dir == "" {
			s.Dir = r.Cwd
		}
	}
	return registered
}
