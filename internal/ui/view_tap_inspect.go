package ui

import (
	"fmt"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleTapInspectKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.enrollTapSurface()
	case input.KeySoft5, input.KeyDel:
		if a.engine != nil {
			a.engine.ResetTap()
			a.RefreshSnapshot()
			a.showToast("Tap impulse cleared", fb.ColMuted)
		}
	case input.KeySoft6:
		a.SetTab(TabMagnet)
	case input.KeySoft7:
		a.saveSnapshotToast("tap_xray", "Wall/material tap impulse capture")
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) enrollTapSurface() {
	if a.engine == nil {
		return
	}
	a.Tap.EnrollCount++
	name := fmt.Sprintf("Surface_%d", max(a.Tap.EnrollCount, len(a.snap.Tap.Surfaces)+1))
	prof, err := a.engine.EnrollSurface(name)
	if err != nil {
		a.showToast("Tap first: "+truncate(err.Error(), 22), fb.ColAmber)
		return
	}
	a.RefreshSnapshot()
	a.showToast("Enrolled 16D ref "+truncate(prof.Name, 18), fb.ColEmerald)
}

func (a *App) drawTapInspect(c *fb.Canvas) {
	tap := a.snap.Tap
	hollowPct := max(float32(0), min(float32(100), tap.ML.Hollowness*100))
	hCol := hollownessCol(hollowPct)
	if !tap.HasTap {
		hCol = fb.ColCyan
	}

	// Top summary card (y = 19..46).
	c.FillRect(6, 19, 308, 28, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 28, hCol)

	verdict := "WAIT FOR TAP..."
	if tap.Capturing {
		verdict = "CAPTURING TAP..."
	} else if tap.HasTap {
		verdict = fmt.Sprintf("%s %.0f%%", tapMaterialLabel(tap.ML.Label), tap.ML.Confidence*100)
	}
	c.DrawText(10, 22, truncate(verdict, 30), hCol, 1)

	studBadge, studCol := "NO METAL", fb.ColEmerald
	if tap.StudDetected {
		studBadge = fmt.Sprintf("STUD +%.0fuT!", tap.MagDeltaUT)
		studCol = fb.ColAmber
		if tap.MagDeltaUT >= 30.0 {
			studCol = fb.ColRed
		}
	}
	c.DrawBadge(312-(len(studBadge)*6+3), 21, studBadge, fb.ColBg, studCol)

	sub := fmt.Sprintf("IMUTapNet-1D | BMM150 dB: +%.1fuT", tap.MagDeltaUT)
	if tap.HasTap && tap.Metrics.ReboundCount > 0 {
		sub = fmt.Sprintf("IMUTapNet-1D | REB:%d | dB:+%.1fuT", tap.Metrics.ReboundCount, tap.MagDeltaUT)
	}
	c.DrawText(10, 35, truncate(sub, 49), fb.ColMuted, 1)

	// Middle left (x = 6..186, y = 50..118): 64-sample Impulse Ring-Down Waveform.
	a.drawTapWaveformBox(c, hCol)

	// Middle right (x = 190..314, y = 50..118): Hollowness gauge & metrics.
	a.drawTapMetricsBox(c, hollowPct, hCol)

	// Bottom status strip (y = 121..139).
	c.FillRect(6, 121, 308, 18, fb.ColSurface)
	c.DrawRect(6, 121, 308, 18, fb.ColBorder)
	c.DrawText(10, 126, "Hold flat & tap once  |  4 ENRL saves 16D ref", fb.ColFg, 1)

	a.drawNavBarStyled(
		c,
		[5]string{"ENRL", "CLR", "MAG", "SAV", "HOME"},
		[5]uint16{fb.ColEmerald, 0, fb.ColAmber, fb.ColCyan, 0},
	)
}

func (a *App) drawTapWaveformBox(c *fb.Canvas, waveCol uint16) {
	tap := a.snap.Tap
	c.FillRect(6, 50, 180, 68, fb.ColSurface)
	c.DrawRect(6, 50, 180, 68, fb.ColBorder)
	c.DrawText(10, 53, "IMPULSE RING-DOWN", fb.ColCyan, 1)
	c.DrawText(156, 53, "64pt", fb.ColMuted, 1)

	px, py, pw, ph := 10, 63, 172, 51
	c.FillRect(px, py, pw, ph, fb.ColBg)
	c.DrawRect(px, py, pw, ph, fb.ColBorder)
	c.HLine(px+1, py+ph/2, pw-2, fb.ColSurfaceAlt)
	// Impact onset marker at sample 16/64.
	onsetX := px + 2 + (16*(pw-4))/63
	c.VLine(onsetX, py+1, ph-2, fb.ColSurfaceAlt)

	if !tap.HasTap {
		c.DrawTextCentered(px+pw/2, py+22, "Tap wall or tank...", fb.ColMuted, 1)
		return
	}
	peak := float32(0.25)
	for _, v := range tap.Waveform {
		peak = max(peak, absF32(v))
	}
	c.DrawSparkline(px+2, py+2, pw-4, ph-4, tap.Waveform[:], -peak, peak, waveCol)
}

func (a *App) drawTapMetricsBox(c *fb.Canvas, hollowPct float32, hCol uint16) {
	tap := a.snap.Tap
	c.FillRect(190, 50, 124, 68, fb.ColSurface)
	c.DrawRect(190, 50, 124, 68, fb.ColBorder)

	c.DrawText(195, 53, fmt.Sprintf("HOLLOW  %3.0f%%", hollowPct), hCol, 1)
	drawHollownessBar(c, 195, 63, 114, 9, hollowPct)

	c.DrawText(195, 76, fmt.Sprintf("DECAY: %4.0fms", tap.Metrics.DecayMs), fb.ColFg, 1)
	c.DrawText(195, 86, fmt.Sprintf("DRUM:  %4.0fHz", tap.Metrics.DrumHz), fb.ColCyan, 1)
	c.DrawText(195, 96, fmt.Sprintf("PEAK:  %4.2fg", tap.Metrics.PeakG), fb.ColAmber, 1)

	refLine, refCol := fmt.Sprintf("REFS: %d saved", len(tap.Surfaces)), fb.ColMuted
	if tap.BestSurfaceName != "" {
		refLine = fmt.Sprintf("REF:%s %.0f%%", truncate(tap.BestSurfaceName, 9), tap.BestSurfaceCos*100)
		refCol = fb.ColEmerald
	}
	c.DrawText(195, 107, truncate(refLine, 19), refCol, 1)
}

func drawHollownessBar(c *fb.Canvas, x, y, w, h int, pct float32) {
	c.FillRect(x, y, w, h, fb.ColBg)
	c.DrawRect(x, y, w, h, fb.ColBorder)
	fillW := int(float32(w-2) * max(float32(0), min(float32(100), pct)) / 100.0)
	for dx := range fillW {
		frac := float32(dx) / float32(max(1, w-2))
		col := fb.ColEmerald
		if frac >= 0.65 {
			col = fb.ColRed
		} else if frac >= 0.35 {
			col = fb.ColAmber
		}
		c.VLine(x+1+dx, y+1, h-2, col)
	}
}

func hollownessCol(pct float32) uint16 {
	switch {
	case pct >= 65.0:
		return fb.ColRed
	case pct >= 35.0:
		return fb.ColAmber
	default:
		return fb.ColEmerald
	}
}

func tapMaterialLabel(raw string) string {
	switch raw {
	case "Hollow_Drywall_Panel", "Hollow_Drywall":
		return "HOLLOW DRYWALL"
	case "Solid_Concrete_Stone", "Concrete_Brick":
		return "SOLID CONCRETE"
	case "Wood_Stud_Beam", "Solid_Wood":
		return "WOOD STUD"
	case "Metal_Sheet_Ring", "Metal_Hollow", "Metal_Solid":
		return "METAL RING"
	case "Empty_Container_Drum":
		return "EMPTY DRUM"
	case "Full_Liquid_Damped":
		return "FULL LIQUID"
	case "Loose_Rattle_Joint":
		return "LOOSE RATTLE"
	case "Soft_Foam_Fabric", "Composite_Foam":
		return "SOFT FOAM"
	case "":
		return "UNKNOWN"
	default:
		return truncate(strings.ToUpper(strings.ReplaceAll(raw, "_", " ")), 16)
	}
}
