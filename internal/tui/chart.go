package tui

import (
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"agentui/internal/usage"
)

func (m Model) activity(height int) []string {
	side := 0
	if m.width >= 86 && height >= 6 {
		side = min(42, max(29, m.width/3))
	}
	w := m.width - side
	span := usage.Periods[m.period]
	plot := m.data.Series(span, w-12, m.filter)
	badge := []string{}
	for i, r := range usage.Ranges {
		if m.period == i {
			badge = append(badge, bold(accent, "["+r+"]"))
		} else {
			badge = append(badge, paint(muted, r))
		}
	}
	title := "Token activity"
	if m.filter != "" {
		title = name(m.filter) + " tokens"
	}
	interval := span / time.Duration(len(plot.Bars))
	unit := fmt.Sprintf("%ds", int(interval.Round(time.Second).Seconds()))
	if interval >= time.Minute {
		unit = fmt.Sprintf("%.1fm", interval.Minutes())
	}
	if interval >= time.Hour {
		unit = fmt.Sprintf("%.1fh", interval.Hours())
	}
	total := bold(textColor, compact(plot.Total.Total())) + paint(muted, " total")
	if plot.Approx {
		total += paint(muted, " · ~ timing")
	}
	chart := frame(w, lineColor, bold(accent, title), strings.Join(badge, " "), m.graph(plot, height-2), total, paint(muted, unit+" / bar"))
	if side == 0 {
		return chart
	}
	return join(chart, m.mix(plot, side, height))
}

func (m Model) graph(p usage.Series, h int) []string {
	w := len(p.Bars)
	h-- // time axis
	rows := make([]string, h+1)
	span := usage.Periods[m.period]

	// Quantize cumulative boundaries in eighths of a terminal cell. Assign
	// each cell the color of the provider covering its occupied midpoint.
	for y := 0; y < h; y++ {
		var palette [len(usage.Providers)]string
		for i, account := range m.data.Accounts {
			provider := account.Provider
			// A dimmer base keeps short bursts distinct from the peaks.
			rgb, _ := hex.DecodeString(m.cfg.Colors[provider][1:])
			for k, v := range rgb {
				rgb[k] = byte(float64(v) * (1.0 - .44*float64(y)/float64(h)))
			}
			palette[i] = "#" + hex.EncodeToString(rgb)
		}
		var label string
		switch {
		case y == 0:
			label = compact(p.Peak)
		case y == h-1:
			label = "0"
		case h >= 5 && y == h/2:
			label = compact(p.Peak * int64(h-y) / int64(h))
		}
		line := paint(muted, padLeft(label, 6)) + paint(lineColor, " ┊")
		base := (h - y - 1) * 8
		var b strings.Builder
		for x, v := range p.Bars {
			total := v.Total()
			units := 0
			if total > 0 {
				units = max(1, int(math.Round(float64(total)/float64(p.Peak)*float64(h*8))))
			}
			fill := min(8, units-base)
			if fill <= 0 {
				if x == w/4 || x == w/2 || x == 3*w/4 {
					b.WriteString(paint(track, "┊"))
				} else if y == h-1 || y == h/2 && h >= 5 {
					b.WriteString(paint(track, "·"))
				} else {
					b.WriteByte(' ')
				}
				continue
			}
			mid := int64(float64(total) * (float64(base) + float64(fill)/2) / float64(units))
			idx := 0
			for idx < len(v)-1 && mid >= v[idx] {
				mid -= v[idx]
				idx++
			}
			b.WriteString(paint(palette[idx], string([]rune(" ▁▂▃▄▅▆▇█")[fill])))
		}
		if p.Peak == 0 && y == h/2 {
			line += paint(dim, fit("  No usage recorded in this range", w))
		} else {
			line += b.String()
		}
		rows[y] = line
	}
	format := "15:04"
	if span > 24*time.Hour {
		format = "Mon 2"
	}
	left := m.data.At.Add(-span).Format(format)
	center := m.data.At.Add(-span / 2).Format(format)
	rows[h] = paint(muted, "        "+fit(left, (w-len(center))/2)+apart(center, "now", w-(w-len(center))/2))
	return rows
}

func (m Model) mix(p usage.Series, w, height int) []string {
	total := p.Total.Total()
	var lines []string
	labelWidth := 7
	if m.data.HasOpenCode() {
		labelWidth = 9
	}
	for i, account := range m.data.Accounts {
		provider := account.Provider
		c := m.cfg.Colors[provider]
		f := float64(p.Sums[i]) / float64(max(1, total))
		line := bold(c, fit(name(provider), labelWidth)) + meter(f, w-13-labelWidth, c) + " " + paint(textColor, padLeft(compact(p.Sums[i]), 8))
		lines = append(lines, line)
	}
	details := [][2]string{
		{"Fresh input", compact(p.Total.Input)},
		{"Output", compact(p.Total.Output)},
		{"Cache read", compact(p.Total.Read)},
		{"Cache write", compact(p.Total.Write)},
	}
	room := height - 2 - len(lines)
	if room >= 5 {
		lines = append(lines, paint(track, strings.Repeat("─", w-4)))
		room--
	}
	if room < 4 {
		details = [][2]string{{"In / out", compact(p.Total.Input) + " / " + compact(p.Total.Output)}, {"Cache read", compact(p.Total.Read)}, {"Cache write", compact(p.Total.Write)}}
	}
	if room > 4 {
		details = append(details, [2]string{"Avg / min", compact(int64(float64(total) / usage.Periods[m.period].Minutes()))})
	}
	if room > 5 {
		details = append(details, [2]string{"Peak / bar", compact(p.Peak)})
	}
	for _, item := range details {
		if len(lines) >= height-2 {
			break
		}
		lines = append(lines, apart(paint(muted, item[0]), paint(textColor, item[1]), w-4))
	}
	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	hitRate := "—"
	if n := total - p.Total.Output; n > 0 {
		hitRate = percent(float64(p.Total.Read) / float64(n))
	}
	return frame(w, lineColor, bold(accent, "Token mix"), paint(muted, usage.Ranges[m.period]), lines, paint(muted, "Cache hit"), bold(good, hitRate))
}

// Heatmap uses seven local calendar dates. A repeated hour on the autumn
// clock change shares a cell, and a skipped spring hour remains empty.
func (m Model) heatmap() []string {
	var hours [7][24]int64
	var peak int64
	approx := false
	for _, a := range m.data.Accounts {
		if m.filter != "" && m.filter != a.Provider {
			continue
		}
		for day, counts := range a.Hours {
			for h, n := range counts {
				hours[day][h] += n
				peak = max(peak, hours[day][h])
			}
		}
		for _, e := range a.Events {
			approx = approx || e.EstimatedTime
		}
	}
	// 7 date columns, at least one per hour, and a right-aligned total.
	w := m.width - 4
	breakdown := m.filter == "" && w >= 85
	right := 9
	if breakdown {
		right += 9 * len(m.data.Accounts)
	}
	grid := w - 7 - right
	heading := strings.Repeat(" ", 7)
	for h := 0; h < 24; h += 4 {
		heading += paint(muted, fit(fmt.Sprintf("%02d", h), (h+4)*grid/24-h*grid/24))
	}
	if breakdown {
		for _, a := range m.data.Accounts {
			id := a.Provider
			heading += bold(m.cfg.Colors[id], padLeft(name(id), 9))
		}
	}
	lines := []string{heading + paint(muted, padLeft("Total", 9))}
	title := "Weekly activity"
	palette := []string{track, "#4072A3", "#4B9CC3", "#57CFD1", "#9CF3D0"}
	if m.filter != "" {
		title = name(m.filter) + " week"
		palette[4] = m.cfg.Colors[m.filter]
	}
	for day, counts := range hours {
		date := m.data.At.AddDate(0, 0, day-6)
		line := paint(muted, date.Format("Mon 02")+" ")
		var total int64
		for h, n := range counts {
			total += n
			width := (h+1)*grid/24 - h*grid/24
			if day == 6 && h > m.data.At.Hour() {
				line += strings.Repeat(" ", width)
				continue
			}
			// A log scale keeps small requests visible beside large bursts.
			level := 0
			if n > 0 {
				level = max(1, 4-int(math.Log10(float64(peak)/float64(n))))
			}
			cell := strings.Repeat(string([]rune("·░▒▓█")[level]), max(1, width-1))
			line += paint(palette[level], fit(cell, width))
		}
		if breakdown {
			for _, a := range m.data.Accounts {
				line += paint(m.cfg.Colors[a.Provider], padLeft(compact(a.Days[day]), 9))
			}
		}
		lines = append(lines, line+bold(textColor, padLeft(compact(total), 9)))
	}
	legend := "Low ░▒▓█ high"
	if approx {
		legend += "  ·  ~ timing"
	}
	return frame(m.width, lineColor, bold(accent, title), paint(muted, "Local hours"), lines, paint(muted, legend), paint(textColor, "Peak "+compact(peak)))
}
