package hosts

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"agentui/internal/usage"
)

func (h *hostIndex) scanProcesses(claudeRoot, proc string) {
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
			provider = usage.Claude
		}
		switch provider {
		case usage.Claude, usage.Codex, usage.Agy:
			h.process(dir, provider, pid, registered[pid])
		case usage.OpenCode, "opencode-cli", "opencode-ai", "opencode-tui", "opencode-v2", "opencode-linux-":
			h.process(dir, usage.OpenCode, pid, "")
		}
	}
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
	if provider == usage.Agy {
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
		if s.Provider != usage.OpenCode || s.Parent != "" || s.Dir != cwd {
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
	if id == "" && (provider == usage.Codex || provider == usage.Agy) {
		id = h.openConversation(dir, provider)
	}
	if id == "" && strings.Contains(host, "Herdr") {
		id = h.byPane[hostKey{provider, pane}]
	}
	cwd, _ := os.Readlink(filepath.Join(dir, "cwd"))
	if provider == usage.OpenCode {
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
	if id == "" && cwd != "" && provider != usage.OpenCode {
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
