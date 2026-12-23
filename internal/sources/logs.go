package sources

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"agentui/internal/usage"
)

// Cache parsed usage, never prompt text or tool results. Each refresh visits
// directory entries but only reads new bytes from changed logs.
type logReader struct {
	claudeFiles, codexFiles map[string]*usageLog
}

type usageLog struct {
	usage.Session
	info   os.FileInfo
	offset int64
	seen   map[string]int

	// Claude saves cumulative costs without a timestamp of their own.
	stamp time.Time
	costs []claudeCost

	// Codex rollouts can begin with a copy of the parent conversation.
	line, historyStart int
	started            time.Time
	hasRecords         bool
	cumulative         codexUsage
}

func (l *logReader) readClaude(root string) ([]usage.Session, error) {
	sessions, err := readLogs(usage.Claude, root, "projects", &l.claudeFiles)
	// Reconcile against fresh copies. Child logs can advance independently,
	// so storing the difference in a cached file would overcount on refresh.
	groups := make(map[string][]claudeCost)
	for _, file := range l.claudeFiles {
		for _, cost := range file.costs {
			if cost.At.IsZero() {
				cost.At = file.info.ModTime()
			}
			groups[cost.start] = append(groups[cost.start], cost)
		}
	}
	addClaudeCosts(sessions, groups)
	return sessions, err
}

func (l *logReader) readCodex(root string) ([]usage.Session, error) {
	return readLogs(usage.Codex, root, "sessions", &l.codexFiles)
}

func readLogs(provider, root, subdir string, cache *map[string]*usageLog) ([]usage.Session, error) {
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, "."+provider)
	}
	var sessions []usage.Session
	var firstErr error
	files := make(map[string]*usageLog)
	claudeIDs := make(map[string]bool)
	fail := func(err error) error {
		if firstErr == nil && !errors.Is(err, os.ErrNotExist) {
			firstErr = err
		}
		return nil // A missing log must not hide other sessions.
	}
	_ = filepath.WalkDir(filepath.Join(root, subdir), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fail(err)
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fail(err)
		}
		f := (*cache)[path]
		if f == nil || !os.SameFile(info, f.info) || info.Size() < f.info.Size() ||
			(info.Size() == f.info.Size() && !info.ModTime().Equal(f.info.ModTime())) {
			f = &usageLog{Session: usage.Session{Provider: provider}, seen: make(map[string]int)}
		}
		if f.info == nil || f.info.Size() != info.Size() {
			if err := f.read(path, info.Size()); err != nil {
				return fail(err)
			}
			f.info = info
		}
		files[path] = f
		if f.ID != "" {
			s := f.Session
			if s.Last.IsZero() {
				s.Last = info.ModTime()
			}
			if provider == usage.Claude {
				// Forks can repeat whole messages. Filter the returned copy
				// so an original transcript disappearing won't erase usage.
				s.Events = slices.Clone(s.Events)
				for id, idx := range f.seen {
					if claudeIDs[id] {
						s.Events[idx] = usage.Event{}
					}
					claudeIDs[id] = true
				}
				s.Events = slices.DeleteFunc(s.Events, func(e usage.Event) bool { return e == (usage.Event{}) })
			}
			// A consumer can append child events without touching the cache.
			s.Events = s.Events[:len(s.Events):len(s.Events)]
			sessions = append(sessions, s)
		}
		return nil
	})
	*cache = files
	return sessions, firstErr
}

func (f *usageLog) read(path string, size int64) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	// Limit reads to the stat snapshot, even if a writer is very active.
	r := bufio.NewReaderSize(io.NewSectionReader(file, f.offset, size-f.offset), 64<<10)
	const maxLine = 8 << 20
	var prefix []byte
	n := 0
	for {
		part, err := r.ReadSlice('\n')
		n += len(part)
		if err == bufio.ErrBufferFull {
			if n <= maxLine {
				prefix = append(prefix, part...)
			}
			continue
		}
		line := part
		if prefix != nil {
			line = append(prefix, part...)
		}
		// Leave unfinished records for the next refresh.
		if err == io.EOF && (n == 0 || !json.Valid(line)) {
			return nil
		}
		if err != nil && err != io.EOF {
			return err
		}
		f.offset += int64(n)
		if n <= maxLine && len(bytes.TrimSpace(line)) > 0 {
			if f.Provider == usage.Claude {
				f.claudeLine(line)
			} else {
				f.codexLine(line)
			}
		}
		f.line++
		prefix, n = nil, 0
	}
}

func (f *usageLog) record(id string, at time.Time, t usage.Tokens) {
	if _, seen := f.seen[id]; t.Total() <= 0 || seen {
		return
	}
	if id != "" {
		f.seen[id] = len(f.Events)
	}
	f.Events = append(f.Events, usage.Event{At: at, Tokens: t})
	f.ContextUsed = t.Total()
}

type claudeCost struct {
	start, session string
	usage.Event
}

// A resume or fork can save the same running counters under a different
// session ID. Within each startTime, subtract all replies through each save
// (including child agents) and any previously attributed non-reply usage.
func addClaudeCosts(sessions []usage.Session, groups map[string][]claudeCost) {
	owners := make(map[string]*usage.Session)
	replies := make(map[string][]usage.Event)
	for i := range sessions {
		s := &sessions[i]
		owners[s.ID] = s
		id := s.ID
		if s.Parent != "" {
			id = s.Parent
		}
		replies[id] = append(replies[id], s.Events...)
	}
	for _, costs := range groups {
		var events []usage.Event
		included := make(map[string]bool)
		for _, c := range costs {
			if !included[c.session] {
				events = append(events, replies[c.session]...)
				included[c.session] = true
			}
		}
		slices.SortFunc(events, func(a, b usage.Event) int { return a.At.Compare(b.At) })
		slices.SortFunc(costs, func(a, b claudeCost) int {
			return cmp.Or(a.At.Compare(b.At), strings.Compare(a.session, b.session))
		})
		var counted usage.Tokens
		for _, c := range costs {
			for len(events) > 0 && !events[0].At.After(c.At) {
				counted.Add(events[0].Tokens)
				events = events[1:]
			}
			extra := usage.Tokens{
				Input: max(0, c.Input-counted.Input), Output: max(0, c.Output-counted.Output),
				Read: max(0, c.Read-counted.Read), Write: max(0, c.Write-counted.Write),
			}
			if s := owners[c.session]; s != nil && extra.Total() > 0 {
				s.Events = append(s.Events, usage.Event{At: c.At, Tokens: extra, EstimatedTime: true})
				counted.Add(extra)
			}
		}
	}
}

var claudeTimestamp = regexp.MustCompile(`^"timestamp"\s*:\s*"([^"]{1,48})"`)

func (f *usageLog) claudeLine(line []byte) {
	if i := bytes.LastIndex(line, []byte(`"timestamp"`)); i >= 0 {
		if stamp := claudeTimestamp.FindSubmatch(line[i:]); stamp != nil {
			if at, err := time.Parse(time.RFC3339Nano, string(stamp[1])); err == nil {
				f.stamp = at
			}
		}
	}
	// Most bytes in Claude transcripts are tool outputs or request blobs.
	if !bytes.Contains(line, []byte(`"assistant"`)) && !bytes.Contains(line, []byte(`"cost-state"`)) &&
		(f.ID != "" || !bytes.Contains(line, []byte(`"user"`))) {
		return
	}
	var row struct {
		Type, SessionID, AgentID, Cwd, RequestID string
		Timestamp                                time.Time
		StartTime                                json.Number
		ModelUsage                               map[string]struct {
			InputTokens, OutputTokens, CacheReadInputTokens, CacheCreationInputTokens int64
		}
		Message struct {
			Model, ID string
			Usage     struct {
				Input  int64 `json:"input_tokens"`
				Output int64 `json:"output_tokens"`
				Read   int64 `json:"cache_read_input_tokens"`
				Write  int64 `json:"cache_creation_input_tokens"`
			}
		}
	}
	if json.Unmarshal(line, &row) != nil {
		return
	}
	if row.Type == "cost-state" && row.StartTime != "" && row.SessionID != "" {
		if f.ID == "" {
			f.ID = row.SessionID
		}
		c := claudeCost{start: string(row.StartTime), session: row.SessionID, Event: usage.Event{At: f.stamp}}
		for _, u := range row.ModelUsage {
			c.Add(usage.Tokens{Input: u.InputTokens, Output: u.OutputTokens, Read: u.CacheReadInputTokens, Write: u.CacheCreationInputTokens})
		}
		f.costs = append(f.costs, c)
		return
	}
	if row.Type != "assistant" && row.Type != "user" {
		return
	}
	if row.SessionID != "" {
		f.ID = row.SessionID
		if row.AgentID != "" {
			f.ID, f.Parent = row.AgentID, row.SessionID
		}
	}
	if row.Cwd != "" {
		f.Dir = row.Cwd
	}
	f.Last = row.Timestamp
	if row.Type != "assistant" || row.Message.Model == "<synthetic>" {
		return
	}
	if row.Message.Model != "" {
		f.Model = row.Message.Model
	}
	// Claude writes one assistant row per content block in a single request.
	u := row.Message.Usage
	id := row.Message.ID
	if row.RequestID != "" {
		id += ":" + row.RequestID
	}
	f.record(id, row.Timestamp, usage.Tokens{Input: u.Input, Output: u.Output, Read: u.Read, Write: u.Write})
}

type codexUsage struct {
	Input  int64 `json:"input_tokens"`
	Output int64 `json:"output_tokens"`
	Read   int64 `json:"cached_input_tokens"`
	Write  int64 `json:"cache_write_input_tokens"`
	Total  int64 `json:"total_tokens"`
}

func (u codexUsage) tokens() usage.Tokens {
	// Codex includes cache in input and reasoning in output.
	return usage.Tokens{Input: max(0, u.Input-u.Read-u.Write), Output: u.Output, Read: u.Read, Write: u.Write}
}

type codexWindow struct {
	Used    *float64 `json:"used_percent"`
	Minutes int      `json:"window_minutes"`
	Reset   int64    `json:"resets_at"`
}

func (f *usageLog) codexLine(line []byte) {
	if bytes.Contains(line, []byte(`"response_item"`)) || bytes.Contains(line, []byte(`"item_completed"`)) {
		return
	}
	var row struct {
		Type      string
		Timestamp time.Time
		Payload   struct {
			Type, ID, Cwd, Model string
			Timestamp            time.Time
			Parent               string `json:"parent_thread_id"`
			Fork                 string `json:"forked_from_id"`
			Source               json.RawMessage
			HistoryStart         int    `json:"subagent_history_start_ordinal"`
			Window               int64  `json:"model_context_window"`
			Thread               string `json:"thread_id"`
			Response             string `json:"response_id"`
			Usage                codexUsage
			Info                 struct {
				Total  codexUsage `json:"total_token_usage"`
				Last   codexUsage `json:"last_token_usage"`
				Window int64      `json:"model_context_window"`
			}
			Limits struct {
				ID                 string `json:"limit_id"`
				Primary, Secondary *codexWindow
			} `json:"rate_limits"`
		}
	}
	if json.Unmarshal(line, &row) != nil {
		return
	}
	p := row.Payload
	if row.Type == "session_meta" {
		if f.ID != "" {
			return // Nested metadata belongs to the inherited history.
		}
		f.ID, f.Parent, f.Dir = p.ID, p.Parent, p.Cwd
		f.historyStart, f.started, f.Last = p.HistoryStart, p.Timestamp, p.Timestamp
		// Earlier versions stored the parent only in the launch source.
		if f.Parent == "" && len(p.Source) > 0 && p.Source[0] == '{' {
			var source map[string]map[string]struct {
				Parent string `json:"parent_thread_id"`
			}
			if json.Unmarshal(p.Source, &source) == nil {
				f.Parent = source["subagent"]["thread_spawn"].Parent
			}
		}
		if f.Parent == "" && p.HistoryStart > 0 {
			f.Parent = p.Fork
		}
		return
	}
	if f.line < f.historyStart || (!row.Timestamp.IsZero() && row.Timestamp.Before(f.started)) ||
		(p.Thread != "" && p.Thread != f.ID) {
		return
	}
	switch row.Type {
	case "turn_context":
		if p.Cwd != "" {
			f.Dir = p.Cwd
		}
		if p.Model != "" {
			f.Model = p.Model
		}
	case "token_usage_record":
		// A resumed legacy session can switch formats mid-file. The new
		// record precedes its token_count, so keep earlier legacy turns.
		f.hasRecords = true
		if p.Model != "" {
			f.Model = p.Model
		}
		f.record(p.Response, row.Timestamp, p.Usage.tokens())
	case "event_msg":
		switch p.Type {
		case "task_started":
			f.Status = "working"
			if p.Window > 0 {
				f.ContextMax = p.Window
			}
		case "task_complete", "turn_aborted":
			f.Status = "idle"
		case "token_count":
			if p.Info.Window > 0 {
				f.ContextMax = p.Info.Window
			}
			if p.Info.Last.Total > 0 {
				f.ContextUsed = p.Info.Last.Total
			}
			if !f.hasRecords {
				f.snapshot(row.Timestamp, p.Info.Total, p.Info.Last)
			}
			if p.Limits.ID == "" || p.Limits.ID == usage.Codex {
				f.window(p.Limits.Primary, row.Timestamp)
				f.window(p.Limits.Secondary, row.Timestamp)
			}
		default:
			return
		}
	default:
		return
	}
	f.Last = row.Timestamp
}

// Older Codex versions wrote repeating token_count snapshots without
// per-response records. Prefer the actual turn, falling back to the delta.
func (f *usageLog) snapshot(at time.Time, total, last codexUsage) {
	old := f.cumulative
	if total != (codexUsage{}) {
		if total == old {
			return
		}
		f.cumulative = total
	}
	if last.tokens().Total() == 0 && total.Input >= old.Input && total.Output >= old.Output {
		last = codexUsage{Input: total.Input - old.Input, Output: total.Output - old.Output,
			Read: max(0, total.Read-old.Read), Write: max(0, total.Write-old.Write)}
	}
	f.record("", at, last.tokens())
}

func (f *usageLog) window(w *codexWindow, at time.Time) {
	if w == nil || w.Used == nil {
		return
	}
	l := &usage.Limit{At: at, Used: *w.Used / 100}
	if w.Reset > 0 {
		l.Reset = time.Unix(w.Reset, 0)
	}
	switch w.Minutes {
	case 300:
		f.Short = l
	case 10080:
		f.Weekly = l
	}
}
