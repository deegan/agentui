package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

type hostKey struct{ provider, id string }

type hostIndex struct {
	rows   []Session
	byID   map[hostKey]int
	byPane map[hostKey]string
}

func (h *hostIndex) row(provider, id string) *Session {
	key := hostKey{provider, id}
	if i, ok := h.byID[key]; ok {
		return &h.rows[i]
	}
	h.byID[key] = len(h.rows)
	h.rows = append(h.rows, Session{Provider: provider, ID: id})
	return &h.rows[len(h.rows)-1]
}

func markHosts(sessions []Session, herdrFile, claudeRoot, codexRoot, agyRoot string) []Session {
	markOpenCodeTabs(sessions)
	return discoverHosts(sessions, herdrFile, claudeRoot, codexRoot, agyRoot, "/proc")
}

// OpenCode 2 persists its TUI tabs after exit. Only mark IDs that also
// exist in the configured data store. A tab alone is not proof of liveness.
func markOpenCodeTabs(sessions []Session) {
	byID := make(map[string]*Session)
	for i := range sessions {
		if s := &sessions[i]; s.Provider == opencode && s.Parent == "" {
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

func discoverHosts(sessions []Session, herdrFile, claudeRoot, codexRoot, agyRoot, proc string) []Session {
	h := hostIndex{sessions, make(map[hostKey]int), make(map[hostKey]string)}
	for i, s := range sessions {
		h.byID[hostKey{s.Provider, s.ID}] = i
	}
	h.herdr(herdrFile)
	h.locks(codex, codexRoot, "thread-writer-locks")
	h.locks(agy, agyRoot, "presence")
	registered := h.claudeRegistry(claudeRoot, proc)
	dirs, _ := os.ReadDir(proc)
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || !d.IsDir() {
			continue
		}
		dir := filepath.Join(proc, d.Name())
		comm, _ := os.ReadFile(filepath.Join(dir, "comm"))
		provider := strings.TrimSpace(string(comm))
		if registered[pid] != "" {
			provider = claude
		}
		switch provider {
		case claude, codex, agy:
			h.process(dir, provider, pid, registered[pid])
		case opencode, "opencode-cli", "opencode-ai", "opencode-tui", "opencode-v2", "opencode-linux-":
			h.process(dir, opencode, pid, "")
		}
	}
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
				if a.Kind != "id" || a.Value == "" || !slices.Contains(providers[:], a.Agent) {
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
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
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
	ns, _ := os.Readlink(filepath.Join(proc, "self/ns/pid"))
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
			s := h.row(claude, r.SessionID)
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
		s := h.row(claude, r.SessionID)
		s.Status, s.Live, s.PID = r.Status, true, pid
		if s.Dir == "" {
			s.Dir = r.Cwd
		}
	}
	return registered
}

// Only retain pane markers. REX_SERVER can be configured outside a Rex
// terminal. REX_BLOCK replaced REX_SESSION in newer versions.
func terminalMarkers(raw []byte) (host, pane string) {
	var herdr, rex bool
	var block string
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
	return host, pane
}

// A direct client can hold its own conversation lock. This distinguishes
// multiple agents launched from the same directory without guessing by age.
func (h *hostIndex) openConversation(dir, provider string) string {
	subdir := "thread-writer-locks"
	if provider == agy {
		subdir = "presence"
	}
	var match string
	fd := filepath.Join(dir, "fd")
	files, _ := os.ReadDir(fd)
	for _, file := range files {
		path, _ := os.Readlink(filepath.Join(fd, file.Name()))
		id, ok := strings.CutSuffix(filepath.Base(path), ".lock")
		if !ok || filepath.Base(filepath.Dir(path)) != subdir {
			continue
		}
		if i, ok := h.byID[hostKey{provider, id}]; ok && h.rows[i].Live && h.rows[i].Parent == "" {
			if match != "" && match != id {
				return ""
			}
			match = id
		}
	}
	return match
}

// Shared OpenCode services can inherit their launcher's terminal. Only
// attribute interactive clients, and never treat prompt text as CLI flags.
func openCodeCLI(args [][]byte) (string, bool) {
	var id string
	for i := 0; i < len(args); i++ {
		key, value, inline := strings.Cut(string(args[i]), "=")
		switch key {
		case "--":
			return id, true
		case "--session", "-s":
			if !inline && i+1 < len(args) {
				i++
				value = string(args[i])
			}
			id = value
		case "--server", "--agent", "--prompt", "--model", "-m", "--log-level", "--port", "--hostname", "--dir":
			if !inline {
				i++
			}
		case "serve", "service", "web", "worker", "run", "acp", "api", "debug", "auth", "mcp",
			"plugin", "models", "stats", "session", "reload", "machine", "pair", "upgrade", "update",
			"uninstall", "export", "import", "db", "completion", "--version", "-v", "--help", "-h":
			return "", false
		}
	}
	return id, true
}

// Without a pane or session ID, a shared database cannot tell which
// conversation a TUI selected. Only match a unique open or saved root.
func (h *hostIndex) openCodeInDir(cwd string) (string, bool) {
	var match string
	found := false
	for _, s := range h.rows {
		if s.Provider != opencode || s.Parent != "" || s.Dir != cwd {
			continue
		}
		found = true
		if s.PID != 0 || s.Host != "" || !(s.Saved || s.Live) {
			continue
		}
		if match != "" {
			return "", false
		}
		match = s.ID
	}
	// With no recorded sessions yet, still show the new CLI as a PID row.
	return match, match != "" || !found
}

func (h *hostIndex) process(dir, provider string, pid int, id string) {
	stat := processStat(dir)
	if stat == nil || id == "" && stat[4] == "0" {
		return // detached helpers are not interactive sessions
	}
	if info, err := os.Stat(dir); err != nil || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "cmdline"))
	args := bytes.Split(raw, []byte{0})
	if len(args[0]) == 0 || filepath.Base(string(args[0])) == "codex-linux-sandbox" {
		return
	}
	if len(args) > 1 {
		switch string(args[1]) {
		case "app-server", "app-server-daemon", "mcp-server", "daemon", "--version", "--help":
			return
		}
	}
	env, err := os.ReadFile(filepath.Join(dir, "environ"))
	if err != nil && id == "" {
		return
	}
	host, pane := terminalMarkers(env)
	if id == "" && (provider == codex || provider == agy) {
		id = h.openConversation(dir, provider)
	}
	if id == "" && strings.Contains(host, "Herdr") {
		id = h.byPane[hostKey{provider, pane}]
	}
	cwd, _ := os.Readlink(filepath.Join(dir, "cwd"))
	if provider == opencode {
		target, interactive := openCodeCLI(args[1:])
		if !interactive {
			return
		}
		if id == "" && target != "" {
			if _, ok := h.byID[hostKey{provider, target}]; ok {
				id = target
			}
		} else if id == "" && cwd != "" {
			var ok bool
			id, ok = h.openCodeInDir(cwd)
			if !ok {
				return
			}
		}
	} else if id == "" {
		// Prefer a specific resume target over a working-directory match.
		for i := 1; i+1 < len(args); i++ {
			switch string(args[i]) {
			case "resume", "--resume", "--session-id", "-r":
				if _, ok := h.byID[hostKey{provider, string(args[i+1])}]; ok {
					id = string(args[i+1])
				}
			}
		}
	}
	if id == "" && cwd != "" && provider != opencode {
		// Shared Codex daemons own the writer locks. Only associate a client
		// when there is one open top-level conversation in its directory.
		for _, s := range h.rows {
			if s.Live && s.Provider == provider && s.PID == 0 && s.Dir == cwd && s.Parent == "" && s.Host == "" {
				if id != "" {
					id = ""
					break
				}
				id = s.ID
			}
		}
	}
	if id == "" {
		id = "pid-" + strconv.Itoa(pid)
	}
	s := h.row(provider, id)
	s.PID, s.Live = pid, true
	if host != "" {
		s.Host, s.Pane = host, pane
	}
	if s.Dir == "" {
		s.Dir = cwd
	}
}
