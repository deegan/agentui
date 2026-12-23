package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"agentui/internal/usage"
)

func exact(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (m Model) inspect(r usage.SessionRow, height int) []string {
	color := m.cfg.Colors[r.Provider]
	host := field(strings.TrimSpace(r.Host + " " + r.Pane))
	if r.HerdrSession != "" {
		host += "  ·  " + clean(r.HerdrSession)
	}
	if r.PID > 0 {
		host += fmt.Sprintf("  ·  PID %d", r.PID)
	}
	ctx := "unavailable"
	if r.ContextUsed > 0 {
		ctx = exact(r.ContextUsed) + " tokens"
		if r.ContextMax > 0 {
			ctx = exact(r.ContextUsed) + " / " + exact(r.ContextMax) + "  " + percent(float64(r.ContextUsed)/float64(r.ContextMax))
		}
	}
	total := exact(r.Usage.Total())
	if r.Children > 0 {
		total += fmt.Sprintf("  ·  includes %d subagents", r.Children)
	}
	lines := []string{}
	add := func(label, value string) {
		lines = append(lines, paint(muted, fit(label, 14))+paint(textColor, value))
	}
	add("Model", field(r.Model))
	add("Terminal", host)
	add("Project", field(r.Dir))
	if r.PaneOnly {
		add("Session ID", "Not reported by Herdr")
		add("Tokens", "Unavailable for this saved pane")
	} else {
		add("Tokens", total)
		add("In / out", exact(r.Usage.Input)+" / "+exact(r.Usage.Output))
		add("Cache R / W", exact(r.Usage.Read)+" / "+exact(r.Usage.Write))
		add("Context", ctx)
		add("Session ID", field(r.ID))
	}
	if !r.Last.IsZero() {
		add("Last activity", r.Last.Local().Format("Mon 02 Jan 2006  15:04:05 MST"))
	}
	a := m.data.Accounts[0]
	for _, account := range m.data.Accounts {
		if account.Provider == r.Provider {
			a = account
		}
	}
	for i, l := range []*usage.Limit{a.Short, a.Weekly} {
		value := "not reported"
		if l != nil {
			value = percent(l.Used) + " used"
			if l.Expired(m.data.At) {
				value = "reset due"
			}
			if !l.Reset.IsZero() {
				value += "  ·  reset " + l.Reset.Local().Format("Mon 02 Jan 15:04 MST")
			}
			if !l.At.IsZero() {
				value += "  ·  sampled " + l.At.Local().Format("Jan 02 15:04")
			}
		}
		add([]string{"Session cap", "Weekly cap"}[i], value)
	}
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	return frame(m.width, color, bold(color, name(r.Provider)+" / "+project(r)), paint(muted, "Session details"), lines[:height-2], paint(muted, "↑↓ switch session"), paint(muted, "↵ back"))
}

func (m Model) guide() []string {
	lines := []string{}
	add := func(key, desc string) { lines = append(lines, bold(accent, fit(key, 15))+paint(textColor, desc)) }
	add("↑ ↓  /  k j", "Select a session    g / G  first / last")
	add("Enter", "Inspect tokens, context, terminal and reset times")
	add("← →  /  h l", "Change range    1h · 6h · 24h · 7d")
	add("w", "Toggle the weekly usage heatmap")
	if m.data.HasOpenCode() {
		add("1 2 3 4  /  0", "Filter chart and sessions by agent / clear")
		add("o", "OpenCode providers, configured models and Go quotas")
	} else {
		add("1 2 3  /  0", "Filter chart and sessions by agent / clear")
	}
	add("a  /  Tab", "Toggle tracked sessions and full history")
	add("p  /  Space", "Pause or resume automatic polling")
	add("r", "Read local files now")
	add("q  /  Ctrl+C", "Quit")
	for _, problem := range m.warnings() {
		lines = append(lines, paint(warn, clean(problem)))
	}
	lines = append(lines, "")
	add("Tracked", "Open, saved, or active in the last 15 minutes")
	add("Open", "A process or held session lock was detected")
	add("Saved", "Saved pane or session, process unverified")
	add("Session", "Root and child tokens combined. Context is per root.")
	add("Chart", "Tokens per time bin, including cache. ~ means approximate timing.")
	add("Last hour", "Five-minute bars scaled to each session’s own peak")
	add("7d sparkline", "Seven calendar days in local time, ending today")
	add("Caps", "Account usage and time until reset, from local reports")
	add("! caps", fmt.Sprintf("Stale or older than %d minutes", m.cfg.Stale))
	add("Sources", "Local logs, conversation databases and Omarchy")
	for _, a := range m.data.Accounts {
		var approx int64
		for _, e := range a.Events {
			if e.EstimatedTime {
				approx += e.Total()
			}
		}
		if approx > 0 {
			add(name(a.Provider), compact(approx)+" tokens with approximate times over 7d")
		}
	}
	lines = append(lines, "")
	for _, a := range m.data.Accounts {
		var caps []string
		for j, l := range []*usage.Limit{a.Short, a.Weekly} {
			info := "—"
			if l != nil {
				info = percent(l.Used)
				if l.Expired(m.data.At) {
					info = "reset due"
				}
				if !l.Reset.IsZero() {
					info += " → " + l.Reset.Local().Format("Mon 15:04")
				}
			}
			caps = append(caps, []string{"5h ", "7d "}[j]+info)
		}
		lines = append(lines, bold(m.cfg.Colors[a.Provider], fit(name(a.Provider), 15))+strings.Join(caps, "    "))
	}
	for len(lines) < m.height-4 {
		lines = append(lines, "")
	}
	return frame(m.width, lineColor, bold(accent, "Guide"), paint(muted, m.data.At.Format(time.RFC1123)), lines[:m.height-4], "", "")
}
