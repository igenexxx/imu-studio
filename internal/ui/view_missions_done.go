package ui

import (
	"fmt"

	"imu-studio/internal/fb"
)

func (a *App) drawMissionLevelDone(c *fb.Canvas) {
	e := a.snap.Attitude.Euler
	locked := a.snap.Attitude.LevelLocked
	col := fb.ColAmber
	pill := "TILTED"
	if locked {
		col = fb.ColEmerald
		pill = "LEVEL LOCKED!"
	}

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, col)
	c.DrawText(10, 23, "STEP 3/3: DIGITAL BUBBLE LEVEL", col, 1)
	c.DrawBadge(228, 21, pill, fb.ColBg, col)

	cx, cy, r := 74, 88, 38
	c.FillCircle(cx, cy, r, fb.ColSurface)
	c.DrawCircle(cx, cy, r, fb.ColBorder)
	c.DrawCircle(cx, cy, r/2, fb.ColBorder)
	c.DrawCircle(cx, cy, 7, fb.ColMuted)
	c.HLine(cx-r+4, cy, 2*r-8, fb.ColBorder)
	c.VLine(cx, cy-r+4, 2*r-8, fb.ColBorder)

	bx := cx + int(max(-30, min(30, e.RollDeg*2.0)))
	by := cy + int(max(-30, min(30, e.PitchDeg*2.0)))
	c.FillCircle(bx, by, 5, col)

	c.FillRect(130, 40, 184, 96, fb.ColSurface)
	c.DrawRect(130, 40, 184, 96, fb.ColBorder)
	c.DrawText(138, 46, "PITCH", fb.ColMuted, 1)
	c.DrawText(184, 46, fmt.Sprintf("%+6.2f deg", e.PitchDeg), fb.ColCyan, 1)
	c.DrawText(138, 62, "ROLL", fb.ColMuted, 1)
	c.DrawText(184, 62, fmt.Sprintf("%+6.2f deg", e.RollDeg), fb.ColCyan, 1)
	c.HLine(136, 78, 172, fb.ColBorder)
	c.DrawText(138, 84, "WHAT TO DO NEXT:", fb.ColEmerald, 1)
	nextMsg := "Adjust until bubble locks green"
	if locked {
		nextMsg = "Surface level! (+/-0.5 deg lock)"
	}
	c.DrawText(138, 98, truncate(nextMsg, 28), fb.ColFg, 1)
	c.DrawText(138, 114, "4 TARE re-zero | 5 BUBL view", fb.ColMuted, 1)

	a.drawNavBarStyled(c, [5]string{"TARE", "BUBL", "MNT", "", "BACK"}, [5]uint16{fb.ColEmerald, fb.ColCyan, 0, 0, 0})
}

func (a *App) drawMissionMagnetDone(c *fb.Canvas) {
	m := a.snap.Magnetic
	anom := m.Anomaly
	alert := (anom.Valid && anom.IsAnomaly) || m.DeltaNormUT >= 20.0
	col, pill := fb.ColEmerald, "EARTH OK"
	if alert {
		col, pill = fb.ColRed, "ANOMALY!"
	}

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, col)
	c.DrawText(10, 23, "STEP 3/3: METAL & MAGNET FINDER", col, 1)
	c.DrawBadge(250, 21, pill, fb.ColBg, col)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	c.DrawText(14, 44, fmt.Sprintf("dB: %.1f uT", m.DeltaNormUT), col, 2)
	c.DrawText(14, 65, fmt.Sprintf("|B|: %.1f uT  Base: %.1f uT  Z:%+.1f", m.NormUT, m.EarthBaseUT, anom.AnomalyZ), fb.ColFg, 1)
	c.HLine(12, 79, 296, fb.ColBorder)
	c.DrawText(14, 84, "WHAT TO DO NEXT:", fb.ColCyan, 1)
	advice := asciiClean(a.snap.Diagnosis.MagAdvice)
	if advice == "" {
		advice = "Sweep slowly across surface or press 5 RADAR."
	}
	drawWrapped2Lines(c, 14, 98, advice, 48, col)

	a.drawNavBarStyled(c, [5]string{"ZERO", "RADAR", "", "", "BACK"}, [5]uint16{fb.ColCyan, fb.ColAmber, 0, 0, 0})
}

func (a *App) drawMissionMachineDone(c *fb.Canvas, snap missionSnap) {
	m := a.snap.Vibration.Metrics
	if snap.HasSampledVib {
		m = snap.SampledMetrics
	}
	ml := a.snap.Vibration.ML
	grade := nonEmptyGrade(m.ISOGrade)
	gCol := isoGradeCol(grade)

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, gCol)
	c.DrawText(10, 23, "STEP 3/3: MACHINE HEALTH CHECK", gCol, 1)
	c.DrawBadge(256, 21, "ISO "+grade, fb.ColBg, gCol)

	c.FillRect(6, 38, 72, 99, fb.ColSurface)
	c.DrawRect(6, 38, 72, 99, gCol)
	c.DrawTextCentered(42, 46, "ISO", fb.ColMuted, 1)
	c.DrawTextCentered(42, 62, grade, gCol, 3)
	c.DrawTextCentered(42, 98, fmt.Sprintf("%.2f", m.RMSVelMMs), fb.ColFg, 1)
	c.DrawTextCentered(42, 110, "mm/s", fb.ColMuted, 1)

	c.FillRect(82, 38, 232, 99, fb.ColSurface)
	c.DrawRect(82, 38, 232, 99, fb.ColBorder)
	c.DrawText(90, 44, fmt.Sprintf("PEAK: %.1fHz (%.0fRPM)", m.PeakFreqHz, m.PeakRPM), fb.ColCyan, 1)
	c.DrawText(90, 56, fmt.Sprintf("RMS:%.2fmm/s Q:%.1f", m.RMSVelMMs, m.QFactor), fb.ColFg, 1)
	c.DrawText(90, 68, fmt.Sprintf("ML: %s (%.0f%%)", vibClassShort(ml.Label), ml.Confidence*100), fb.ColMagenta, 1)
	c.HLine(88, 80, 220, fb.ColBorder)
	c.DrawText(90, 85, "WHAT TO DO NEXT:", fb.ColEmerald, 1)
	advice := asciiClean(a.snap.Diagnosis.VibAdvice)
	if advice == "" {
		advice = asciiClean(m.Summary)
	}
	drawWrapped2Lines(c, 90, 98, advice, 36, gCol)

	a.drawNavBarStyled(c, [5]string{"FFT", "SHPR", "LRN", "", "BACK"}, [5]uint16{fb.ColCyan, fb.ColMagenta, fb.ColEmerald, 0, 0})
}

func (a *App) drawMissionTamperDone(c *fb.Canvas) {
	t := a.snap.Tamper
	col, st := fb.ColRed, "ARMED (STEALTH)"
	if !t.Armed {
		col, st = fb.ColAmber, "DISARMED"
	}
	cls, clsCol := tamperClassShort(t.ML.Label)

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, col)
	c.DrawText(10, 23, "STEP 3/3: ANTI-THEFT TAMPER GUARD", col, 1)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	c.DrawText(14, 44, "STATUS: "+st, col, 1)
	c.DrawText(14, 57, fmt.Sprintf("STA/LTA: %.2fx  PEAK: %.2fg  ML: %s", t.STALTA, t.PeakDynG, cls), clsCol, 1)
	c.DrawText(14, 70, fmt.Sprintf("SOUND: SILENT  ALERTS LOGGED: %d", len(t.Events)), fb.ColMuted, 1)
	c.HLine(12, 83, 296, fb.ColBorder)
	c.DrawText(14, 88, "WHAT TO DO NEXT:", fb.ColCyan, 1)
	advice := asciiClean(a.snap.Diagnosis.TamperAdvice)
	if advice == "" {
		advice = "Leave unattended; BlackBox auto-saves triggers."
	}
	drawWrapped2Lines(c, 14, 101, advice, 48, fb.ColFg)

	a.drawNavBarStyled(c, [5]string{"SEIS", "SAFE", "", "", "BACK"}, [5]uint16{fb.ColRed, fb.ColAmber, 0, 0, 0})
}

func (a *App) drawMissionCompassCalDone(c *fb.Canvas, snap missionSnap) {
	col, title := fb.ColEmerald, "CALIBRATION SAVED"
	if !snap.CalSuccess {
		col, title = fb.ColAmber, "MORE COVERAGE NEEDED"
	}
	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, col)
	c.DrawText(10, 23, "STEP 3/3: 3D COMPASS CALIBRATION", col, 1)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	c.DrawTextCentered(160, 46, title, col, 1)
	c.DrawTextCentered(160, 62, fmt.Sprintf("Sphere Quality: %d%%", snap.CalSavedPct), fb.ColCyan, 2)
	c.DrawTextCentered(160, 86, fmt.Sprintf("Earth Field: %.1f uT (saved)", a.snap.Magnetic.EarthBaseUT), fb.ColFg, 1)
	advice := asciiClean(a.snap.Diagnosis.MagAdvice)
	if advice == "" {
		advice = "Press 4 COMP for tilt-compensated compass."
	}
	c.DrawTextCentered(160, 108, truncate(advice, 48), fb.ColEmerald, 1)

	a.drawNavBarStyled(c, [5]string{"COMP", "REDO", "", "", "BACK"}, [5]uint16{fb.ColEmerald, fb.ColAmber, 0, 0, 0})
}

func (a *App) drawMissionLearnDone(c *fb.Canvas, snap missionSnap) {
	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, fb.ColEmerald)
	c.DrawText(10, 23, "STEP 3/3: HEALTHY MACHINE LEARNED", fb.ColEmerald, 1)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	c.DrawText(14, 46, "BASELINE: "+truncate(snap.LearnedName, 34), fb.ColCyan, 1)
	c.DrawText(14, 60, fmt.Sprintf("RMS: %.2f mm/s   PEAK: %.1f Hz", snap.LearnedRMS, snap.LearnedHz), fb.ColFg, 1)
	c.DrawText(14, 74, fmt.Sprintf("16D VibNet Embedding Stored (%d total)", len(a.snap.Machines)), fb.ColMagenta, 1)
	c.HLine(12, 87, 296, fb.ColBorder)
	c.DrawText(14, 92, "WHAT TO DO NEXT:", fb.ColEmerald, 1)
	next := asciiClean(a.snap.Diagnosis.NextAction)
	if next == "" {
		next = "Press 4 DRFT to monitor machine drift live."
	}
	drawWrapped2Lines(c, 14, 105, next, 48, fb.ColFg)

	a.drawNavBarStyled(c, [5]string{"DRFT", "REDO", "", "", "BACK"}, [5]uint16{fb.ColEmerald, fb.ColCyan, 0, 0, 0})
}

func drawWrapped2Lines(c *fb.Canvas, x, y int, text string, maxCols int, col uint16) {
	if len(text) <= maxCols {
		c.DrawText(x, y, text, col, 1)
		return
	}
	split := maxCols
	for i := maxCols; i > maxCols/2; i-- {
		if text[i] == ' ' {
			split = i
			break
		}
	}
	line1 := text[:split]
	rest := text[split:]
	if len(rest) > 0 && rest[0] == ' ' {
		rest = rest[1:]
	}
	c.DrawText(x, y, line1, col, 1)
	c.DrawText(x, y+13, truncate(rest, maxCols), col, 1)
}
