package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"agentui/internal/usage"
)

func (m Model) View() string {
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		return ""
	}
	if w < 52 || h < 16 {
		return fit("AgentUI · resize to 52×16 or larger · q quit", w)
	}
	if m.data.At.IsZero() {
		return bold(accent, " ▂▄▆ AgentUI  ") + paint(muted, "Reading local sessions…")
	}
	lines := []string{m.header()}
	if m.help {
		lines = append(lines, m.guide()...)
	} else if m.openCodeView {
		lines = append(lines, m.openCodePanel()...)
	} else {
		// In tall terminals both plots fit above the session list.
		tall := h >= 40
		week := (tall != m.weekToggle) && !m.details
		if h >= 22 || !week {
			lines = append(lines, m.cards()...)
		}
		remaining := h - len(lines) - 1
		if week {
			remaining -= 10
		}
		rows := m.rows()
		// Reserve space for the table header, border and at least one row.
		middle := min(remaining-4, max(5, min(12, (remaining-1)/2)))
		if m.details && m.cursor < len(rows) {
			r := rows[m.cursor]
			middle = min(remaining, 13)
			if remaining-middle < 4 {
				middle = remaining
			}
			lines = append(lines, m.inspect(r, middle)...)
		} else if !week || tall {
			lines = append(lines, m.activity(middle)...)
		} else {
			middle = 0
		}
		if week {
			lines = append(lines, m.heatmap()...)
		}
		if remaining > middle {
			lines = append(lines, m.table(rows, remaining-middle)...)
		}
	}
	lines = append(lines, m.footer())
	return strings.Join(lines, "\n")
}

func (m Model) header() string {
	open, saved := 0, 0
	var today int64
	for _, a := range m.data.Accounts {
		open += a.Open
		saved += a.Saved
		today += a.Days[6]
	}
	left := bold(accent, " ▂▄▆ ") + bold(textColor, "AgentUI")
	if m.width >= 70 {
		left += paint(lineColor, "   │   ") + bold(good, fmt.Sprintf("%d open", open)) + paint(muted, fmt.Sprintf("  %d saved", saved))
	}
	if m.width >= 94 {
		left += paint(lineColor, "   │   ") + bold(textColor, compact(today)) + paint(muted, " tokens today")
	}
	if m.width >= 110 {
		var recent int64
		for _, row := range m.data.Rows {
			recent += row.Recent[11]
		}
		left += paint(lineColor, "   │   ") + bold(textColor, compact(recent/5)) + paint(muted, " tok/min · 5m")
	}
	state := paint(good, fmt.Sprintf("● %ds", m.cfg.Refresh))
	if m.paused {
		state = bold(warn, "Ⅱ paused")
	}
	if len(m.warnings()) > 0 {
		state = bold(warn, "! see ?  ") + state
	}
	return apart(left, state+paint(muted, "   "+m.data.At.Format("15:04:05")+" "), m.width)
}

func (m Model) footer() string {
	if m.help {
		return fit(paint(accent, "  ? / esc ")+paint(muted, "back"), m.width)
	}
	if m.openCodeView {
		return fit(paint(accent, " ↑↓ ")+paint(muted, "scroll")+paint(accent, "   o / esc ")+paint(muted, "back")+paint(accent, "   q ")+paint(muted, "quit"), m.width)
	}
	filters := "1–3"
	if m.data.HasOpenCode() {
		filters = "1–4"
	}
	type hint struct {
		key, action string
		min         int
	}
	list := []hint{{"↑↓", "select", 69}, {"↵", "details", 52}, {"←→", "range", 52}, {filters, "filter", 88}, {"o", "models", 69}, {"w", "week", 100}, {"a", "history", 52}, {"p", "pause", 99}, {"r", "refresh", 111}, {"?", "help", 52}, {"q", "quit", 52}}
	var parts []string
	for _, h := range list {
		if m.width < h.min || h.key == "o" && !m.data.HasOpenCode() {
			continue
		}
		if h.key == "a" && m.history {
			h.action = "tracked"
		}
		if h.key == "p" && m.paused {
			h.action = "resume"
		}
		if h.key == "↵" && m.details {
			h.action = "back"
		}
		parts = append(parts, bold(accent, h.key)+" "+paint(muted, h.action))
	}
	return fit(" "+strings.Join(parts, "  "), m.width)
}

func quotaAge(a usage.Account, now time.Time, staleMinutes int) (string, bool) {
	oldest, stale := a.QuotaStatus(now, staleMinutes)
	if oldest == nil {
		return "no quotas", false
	}
	if oldest.At.IsZero() {
		return "age unknown", stale
	}
	return "caps " + age(now, oldest.At), stale
}

func (m Model) cards() []string {
	n := len(m.data.Accounts)
	if m.width < 26*n || m.height < 19 {
		var rows []string
		labelWidth := 8
		if m.data.HasOpenCode() {
			labelWidth = 10
		}
		for i, a := range m.data.Accounts {
			c := m.cfg.Colors[a.Provider]
			label := bold(c, fit(fmt.Sprintf("%d %s", i+1, name(a.Provider)), labelWidth))
			free := m.width - 4 - labelWidth - 2
			if free >= 56 {
				mw := min(free-39, 26)
				modelName, _ := m.cardModel(a, mw)
				label += " " + paint(textColor, fit(modelName, mw))
				free -= mw + 1
			}
			rows = append(rows, label+" "+m.limit(a.Short, "5h", free/2, c)+" "+m.limit(a.Weekly, "7d", free-free/2, c))
		}
		return frame(m.width, lineColor, bold(textColor, "Quota used"), paint(muted, "5h session · 7d weekly"), rows, "", "")
	}
	var boxes [][]string
	for i, a := range m.data.Accounts {
		w := (i+1)*m.width/n - i*m.width/n
		inner := w - 4
		c := m.cfg.Colors[a.Provider]
		title := bold(c, fmt.Sprintf("%d %s", i+1, name(a.Provider)))
		edge := c
		if m.filter == a.Provider {
			title = bold(c, "● ") + title
		}
		if m.filter != "" && a.Provider != m.filter {
			edge = lineColor
		}
		modelName, status := m.cardModel(a, inner)
		if lipgloss.Width(modelName+status)+1 > inner {
			status = ""
		}
		today := compact(a.Days[6])
		if !a.HasData {
			today = "—"
		}
		rows := []string{
			apart(bold(textColor, modelName), status, inner),
			apart(bold(c, today)+paint(muted, " today"), spark(a.Days[:], c)+paint(dim, " 7d"), inner),
			m.limit(a.Short, "Session", inner, c),
			m.limit(a.Weekly, "Weekly", inner, c),
		}
		var week int64
		for _, v := range a.Days {
			week += v
		}
		ageText, stale := quotaAge(a, m.data.At, m.cfg.Stale)
		ageLabel := paint(muted, ageText)
		if stale {
			ageLabel = bold(warn, "! "+ageText)
		}
		total := paint(muted, compact(week)+" / 7d")
		if !a.HasData || lipgloss.Width(total+ageLabel)+9 > w {
			total = ""
		}
		badge := clean(a.Tier)
		if a.Provider == usage.OpenCode && badge == "" && m.data.OpenCode.Found {
			badge = "o models"
		}
		boxes = append(boxes, frame(w, edge, title, paint(muted, badge), rows, total, ageLabel))
	}
	return join(boxes...)
}

// Keep the full provider/model identifier in details. On a narrow card the
// model alone is more useful than a clipped provider prefix.
func (m Model) cardModel(a usage.Account, width int) (string, string) {
	value := clean(a.Model)
	status := paint(dim, "last")
	if a.Open > 0 {
		status = paint(good, fmt.Sprintf("%d open", a.Open))
	} else if a.Saved > 0 {
		status = paint(muted, fmt.Sprintf("%d saved", a.Saved))
	}
	if a.Provider == usage.OpenCode {
		oc := m.data.OpenCode
		if value == "" {
			switch {
			case oc.Model != "":
				value = "Default " + clean(oc.Model)
			case len(oc.Providers) > 0:
				value = clean(strings.Join(oc.Providers, ", "))
			}
			status = paint(dim, "config")
		} else if lipgloss.Width(value) > width {
			if _, model, ok := strings.Cut(value, "/"); ok {
				value = model
			}
		}
	}
	if value == "" {
		return "No model data", ""
	}
	return value, status
}

func (m Model) limit(l *usage.Limit, label string, w int, color string) string {
	if len(label) > 2 {
		label = fit(label, 7)
	}
	prefix := paint(muted, label) + " "
	if l == nil || l.Expired(m.data.At) {
		msg := "not reported"
		if l != nil {
			msg = "reset due"
		}
		return apart(prefix, paint(dim, msg), w)
	}
	if l.Used >= .9 {
		color = danger
	} else if l.Used >= .75 {
		color = warn
	}
	pct := padLeft(percent(l.Used), 4)
	reset := "—"
	if !l.Reset.IsZero() {
		reset = countdown(l.Reset.Sub(m.data.At))
	}
	suffix := " " + bold(color, pct) + " " + paint(muted, padLeft(reset, 6))
	n := w - lipgloss.Width(prefix+suffix)
	if n < 1 {
		return apart(prefix, bold(color, pct), w)
	}
	return prefix + meter(l.Used, n, color) + suffix
}

func groupTitle(r usage.SessionRow) string {
	if r.HerdrSession == "" {
		return "Other sessions"
	}
	title := "Herdr · " + clean(r.HerdrSession)
	if r.HerdrLabel != "" && r.HerdrLabel != r.HerdrSession {
		title += "  /  " + clean(r.HerdrLabel)
	}
	return title
}

// Each visible group needs a heading, even when scrolled into the middle
// of it. Reserve the selected row first, then balance rows above and below.
func groupOffset(rows []usage.SessionRow, cursor, count int) int {
	cost := func(i int) int {
		if rows[i].HerdrSession != rows[i-1].HerdrSession {
			return 2
		}
		return 1
	}
	free := count - 2
	for i := cursor + 1; i < len(rows) && free-cost(i) >= (count-2)/2; i++ {
		free -= cost(i)
	}
	for cursor > 0 && cost(cursor) <= free {
		free -= cost(cursor)
		cursor--
	}
	return cursor
}

func (m Model) table(rows []usage.SessionRow, height int) []string {
	w := m.width
	count := height - 3
	showBreakdown := !m.details && m.cursor < len(rows) && height >= 11 && w >= 80
	if showBreakdown {
		count -= 2
	}
	mode := "tracked"
	if m.history {
		mode = "history"
	}
	if m.filter != "" {
		mode += " · " + name(m.filter)
	}
	selected := min(len(rows), m.cursor+1)
	right := paint(muted, fmt.Sprintf("%s  %d/%d", mode, selected, len(rows)))
	title := "Sessions"
	lines := []string{m.tableRow(usage.SessionRow{}, true, false)}
	offset := max(0, min(m.cursor-count/2, len(rows)-count))
	grouped := len(rows) > 0 && rows[0].HerdrSession != ""
	if grouped && count == 1 {
		title += " · " + groupTitle(rows[m.cursor])
	} else if grouped && count > 1 {
		offset = groupOffset(rows, m.cursor, count)
	}
	for i := offset; i < len(rows) && len(lines) <= count; i++ {
		if grouped && count > 1 && (i == offset || rows[i].HerdrSession != rows[i-1].HerdrSession) {
			if len(lines) == count {
				break // never leave a heading without a row
			}
			lines = append(lines, bold(accent, "  "+groupTitle(rows[i])))
		}
		lines = append(lines, m.tableRow(rows[i], false, i == m.cursor))
	}
	if len(rows) == 0 && count > 0 {
		lines = append(lines, paint(muted, "  No sessions here · a for history · 0 for all agents"))
	}
	for len(lines) <= count {
		lines = append(lines, "")
	}
	var detail, host string
	if m.cursor < len(rows) {
		r := rows[m.cursor]
		if showBreakdown {
			lines = append(lines, paint(track, strings.Repeat("─", w-4)))
		}
		if showBreakdown && r.PaneOnly {
			lines = append(lines, paint(muted, "Usage unavailable · Herdr saved this pane without a conversation ID"))
		} else if showBreakdown {
			stats := []string{bold(m.cfg.Colors[r.Provider], name(r.Provider))}
			for _, pair := range []struct {
				label string
				n     int64
			}{
				{"Input", r.Usage.Input}, {"Output", r.Usage.Output}, {"Read", r.Usage.Read}, {"Write", r.Usage.Write},
			} {
				stats = append(stats, paint(muted, pair.label+" ")+bold(textColor, compact(pair.n)))
			}
			gap := "   "
			if w < 100 {
				gap = "  "
			}
			left := strings.Join(stats, gap)
			right := ""
			if w >= 103 && r.ContextMax > 0 {
				frac := float64(r.ContextUsed) / float64(r.ContextMax)
				right = paint(muted, "Context ") + meter(frac, min(24, w-90), m.cfg.Colors[r.Provider]) + bold(textColor, padLeft(percent(frac), 5))
			}
			lines = append(lines, apart(left, right, w-4))
		}
		detail = paint(muted, clean(r.Dir))
		if r.Pane != "" {
			host = paint(muted, clean(r.Host+" "+r.Pane))
		}
		if w >= 94 && r.Children > 0 {
			host += paint(muted, fmt.Sprintf("  +%d subagents", r.Children))
		}
	}
	return frame(w, lineColor, bold(accent, title), right, lines, detail, host)
}

func project(r usage.SessionRow) string {
	if r.Name != "" {
		return clean(r.Name)
	}
	if r.Dir != "" {
		return clean(filepath.Base(r.Dir))
	}
	return clean(r.ID)
}

func field(s string) string {
	if s == "" {
		return "—"
	}
	return clean(s)
}

func (m Model) tableRow(r usage.SessionRow, head, selected bool) string {
	w := m.width - 4
	// Prioritize agent, workspace, host and token count at small widths.
	type column struct {
		label, value    string
		width, minWidth int
		right           bool
	}
	state := "past"
	if r.Live {
		state = "open"
		if r.Status != "" {
			state = clean(r.Status)
		}
	} else if r.Saved {
		state = "saved"
	} else if m.data.At.Sub(r.Last) <= 15*time.Minute {
		state = "recent"
	}
	ctx := "—"
	if r.ContextMax > 0 {
		ctx = percent(float64(r.ContextUsed) / float64(r.ContextMax))
	} else if r.ContextUsed > 0 {
		ctx = compact(r.ContextUsed)
	}
	tokens := compact(r.Usage.Total())
	if r.Usage.Total() == 0 {
		tokens = "—"
	}
	pane := clean(r.Host)
	if w >= 116 && r.Pane != "" {
		pane += " " + clean(r.Pane)
	}
	cols := []column{
		{"Agent", name(r.Provider), 7, 0, false},
		{"Project", project(r), 0, 0, false},
		{"Model", field(r.Model), 0, 66, false},
		{"Terminal", field(pane), 10, 0, false},
		{"State", state, 8, 56, false},
		{"Context", ctx, 7, 90, true},
		{"Tokens", tokens, 8, 0, true},
		{"Last hour", "", 12, 108, false},
		{"Last", age(m.data.At, r.Last), 5, 0, true},
	}
	if m.data.HasOpenCode() {
		cols[0].width = 8
	}
	if w >= 116 {
		cols[3].width = 15
	}
	free := w - 1
	for _, col := range cols {
		if w >= col.minWidth {
			free -= col.width + 1
		}
	}
	if w >= 66 {
		cols[2].width = min(free*55/100, 35)
		if m.data.HasOpenCode() && free >= 40 {
			cols[2].width = min(max(24, free*58/100), 36)
		}
		if r.Provider == usage.OpenCode && lipgloss.Width(cols[2].value) > cols[2].width {
			if _, model, ok := strings.Cut(cols[2].value, "/"); ok {
				cols[2].value = model
			}
		}
		free -= cols[2].width
	}
	cols[1].width = free
	mark := "  "
	if selected {
		mark = bold(accent, "› ")
	}
	items := []string{}
	for _, col := range cols {
		if w < col.minWidth {
			continue
		}
		c := textColor
		v := col.value
		if head {
			v, c = col.label, muted
		} else if col.label == "Last hour" {
			items = append(items, spark(r.Recent[:], m.cfg.Colors[r.Provider]))
			continue
		} else {
			switch col.label {
			case "Agent":
				c = m.cfg.Colors[r.Provider]
			case "State":
				c = dim
				if r.Live {
					c = good
				} else if r.Saved {
					c = muted
				}
			case "Terminal":
				if r.Host != "" {
					c = accent
				}
			case "Last", "Context":
				c = muted
			}
		}
		if col.right {
			v = padLeft(v, col.width)
		}
		v = fit(v, col.width)
		if selected {
			v = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c)).Background(lipgloss.Color("#23364A")).Render(v)
		} else {
			v = paint(c, v)
		}
		items = append(items, v)
	}
	sep := " "
	if selected {
		sep = lipgloss.NewStyle().Background(lipgloss.Color("#23364A")).Render(" ")
	}
	return mark + strings.Join(items, sep)
}
