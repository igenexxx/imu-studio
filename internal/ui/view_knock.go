package ui

import (
	"fmt"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleKnockKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			a.engine.StartKnockEnroll()
			a.RefreshSnapshot()
			a.showToast("Tap your secret rhythm now!", fb.ColAmber)
		}
	case input.KeySoft5, input.KeyDel:
		if a.engine != nil {
			_ = a.engine.ClearKnock()
			a.RefreshSnapshot()
			a.showToast("Secret knock pattern cleared", fb.ColMuted)
		}
	case input.KeySoft6:
		a.SetTab(TabSeismo)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawKnock(c *fb.Canvas) {
	kn := a.snap.Knock

	statusLbl, statusCol := "NOT SET", fb.ColMuted
	switch {
	case kn.Enrolling:
		statusLbl, statusCol = "ENROLLING...", fb.ColAmber
	case kn.Matched:
		statusLbl, statusCol = "MATCHED!", fb.ColEmerald
	case kn.Enrolled:
		statusLbl, statusCol = "ENROLLED", fb.ColCyan
	}

	// Top status card (y = 19..45).
	c.FillRect(6, 19, 308, 26, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 26, statusCol)
	c.DrawBadge(10, 21, statusLbl, fb.ColBg, statusCol)
	c.DrawText(98, 22, fmt.Sprintf("MATCHES:%d   SCORE:%3.0f%%", kn.MatchCount, kn.LastScore*100), fb.ColFg, 1)

	hint := "Press 4 ENRL then tap 3-8 knocks on desk"
	if kn.Enrolling {
		hint = "Listening... tap rhythm, pause 1.2s to save"
	} else if kn.Enrolled {
		hint = fmt.Sprintf("Template: %d gaps (tempo-invariant matcher)", len(kn.Template))
	}
	c.DrawText(10, 35, truncate(hint, 49), fb.ColMuted, 1)

	// Rhythm interval comparison diagram (y = 49..117).
	c.FillRect(6, 49, 308, 68, fb.ColSurface)
	c.DrawRect(6, 49, 308, 68, fb.ColBorder)

	drawKnockRow(c, 12, 55, 296, "TEMPLATE", kn.Template, fb.ColCyan)
	lastCol := fb.ColAmber
	if kn.Matched {
		lastCol = fb.ColEmerald
	}
	drawKnockRow(c, 12, 86, 296, "LAST TAP", kn.LastIntervals, lastCol)

	// Bottom info strip (y = 120..140).
	c.FillRect(6, 120, 308, 20, fb.ColSurface)
	c.DrawRect(6, 120, 308, 20, fb.ColBorder)
	if kn.LastMatchAt != "" {
		ts := kn.LastMatchAt
		if len(ts) >= 19 {
			ts = ts[11:19]
		}
		c.DrawText(10, 126, fmt.Sprintf("LAST UNLOCK: %s  SCORE: %.0f%%", ts, kn.LastScore*100), fb.ColEmerald, 1)
	} else if kn.Enrolled {
		c.DrawText(10, 126, "Knock matching armed - tap desk to unlock", fb.ColCyan, 1)
	} else {
		c.DrawText(10, 126, "No pattern saved - press 4 ENRL to teach", fb.ColMuted, 1)
	}

	a.drawNavBarStyled(
		c,
		[5]string{"ENRL", "CLR", "SEIS", "", "HOME"},
		[5]uint16{fb.ColAmber, 0, fb.ColRed, 0, 0},
	)
}

func drawKnockRow(c *fb.Canvas, x, y, w int, label string, intervals []float32, col uint16) {
	c.DrawText(x, y, label, col, 1)
	if len(intervals) == 0 {
		c.DrawText(x+60, y, "(none)", fb.ColMuted, 1)
		c.FillRect(x, y+11, w, 13, fb.ColBg)
		c.DrawRect(x, y+11, w, 13, fb.ColBorder)
		return
	}

	var parts []string
	var total float32
	for _, v := range intervals {
		if v > 0 {
			total += v
		}
		parts = append(parts, fmt.Sprintf("%.1f", v))
	}
	c.DrawText(x+60, y, truncate(strings.Join(parts, ":"), 38), fb.ColMuted, 1)

	barY := y + 11
	c.FillRect(x, barY, w, 13, fb.ColBg)
	c.DrawRect(x, barY, w, 13, fb.ColBorder)
	if total <= 0 {
		return
	}
	curX := x + 3
	avail := w - 6 - (len(intervals)-1)*4
	if avail < 10 {
		avail = 10
	}
	for i, v := range intervals {
		bw := max(6, int(float32(avail)*(v/total)))
		if curX+bw > x+w-3 {
			bw = max(2, x+w-3-curX)
		}
		c.FillRect(curX, barY+2, bw, 9, col)
		c.FillRect(curX, barY+2, 2, 9, fb.ColFg) // tap beat marker
		curX += bw + 4
		if i == len(intervals)-1 && curX < x+w-4 {
			c.FillRect(curX-2, barY+2, 2, 9, fb.ColFg)
		}
	}
}
