package ui

import (
	"fmt"
	"math"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/input"
)

func (a *App) handleGestureKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter, input.KeySpace:
		a.toggleGestureCast()
	case input.KeySoft5:
		a.enrollCustomGesture()
	case input.KeySoft6, input.KeyDel:
		if a.engine != nil {
			_ = a.engine.ClearCustomGestures()
			a.RefreshSnapshot()
			a.showToast("Custom spells cleared", fb.ColMuted)
		}
	case input.KeySoft7:
		a.SetTab(TabKnock)
	case input.KeySoft8:
		if a.snap.Gesture.Recording && a.engine != nil {
			_ = a.engine.FinishGestureCapture()
		}
		a.SetTab(TabHome)
	}
}

func (a *App) toggleGestureCast() {
	if a.engine == nil {
		return
	}
	if a.snap.Gesture.Recording {
		g := a.engine.FinishGestureCapture()
		a.RefreshSnapshot()
		if g.HasGesture {
			a.showToast("Cast: "+gestureCommandLabel(g.ML.Label), fb.ColMagenta)
		} else {
			a.showToast("Stroke too short (<10 ticks)", fb.ColAmber)
		}
		return
	}
	a.engine.StartGestureCapture()
	a.RefreshSnapshot()
	a.showToast("CASTING... draw 3D stroke!", fb.ColRed)
}

func (a *App) enrollCustomGesture() {
	if a.engine == nil {
		return
	}
	a.Gesture.EnrollCount++
	name := fmt.Sprintf("Spell_%d", max(a.Gesture.EnrollCount, len(a.snap.Gesture.CustomGestures)+1))
	cg, err := a.engine.EnrollCustomGesture(name, "radio_bridge")
	if err != nil {
		a.showToast("Cast first: "+truncate(err.Error(), 20), fb.ColAmber)
		return
	}
	a.RefreshSnapshot()
	a.showToast("Saved 16D "+truncate(cg.Name, 18), fb.ColMagenta)
}

func (a *App) drawGesture(c *fb.Canvas) {
	g := a.snap.Gesture

	// Left (x = 6..148, y = 20..139): 3D Air-Stroke Ribbon Canvas.
	a.drawGestureRibbonCanvas(c)

	// Right (x = 152..314, y = 20..139): Command, Spell, Event & Instructions.
	cmd := "READY TO CAST"
	cmdCol := fb.ColCyan
	if g.Recording {
		cmd, cmdCol = "DRAW IN AIR", fb.ColRed
	} else if g.HasGesture {
		cmd, cmdCol = gestureCommandLabel(g.ML.Label), fb.ColMagenta
	}

	c.FillRect(152, 20, 162, 42, fb.ColSurfaceAlt)
	c.DrawRect(152, 20, 162, 42, cmdCol)
	c.DrawText(157, 23, "IMUGestureNet-1D", fb.ColMuted, 1)
	if g.HasGesture {
		c.DrawText(282, 23, fmt.Sprintf("%3.0f%%", g.ML.Confidence*100), fb.ColEmerald, 1)
	}
	if len(cmd) <= 12 {
		c.DrawText(157, 36, cmd, cmdCol, 2)
	} else {
		c.DrawText(157, 40, truncate(cmd, 24), cmdCol, 1)
	}

	// Custom Spell 16D match line (y = 65..87).
	c.FillRect(152, 65, 162, 22, fb.ColSurface)
	c.DrawRect(152, 65, 162, 22, fb.ColBorder)
	spellLine, spellCol := "Built-in 10 commands", fb.ColMuted
	if g.MatchedCustom != "" {
		spellLine = fmt.Sprintf("SPELL: %s %.0f%%", truncate(g.MatchedCustom, 11), g.MatchedCustomCos*100)
		spellCol = fb.ColEmerald
	} else if len(g.CustomGestures) > 0 {
		spellLine = fmt.Sprintf("SPELLS: %d custom (16D)", len(g.CustomGestures))
		spellCol = fb.ColCyan
	}
	c.DrawText(157, 72, truncate(spellLine, 25), spellCol, 1)

	// radio-bridge Event pill + Casts counter (y = 90..116).
	evCol := fb.ColMuted
	if g.CastCount > 0 {
		evCol = fb.ColEmerald
	}
	c.FillRect(152, 90, 162, 26, fb.ColSurface)
	c.DrawRect(152, 90, 162, 26, evCol)
	c.DrawBadge(157, 93, "EVENT: GESTURE_MATCH", fb.ColBg, evCol)
	c.DrawText(157, 106, fmt.Sprintf("CASTS: %d  BRIDGE: OK", g.CastCount), fb.ColFg, 1)

	// Instruction strip (y = 119..139).
	c.FillRect(152, 119, 162, 20, fb.ColSurface)
	c.DrawRect(152, 119, 162, 20, fb.ColBorder)
	c.DrawText(157, 125, "4 CAST, draw, 4 STOP", fb.ColCyan, 1)

	castLbl, castCol := "CAST", fb.ColEmerald
	if g.Recording {
		castLbl, castCol = "STOP", fb.ColRed
	}
	a.drawNavBarStyled(
		c,
		[5]string{castLbl, "ENRL", "CLR", "KNOK", "HOME"},
		[5]uint16{castCol, fb.ColMagenta, 0, fb.ColCyan, 0},
	)
}

func (a *App) drawGestureRibbonCanvas(c *fb.Canvas) {
	g := a.snap.Gesture
	c.FillRect(6, 20, 142, 119, fb.ColBg)
	border := fb.ColBorder
	if g.Recording {
		border = fb.ColRed
		c.DrawRect(7, 21, 140, 117, fb.ColRed)
	}
	c.DrawRect(6, 20, 142, 119, border)

	cx, cy := 77, 81
	c.HLine(12, cy, 130, fb.ColSurfaceAlt)
	c.VLine(cx, 26, 108, fb.ColSurfaceAlt)

	if g.Recording {
		c.DrawBadge(10, 23, "[CASTING...]", fb.ColBg, fb.ColRed)
		c.DrawText(10, 127, fmt.Sprintf("TICKS: %d/%d", g.RawSamples, imudsp.GestureMaxRaw), fb.ColAmber, 1)
		return
	}
	if !g.HasGesture {
		c.DrawTextCentered(cx, 72, "3D RIBBON", fb.ColMuted, 1)
		c.DrawTextCentered(cx, 86, "Press 4 CAST", fb.ColCyan, 1)
		return
	}

	const rad = 46.0
	mapPt := func(pt [2]float32) (int, int) {
		sx := cx + int(math.Round(float64(pt[0])*rad))
		sy := cy - int(math.Round(float64(pt[1])*rad))
		return sx, sy
	}

	const n = imudsp.GestureResampleLen
	for i := range n - 1 {
		x0, y0 := mapPt(g.Ribbon[i])
		x1, y1 := mapPt(g.Ribbon[i+1])
		col := ribbonGradientCol(float32(i) / float32(n-2))
		c.DrawLine(x0, y0, x1, y1, col)
		c.DrawLine(x0+1, y0, x1+1, y1, col)
	}
	sx, sy := mapPt(g.Ribbon[0])
	c.FillCircle(sx, sy, 3, fb.ColEmerald)
	ex, ey := mapPt(g.Ribbon[n-1])
	px, py := mapPt(g.Ribbon[n-2])
	drawRibbonArrow(c, px, py, ex, ey, fb.ColAmber)
	c.DrawText(10, 23, "START", fb.ColEmerald, 1)
	c.DrawText(124, 23, "END", fb.ColAmber, 1)
}

func drawRibbonArrow(c *fb.Canvas, x0, y0, x1, y1 int, col uint16) {
	c.FillCircle(x1, y1, 3, col)
	ang := math.Atan2(float64(y1-y0), float64(x1-x0))
	for _, delta := range [2]float64{2.5, -2.5} {
		ax := x1 + int(math.Round(7.0*math.Cos(ang+delta)))
		ay := y1 + int(math.Round(7.0*math.Sin(ang+delta)))
		c.DrawLine(x1, y1, ax, ay, col)
	}
}

func ribbonGradientCol(t float32) uint16 {
	stops := [4][3]float32{
		{0x10, 0xe1, 0x91}, // Emerald
		{0x00, 0xd9, 0xff}, // Cyan
		{0xe8, 0x79, 0xf9}, // Magenta
		{0xf5, 0x9e, 0x0b}, // Amber
	}
	scaled := max(float32(0), min(float32(1), t)) * 3.0
	idx := min(int(scaled), 2)
	frac := scaled - float32(idx)
	r := uint8(stops[idx][0] + (stops[idx+1][0]-stops[idx][0])*frac)
	g := uint8(stops[idx][1] + (stops[idx+1][1]-stops[idx][1])*frac)
	b := uint8(stops[idx][2] + (stops[idx+1][2]-stops[idx][2])*frac)
	return fb.RGB565(r, g, b)
}

func gestureCommandLabel(raw string) string {
	if raw == "" {
		return "READY"
	}
	return strings.ToUpper(strings.ReplaceAll(raw, "_", " "))
}
