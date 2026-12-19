package ui

import (
	"fmt"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleSeismoKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			next := !a.snap.Tamper.Armed
			a.engine.SetTamperArmed(next)
			a.RefreshSnapshot()
			if next {
				a.showToast("Tamper Guard ARMED (stealth)", fb.ColRed)
			} else {
				a.showToast("Tamper Guard SAFE", fb.ColEmerald)
			}
		}
	case input.KeySoft5, input.KeyDel:
		if a.engine != nil {
			_ = a.engine.ClearTamperEvents()
			a.RefreshSnapshot()
			a.showToast("Tamper log cleared", fb.ColAmber)
		}
	case input.KeySoft6:
		a.saveSnapshotToast("seismo", "Seismograph tamper snapshot")
	case input.KeySoft7:
		a.SetTab(TabKnock)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawSeismo(c *fb.Canvas) {
	t := a.snap.Tamper
	cls, clsCol := tamperClassShort(t.ML.Label)
	riskPct := int(t.ML.TamperRisk * 100.0)

	armLbl, armCol := "SAFE", fb.ColEmerald
	if t.Armed {
		armLbl, armCol = "ARMED", fb.ColRed
	}
	topBdr := armCol
	if t.STALTATriggered || t.ML.TamperRisk >= 0.60 {
		topBdr = fb.ColRed
	}

	// Top status card (y = 19..46).
	c.FillRect(6, 19, 308, 27, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 27, topBdr)
	c.DrawBadge(9, 21, armLbl, fb.ColBg, armCol)
	c.DrawText(54, 22, fmt.Sprintf("STA/LTA:%4.1fx  PK:%4.2fg  LOG:%d", t.STALTA, t.PeakDynG, len(t.Events)), fb.ColFg, 1)

	c.DrawText(10, 35, fmt.Sprintf("ML: %-11s RISK:%3d%%", cls, riskPct), clsCol, 1)
	if t.STALTATriggered {
		c.DrawBadge(256, 33, "TRIGGER!", fb.ColBg, fb.ColRed)
	} else {
		c.DrawText(252, 35, "STEALTH", fb.ColMuted, 1)
	}

	// Center high-gain 60-point scrolling micro-seismograph oscilloscope (y = 49..117).
	const (
		plotX = 6
		plotY = 49
		plotW = 308
		plotH = 68
	)
	c.FillRect(plotX, plotY, plotW, plotH, fb.ColBg)
	c.DrawRect(plotX, plotY, plotW, plotH, fb.ColBorder)
	midY := plotY + plotH/2
	c.HLine(plotX+1, midY, plotW-2, fb.ColSurfaceAlt)
	c.HLine(plotX+1, plotY+plotH/4, plotW-2, fb.ColSurface)
	c.HLine(plotX+1, plotY+(3*plotH)/4, plotW-2, fb.ColSurface)

	maxAbs := float32(0.25)
	for _, v := range t.SeismoHistory {
		if av := absF32(v); av > maxAbs {
			maxAbs = av
		}
	}
	waveCol := fb.ColCyan
	if t.STALTATriggered || t.ML.TamperRisk >= 0.60 {
		waveCol = fb.ColRed
	} else if t.ML.TamperRisk >= 0.35 {
		waveCol = fb.ColAmber
	}
	if len(t.SeismoHistory) > 0 {
		c.DrawSparkline(plotX+4, plotY+4, plotW-8, plotH-8, t.SeismoHistory, -maxAbs, maxAbs, waveCol)
	} else {
		c.DrawTextCentered(160, midY-4, "Listening for micro-tremors...", fb.ColMuted, 1)
	}
	c.DrawText(10, plotY+3, fmt.Sprintf("+%.2fg", maxAbs), fb.ColMuted, 1)
	c.DrawText(10, plotY+plotH-10, fmt.Sprintf("-%.2fg", maxAbs), fb.ColMuted, 1)

	// Bottom forensic alert strip (y = 120..140).
	c.FillRect(6, 120, 308, 20, fb.ColSurface)
	if len(t.Events) > 0 {
		ev := t.Events[0]
		ts := ev.Timestamp
		if len(ts) >= 19 {
			ts = ts[11:19]
		}
		evCls, _ := tamperClassShort(ev.Kind)
		line := fmt.Sprintf("[%s] %s %.2fg STA %.1fx", ts, evCls, ev.PeakG, ev.STALTA)
		c.DrawRect(6, 120, 308, 20, fb.ColRed)
		c.DrawText(10, 126, truncate(line, 49), fb.ColAmber, 1)
	} else {
		c.DrawRect(6, 120, 308, 20, fb.ColBorder)
		c.DrawText(10, 126, "tamper_log.jsonl: 0 alerts (4 ARM to guard)", fb.ColMuted, 1)
	}

	armBtn, armBtnCol := "ARM", fb.ColRed
	if t.Armed {
		armBtn, armBtnCol = "SAFE", fb.ColEmerald
	}
	a.drawNavBarStyled(c, [5]string{armBtn, "CLR", "SAVE", "KNOK", "HOME"}, [5]uint16{armBtnCol, 0, fb.ColCyan, fb.ColMagenta, 0})
}
