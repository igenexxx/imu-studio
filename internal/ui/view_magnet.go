package ui

import (
	"fmt"

	"imu-studio/internal/fb"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/input"
)

func (a *App) handleMagnetKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			if a.snap.Magnetic.Tared {
				a.engine.ClearMagneticTare()
				a.showToast("Magnetic tare cleared", fb.ColMuted)
			} else {
				a.engine.TareMagnetic()
				a.showToast("Earth field zeroed (tare ON)", fb.ColCyan)
			}
			a.RefreshSnapshot()
		}
	case input.KeySoft5:
		a.Set.Settings.GeigerAudio = !a.Set.Settings.GeigerAudio
		a.persistSettings()
		if a.engine != nil {
			a.engine.UpdateSettings(a.Set.Settings)
		}
		if a.Set.Settings.GeigerAudio {
			a.showToast("Geiger audio ON", fb.ColEmerald)
		} else {
			a.showToast("Geiger audio OFF", fb.ColMuted)
		}
	case input.KeySoft6:
		a.Missions.mu.Lock()
		a.Missions.Cursor = int(MissionCompassCal)
		a.Missions.mu.Unlock()
		a.SetTab(TabMissions)
		a.startMission(nil, MissionCompassCal)
	case input.KeySoft7:
		a.saveSnapshotToast("magnet", "Magnetic finder capture")
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawMagnet(c *fb.Canvas) {
	m := a.snap.Magnetic
	tel := a.snap.Telemetry
	anom := m.Anomaly

	strong := imuengine.IsStrongMagAnomaly(m)
	warn := imuengine.IsMagDistortedWarn(m)
	alert := strong || warn
	statusCol, badge := fb.ColEmerald, "EARTH OK"
	if strong {
		statusCol, badge = fb.ColRed, "MAGNET!"
	} else if warn {
		statusCol, badge = fb.ColAmber, "METAL/MAG!"
	}

	// Top status card (y = 19..45).
	c.FillRect(6, 19, 308, 26, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 26, statusCol)
	c.DrawText(10, 22, fmt.Sprintf("|B|:%5.1fuT  dB:%5.1fuT  Z:%+4.1f", m.NormUT, m.DeltaNormUT, anom.AnomalyZ), fb.ColFg, 1)
	c.DrawBadge(312-(len(badge)*6+3), 21, badge, fb.ColBg, statusCol)

	reason := "Nominal Earth geomagnetic field"
	if alert && anom.FaultReason != "" {
		reason = asciiClean(anom.FaultReason)
	} else if m.Tared {
		reason = "Zero-tare active (ambient subtracted)"
	}
	c.DrawText(10, 34, truncate(reason, 49), statusCol, 1)

	// Left: 3-axis (Bx, By, Bz) zero-centered bars (x = 6..148, y = 48..140).
	c.FillRect(6, 48, 142, 92, fb.ColSurface)
	c.DrawRect(6, 48, 142, 92, fb.ColBorder)
	c.DrawText(11, 52, "3-AXIS B (uT)", fb.ColCyan, 1)
	axes := [3]struct {
		lbl string
		val float32
		col uint16
	}{
		{"Bx", tel.MagUT[0], fb.ColCyan},
		{"By", tel.MagUT[1], fb.ColEmerald},
		{"Bz", tel.MagUT[2], fb.ColAmber},
	}
	for i, ax := range axes {
		y := 66 + i*24
		c.DrawText(11, y, fmt.Sprintf("%s %+6.1f", ax.lbl, ax.val), ax.col, 1)
		drawZeroCenteredBar(c, 11, y+10, 130, 8, ax.val, 160.0, ax.col)
	}

	// Right: 60-point sweeping dUT sparkline (x = 152..314, y = 48..140).
	c.FillRect(152, 48, 162, 92, fb.ColSurface)
	c.DrawRect(152, 48, 162, 92, fb.ColBorder)
	c.DrawText(157, 52, "dUT TRACE (60pt)", fb.ColAmber, 1)
	if m.Tared {
		c.DrawText(278, 52, "TARE", fb.ColCyan, 1)
	}

	plotX, plotY, plotW, plotH := 158, 65, 150, 58
	c.FillRect(plotX, plotY, plotW, plotH, fb.ColBg)
	c.DrawRect(plotX, plotY, plotW, plotH, fb.ColBorder)
	c.HLine(plotX+1, plotY+plotH/2, plotW-2, fb.ColSurfaceAlt)

	maxV := float32(30.0)
	for _, v := range m.History {
		if v > maxV {
			maxV = v
		}
	}
	if len(m.History) > 0 {
		c.DrawSparkline(plotX+2, plotY+2, plotW-4, plotH-4, m.History, 0, maxV*1.1, statusCol)
	} else {
		c.DrawTextCentered(plotX+plotW/2, plotY+24, "Waiting...", fb.ColMuted, 1)
	}
	c.DrawText(158, 128, fmt.Sprintf("BASE:%4.1f  MAX:%5.1f", m.EarthBaseUT, maxV), fb.ColMuted, 1)

	geigCol := uint16(0)
	if a.Set.Settings.GeigerAudio {
		geigCol = fb.ColEmerald
	}
	a.drawNavBarStyled(c, [5]string{"ZERO", "GEIG", "CAL", "SAVE", "HOME"}, [5]uint16{fb.ColCyan, geigCol, 0, fb.ColEmerald, 0})
}

func drawZeroCenteredBar(c *fb.Canvas, x, y, w, h int, val, maxAbs float32, col uint16) {
	c.FillRect(x, y, w, h, fb.ColBg)
	c.DrawRect(x, y, w, h, fb.ColBorder)
	mid := x + w/2
	c.VLine(mid, y+1, h-2, fb.ColMuted)
	half := w/2 - 2
	frac := max(-float32(1), min(float32(1), val/maxAbs))
	span := int(float32(half) * frac)
	if span > 0 {
		c.FillRect(mid+1, y+1, span, h-2, col)
	} else if span < 0 {
		c.FillRect(mid+span, y+1, -span, h-2, col)
	}
}
