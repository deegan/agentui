package tui

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"agentui/internal/usage"
)

const (
	textColor = "#DDE6F4"
	muted     = "#99A9C3"
	dim       = "#6F839F"
	lineColor = "#526682"
	track     = "#36475F"
	accent    = "#74C4FF"
	good      = "#9BE5A0"
	warn      = "#F5CB76"
	danger    = "#FF747E"
)

func paint(color, s string) string {
	if s == "" {
		return ""
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render(s)
}

func bold(color, s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Bold(true).Render(s)
}

// Text from a project, model or pane name must never introduce terminal
// escapes, newlines or bidirectional override characters.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(0, w-lipgloss.Width(s))) + s
}

func apart(left, right string, w int) string {
	if right == "" {
		return fit(left, w)
	}
	free := w - lipgloss.Width(right)
	if free <= 2 {
		return fit(left, w)
	}
	return fit(left, free-1) + " " + right
}

func frame(w int, edge, title, badge string, rows []string, left, right string) []string {
	rule := func(l, r, a, b string) string {
		if a != "" {
			a = " " + a + " "
		}
		if b != "" {
			b = " " + b + " "
		}
		if lipgloss.Width(a+b) > w-5 {
			b = ""
		}
		if lipgloss.Width(a) > w-5 {
			a = fit(a, w-5)
		}
		return paint(edge, l+"─") + a + paint(edge, strings.Repeat("─", max(0, w-4-lipgloss.Width(a+b)))) + b + paint(edge, "─"+r)
	}
	lines := []string{rule("╭", "╮", title, badge)}
	for _, row := range rows {
		lines = append(lines, paint(edge, "│")+" "+fit(row, w-4)+" "+paint(edge, "│"))
	}
	return append(lines, rule("╰", "╯", left, right))
}

func join(boxes ...[]string) []string {
	rows := make([]string, len(boxes[0]))
	for i := range rows {
		for _, b := range boxes {
			rows[i] += b[i]
		}
	}
	return rows
}

func compact(n int64) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	v := float64(n)
	for _, unit := range []string{"k", "M", "B", "T"} {
		v /= 1000
		if v < 999.5 || unit == "T" {
			digits := 2
			if v >= 100 {
				digits = 0
			} else if v >= 10 {
				digits = 1
			}
			return fmt.Sprintf("%.*f%s", digits, v, unit)
		}
	}
	return fmt.Sprint(n)
}

func age(now, at time.Time) string {
	if at.IsZero() {
		return "—"
	}
	d := now.Sub(at)
	switch {
	case d < 5*time.Second:
		return "now"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func countdown(d time.Duration) string {
	d = d.Round(time.Minute)
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd%02dh", int(d.Hours()/24), int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return "<1m"
	}
}

func percent(f float64) string {
	if f > 0 && f < 0.01 {
		return "<1%"
	}
	if f > 0.99 && f < 1 {
		return ">99%"
	}
	return fmt.Sprintf("%.0f%%", f*100)
}

func name(id string) string {
	switch id {
	case usage.Claude:
		return "Claude"
	case usage.Codex:
		return "Codex"
	case usage.Agy:
		return "agy"
	case usage.OpenCode:
		return "OpenCode"
	default:
		return "All"
	}
}

func meter(f float64, w int, c string) string {
	w = max(1, w)
	n := int(math.Round(min(1.0, max(0.0, f)) * float64(w*8)))
	if f > 0 {
		n = max(1, n)
	}
	bar := strings.Repeat("█", n/8)
	if n%8 != 0 {
		bar += string([]rune(" ▏▎▍▌▋▊▉")[n%8])
	}
	return paint(c, bar) + paint(track, strings.Repeat("░", w-(n+7)/8))
}

func spark(days []int64, color string) string {
	var peak int64 = 1
	for _, v := range days {
		peak = max(peak, v)
	}
	var s string
	for _, v := range days {
		if v == 0 {
			s += paint(lineColor, "·")
		} else {
			n := int(math.Ceil(float64(v) / float64(peak) * 8))
			s += paint(color, string([]rune(" ▁▂▃▄▅▆▇█")[n]))
		}
	}
	return s
}
