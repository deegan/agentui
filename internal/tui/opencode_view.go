package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"agentui/internal/usage"
)

// Show configuration separately from usage. A configured model may never
// have handled a request, and the CLI can use a model absent from config.
func (m Model) openCodeLines() []string {
	oc := m.data.OpenCode
	a := m.data.Accounts[len(m.data.Accounts)-1]
	color := m.cfg.Colors[usage.OpenCode]
	lines := []string{}
	add := func(label, value string) {
		lines = append(lines, paint(muted, fit(label, 14))+paint(textColor, field(value)))
	}
	add("Session model", a.Model)
	add("Default model", oc.Model)
	add("Providers", strings.Join(oc.Providers, ", "))
	lines = append(lines, "", bold(color, fmt.Sprintf("Configured models  ·  %d", len(oc.Models))))
	for _, model := range oc.Models {
		mark := ""
		switch model {
		case a.Model:
			mark = paint(good, "session")
		case oc.Model:
			mark = paint(muted, "default")
		}
		if limit := oc.Context[model]; limit > 0 {
			mark = paint(muted, compact(limit)+" context  ") + mark
		}
		lines = append(lines, apart("  "+paint(textColor, clean(model)), mark, m.width-4))
	}
	if len(oc.Models) == 0 {
		lines = append(lines, paint(dim, "  No models listed in local configuration"))
	}
	lines = append(lines, "", bold(color, "OpenCode Go quotas"))
	if a.Short == nil && a.Weekly == nil && a.Monthly == nil {
		lines = append(lines, paint(muted, "  No limits reported by Omarchy"))
	} else {
		for i, l := range []*usage.Limit{a.Short, a.Weekly, a.Monthly} {
			if l != nil {
				line := m.limit(l, []string{"Rolling", "Weekly", "Monthly"}[i], min(54, m.width-6), color)
				if m.width >= 85 && !l.Reset.IsZero() {
					line += paint(muted, "   "+l.Reset.Local().Format("Mon 02 Jan 15:04 MST"))
				}
				lines = append(lines, "  "+line)
			}
		}
	}
	return lines
}

func (m Model) openCodePanel() []string {
	lines := m.openCodeLines()
	room := m.height - 4
	start := min(m.modelOffset, max(len(lines)-room, 0))
	stop := min(start+room, len(lines))
	position := ""
	if len(lines) > room {
		position = fmt.Sprintf("%d–%d of %d", start+1, stop, len(lines))
	}
	visible := lines[start:stop]
	for len(visible) < room {
		visible = append(visible, "")
	}
	status := "Local configuration"
	if !m.data.OpenCode.Found {
		status = "No local config"
	}
	title := bold(m.cfg.Colors[usage.OpenCode], "OpenCode")
	foot := paint(muted, clean(m.cfg.Paths.OpenCodeConfig))
	if lipgloss.Width(foot) > m.width-25 {
		foot = fit(foot, m.width-25)
	}
	return frame(m.width, lineColor, title, paint(muted, status), visible, foot, paint(muted, position))
}
