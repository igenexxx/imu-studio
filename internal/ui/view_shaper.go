package ui

import (
	"context"
	"fmt"
	"math"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/input"
)

func (a *App) handleShaperKey(ctx context.Context, k input.KeyAction) {
	if a.Shaper.DualMode {
		a.handleShaperDualKey(ctx, k)
		return
	}
	switch k {
	case input.KeySoft4, input.KeyLeft, input.KeyRight, input.KeyUp, input.KeyDown:
		a.Shaper.AxisIdx = (a.Shaper.AxisIdx + 1) % 3
		a.showToast("Shaper Axis: "+a.Shaper.AxisLabel(), fb.ColCyan)
	case input.KeySoft5, input.KeyEnter:
		a.Shaper.DualMode = true
		a.showToast("Dual-Axis K1C Shaper Wizard", fb.ColMagenta)
	case input.KeySpace:
		if a.engine != nil {
			next := !a.snap.Vibration.PeakHoldEnabled
			a.engine.SetPeakHold(next)
			if !next {
				a.engine.ResetPeakHold()
			}
			a.RefreshSnapshot()
			a.showToast("Peak Hold: "+onOff(next), fb.ColMagenta)
		}
	case input.KeySoft6:
		name := "shaper_" + strings.ToLower(a.Shaper.AxisLabel())
		a.exportCSVToast(name)
	case input.KeySoft7:
		a.SetTab(TabVibFFT)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) shaperAxisData() (string, [64]float32, imudsp.VibMetrics, imuengine.ShaperRecommendation) {
	switch a.Shaper.AxisIdx % 3 {
	case 1:
		m := a.snap.Vibration.MetricsY
		return "Y", a.snap.Vibration.SpectrumY, m, imuengine.RecommendInputShaper("Y", m)
	case 2:
		m := a.snap.Vibration.MetricsZ
		return "Z", a.snap.Vibration.SpectrumZ, m, imuengine.RecommendInputShaper("Z", m)
	default:
		m := a.snap.Vibration.MetricsX
		return "X", a.snap.Vibration.SpectrumX, m, imuengine.RecommendInputShaper("X", m)
	}
}

func (a *App) drawShaper(c *fb.Canvas) {
	if a.Shaper.DualMode {
		a.drawShaperDual(c)
		return
	}
	axisLbl, spec, _, rec := a.shaperAxisData()

	// Left: 0-50 Hz axis resonance spectrum (x=6..166, y=20..140).
	c.FillRect(6, 20, 160, 120, fb.ColSurface)
	c.DrawRect(6, 20, 160, 120, fb.ColBorder)
	c.DrawText(11, 24, fmt.Sprintf("AXIS %s SPECTRUM", axisLbl), fb.ColCyan, 1)

	const (
		plotX = 12
		plotY = 36
		plotW = 148
		plotH = 84
	)
	c.FillRect(plotX, plotY, plotW, plotH, fb.ColBg)
	c.DrawRect(plotX, plotY, plotW, plotH, fb.ColBorder)
	c.HLine(plotX+1, plotY+plotH/2, plotW-2, fb.ColSurfaceAlt)

	maxV := float32(0.05)
	for k := 1; k < imudsp.FFTBins; k++ {
		if spec[k] > maxV {
			maxV = spec[k]
		}
	}
	scaleMax := maxV * 1.15
	for k := 1; k < imudsp.FFTBins; k++ {
		bx := plotX + 2 + (k*(plotW-4))/imudsp.FFTBins
		bh := int(math.Round(float64(spec[k]/scaleMax) * float64(plotH-4)))
		bh = max(0, min(plotH-3, bh))
		if bh > 0 {
			col := fb.ColCyan
			if bh > (plotH*2)/3 {
				col = fb.ColAmber
			}
			c.FillRect(bx, plotY+plotH-1-bh, 2, bh, col)
		}
	}

	// Bold vertical red marker at DominantHz.
	nyq := float32(a.Set.Settings.SampleRateHz) / 2.0
	if nyq <= 0 {
		nyq = 50.0
	}
	if rec.DominantHz > 0 {
		frac := max(float32(0), min(float32(1), rec.DominantHz/nyq))
		mx := plotX + 2 + int(math.Round(float64(frac)*float64(plotW-5)))
		c.VLine(mx, plotY+1, plotH-2, fb.ColRed)
		c.VLine(mx+1, plotY+1, plotH-2, fb.ColRed)
	}
	c.DrawText(plotX, 125, "0Hz", fb.ColMuted, 1)
	c.DrawText(plotX+plotW/2-10, 125, fmt.Sprintf("%.0fHz", nyq/2), fb.ColMuted, 1)
	c.DrawText(plotX+plotW-24, 125, fmt.Sprintf("%.0fHz", nyq), fb.ColMuted, 1)

	// Right: Klipper-ready Input Shaper config card (x=170..314, y=20..140).
	c.FillRect(170, 20, 144, 120, fb.ColSurface)
	c.DrawRect(170, 20, 144, 120, fb.ColMagenta)
	c.DrawText(176, 24, "KLIPPER SHAPER", fb.ColMagenta, 1)

	shCol := fb.ColEmerald
	if rec.RecommendedShaper == "EI" {
		shCol = fb.ColAmber
	}
	c.DrawBadge(176, 37, "AXIS "+axisLbl, fb.ColBg, fb.ColCyan)
	c.DrawBadge(228, 37, "TYPE "+rec.RecommendedShaper, fb.ColBg, shCol)

	c.DrawText(176, 54, fmt.Sprintf("FREQ: %5.1f Hz", rec.ShaperFreqHz), fb.ColCyan, 1)
	c.DrawText(176, 67, fmt.Sprintf("Q:%4.1f  Z:%4.2f", rec.QFactor, rec.DampingRatio), fb.ColFg, 1)
	c.HLine(174, 79, 136, fb.ColBorder)

	c.DrawText(176, 84, "MAX ACCEL:", fb.ColMuted, 1)
	c.DrawText(176, 95, fmt.Sprintf("%d mm/s2", rec.MaxAccelMMs2), fb.ColEmerald, 1)
	c.HLine(174, 108, 136, fb.ColBorder)

	axLo := strings.ToLower(axisLbl)
	c.DrawText(176, 113, fmt.Sprintf("shaper_type_%s: %s", axLo, strings.ToLower(rec.RecommendedShaper)), fb.ColMuted, 1)
	c.DrawText(176, 125, fmt.Sprintf("shaper_freq_%s: %.1f", axLo, rec.ShaperFreqHz), fb.ColMuted, 1)

	a.drawNavBarStyled(
		c,
		[5]string{"AX:" + axisLbl, "DUAL", "CSV", "FFT", "HOME"},
		[5]uint16{fb.ColCyan, fb.ColMagenta, fb.ColEmerald, 0, 0},
	)
}
