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

// Public pane numbers restart in each persistent Herdr session.
type herdrPane struct{ provider, session, pane string }

type savedPane struct {
	id, name, dir, label string
}

func (p savedPane) apply(s *usage.Session, key herdrPane) {
	s.Saved, s.Host, s.Pane = true, "Herdr", key.pane
	s.HerdrSession, s.HerdrLabel = key.session, p.label
	if p.name != "" {
		s.Name = p.name
	}
	if s.Dir == "" {
		s.Dir = p.dir
	}
}

type hostIndex struct {
	rows   []usage.Session
	byID   map[hostKey]int
	byPane map[herdrPane]savedPane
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
	h := hostIndex{sessions, make(map[hostKey]int), make(map[herdrPane]savedPane)}
	for i, s := range sessions {
		h.byID[hostKey{s.Provider, s.ID}] = i
	}
	h.herdr(herdrFile)
	h.locks(usage.Codex, codexRoot, "thread-writer-locks")
	h.locks(usage.Agy, agyRoot, "presence")
	h.scanProcesses(claudeRoot, proc)
	// A managed pane can exist before Herdr knows its conversation ID.
	// Keep it separate from usage logs unless a live client identified it.
	for key, p := range h.byPane {
		if p.id == "" {
			s := h.row(key.provider, "herdr:"+key.session+":"+key.pane)
			s.PaneOnly = true
			p.apply(s, key)
		}
	}
	return h.rows
}

func (h *hostIndex) herdr(path string) {
	if path == "" {
		return
	}
	dir := filepath.Dir(path)
	if filepath.Base(filepath.Dir(dir)) == "sessions" {
		h.readHerdr(path, filepath.Base(dir))
		return
	}
	h.readHerdr(path, "default")
	if filepath.Base(path) != "session.json" {
		return
	}
	// Named sessions are siblings of the default file, which may be absent.
	root := filepath.Join(dir, "sessions")
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		if entry.IsDir() {
			h.readHerdr(filepath.Join(root, entry.Name(), "session.json"), entry.Name())
		}
	}
}

func (h *hostIndex) readHerdr(path, session string) {
	var data struct {
		Workspaces []struct {
			ID      string
			Label   string         `json:"custom_name"`
			Numbers map[string]int `json:"public_pane_numbers"`
			Tabs    []struct {
				Panes map[string]struct {
					Cwd     string
					Managed string                              `json:"managed_agent_kind"`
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
	// A workspace title is useful for generated session names. Only use
	// it as a subtitle when the saved workspaces agree on one title.
	var label string
	for _, w := range data.Workspaces {
		if w.Label != "" {
			if label != "" && label != w.Label {
				label = ""
				break
			}
			label = w.Label
		}
	}
	for _, w := range data.Workspaces {
		for _, t := range w.Tabs {
			for k, p := range t.Panes {
				key := herdrPane{provider: p.Managed, session: session}
				if n := w.Numbers[k]; n > 0 && w.ID != "" {
					key.pane = w.ID + ":p" + strconv.Itoa(n)
				}
				info := savedPane{name: p.Name, dir: p.Cwd, label: label}
				if a := p.Session; a.Kind == "id" && a.Value != "" {
					key.provider, info.id = a.Agent, a.Value
				}
				if !slices.Contains(usage.Providers[:], key.provider) {
					continue
				}
				if info.id != "" {
					info.apply(h.row(key.provider, info.id), key)
				}
				if key.pane != "" {
					h.byPane[key] = info
				}
			}
		}
	}
}

// Only retain pane markers. REX_SERVER can be configured outside a Rex
// terminal. REX_BLOCK replaced REX_SESSION in newer versions.
func terminalMarkers(raw []byte) (host, pane, session string) {
	var herdr, rex bool
	var block, socket string
	for kv := range bytes.SplitSeq(raw, []byte{0}) {
		k, v, ok := bytes.Cut(kv, []byte{'='})
		if !ok || len(v) == 0 {
			continue
		}
		switch string(k) {
		case "HERDR_ENV":
			herdr = herdr || string(v) == "1"
		case "HERDR_PANE_ID":
			herdr, pane = true, string(v)
		case "HERDR_SESSION":
			session = string(v)
		case "HERDR_SOCKET_PATH":
			socket = string(v)
		case "REX_BLOCK", "REX_SESSION":
			rex = true
			if len(v) > 8 && (string(k) == "REX_BLOCK" || block == "") &&
				(bytes.HasPrefix(v, []byte("block:")) || bytes.HasPrefix(v, []byte("session:"))) {
				block = string(v[len(v)-8:])
			}
		}
	}
	switch {
	case herdr && rex:
		host = "Herdr+Rex"
	case herdr:
		host = "Herdr"
	case rex:
		host, pane = "Rex", block
	}
	if !herdr {
		session = ""
	} else if session == "" {
		session = "default"
		dir := filepath.Dir(socket)
		if filepath.Base(filepath.Dir(dir)) == "sessions" {
			session = filepath.Base(dir)
		}
	}
	return host, pane, session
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
