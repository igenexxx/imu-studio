package ui

import (
	"fmt"
	"math"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/input"
)

func (a *App) handleVibKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyUp:
		a.Vib.Axis = (a.Vib.Axis + 1) % 4
		a.showToast("FFT Axis: "+a.Vib.Axis.Label(), fb.ColCyan)
	case input.KeyDown:
		a.Vib.Axis = (a.Vib.Axis + 3) % 4
	case input.KeySoft5:
		if a.engine != nil {
			next := !a.snap.Vibration.PeakHoldEnabled
			a.engine.SetPeakHold(next)
			if !next {
				a.engine.ResetPeakHold()
				a.showToast("Peak Hold OFF (cleared)", fb.ColMuted)
			} else {
				a.showToast("Peak Hold ON", fb.ColMagenta)
			}
			a.RefreshSnapshot()
		}
	case input.KeyDel, input.KeySpace:
		if a.engine != nil {
			a.engine.ResetPeakHold()
			a.RefreshSnapshot()
			a.showToast("Peak Hold reset", fb.ColAmber)
		}
	case input.KeySoft6, input.KeyTab, input.KeyRight:
		a.Vib.View = (a.Vib.View + 1) % 3
	case input.KeyLeft:
		a.Vib.View = (a.Vib.View + 2) % 3
	case input.KeySoft7:
		a.SetTab(TabShaper)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawVibFFT(c *fb.Canvas) {
	m := a.axisMetrics(a.Vib.Axis)
	ml := a.snap.Vibration.ML
	grade := m.ISOGrade
	if grade == "" {
		grade = "A"
	}
	gCol := isoGradeCol(grade)

	// Top KPI strip (y = 19..43).
	c.FillRect(6, 19, 308, 24, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 24, gCol)
	c.DrawBadge(9, 21, "ISO "+grade, fb.ColBg, gCol)
	kpi1 := fmt.Sprintf("PK:%4.1fHz/%4.0fRPM  RMS:%4.2f", m.PeakFreqHz, m.PeakRPM, m.RMSVelMMs)
	c.DrawText(48, 22, truncate(kpi1, 44), fb.ColFg, 1)

	mlTxt := fmt.Sprintf("AX:%-3s ML:%s %.0f%%", a.Vib.Axis.Label(), vibClassShort(ml.Label), ml.Confidence*100)
	c.DrawText(10, 33, truncate(mlTxt, 40), fb.ColMagenta, 1)
	if a.snap.Vibration.PeakHoldEnabled {
		c.DrawText(278, 33, "HOLD", fb.ColMagenta, 1)
	}

	switch a.Vib.View {
	case VibViewWave:
		a.drawVibWave(c)
	case VibViewWaterfall:
		a.drawVibWaterfall(c)
	default:
		a.drawVibSpectrum(c, m)
	}

	holdCol := uint16(0)
	if a.snap.Vibration.PeakHoldEnabled {
		holdCol = fb.ColMagenta
	}
	a.drawNavBarStyled(
		c,
		[5]string{"AX:" + a.Vib.Axis.Label(), "HOLD", a.Vib.View.Label(), "SHPR", "HOME"},
		[5]uint16{fb.ColCyan, holdCol, fb.ColEmerald, fb.ColMagenta, 0},
	)
}

func (a *App) drawVibSpectrum(c *fb.Canvas, m imudsp.VibMetrics) {
	spec := a.axisSpectrum(a.Vib.Axis)
	hold := a.snap.Vibration.PeakHold

	c.FillRect(6, 46, 308, 94, fb.ColSurface)
	c.DrawRect(6, 46, 308, 94, fb.ColBorder)

	const (
		plotX = 30
		plotY = 49
		plotW = 256 // 64 bins * 4 px
		plotH = 68
	)
	c.FillRect(plotX, plotY, plotW, plotH, fb.ColBg)
	c.DrawRect(plotX, plotY, plotW, plotH, fb.ColBorder)
	for _, gy := range []int{plotY + plotH/4, plotY + plotH/2, plotY + (3*plotH)/4} {
		c.HLine(plotX+1, gy, plotW-2, fb.ColSurfaceAlt)
	}

	maxV := float32(0.05)
	peakBin := 1
	var peakVal float32
	for k := 1; k < imudsp.FFTBins; k++ {
		if spec[k] > maxV {
			maxV = spec[k]
		}
		if spec[k] > peakVal {
			peakVal = spec[k]
			peakBin = k
		}
		if a.Vib.Axis == VibAxisMag && a.snap.Vibration.PeakHoldEnabled && hold[k] > maxV {
			maxV = hold[k]
		}
	}
	scaleMax := maxV * 1.12

	for k := range imudsp.FFTBins {
		bx := plotX + k*4
		v := spec[k]
		bh := int(math.Round(float64(v/scaleMax) * float64(plotH-4)))
		bh = max(0, min(plotH-3, bh))
		if bh > 0 {
			barCol := fb.ColCyan
			if k == peakBin && peakVal > 0.01 {
				barCol = fb.ColAmber
			} else if bh > (plotH*2)/3 {
				barCol = fb.ColEmerald
			}
			c.FillRect(bx+1, plotY+plotH-1-bh, 3, bh, barCol)
		}
		if a.Vib.Axis == VibAxisMag && a.snap.Vibration.PeakHoldEnabled && hold[k] > 0.002 {
			hh := int(math.Round(float64(hold[k]/scaleMax) * float64(plotH-4)))
			hh = max(1, min(plotH-3, hh))
			c.HLine(bx+1, plotY+plotH-1-hh, 3, fb.ColMagenta)
		}
	}

	// Axis labels (left g scale, bottom 0-50 Hz ticks).
	c.DrawText(8, plotY, fmt.Sprintf("%.2f", scaleMax), fb.ColMuted, 1)
	c.DrawText(8, plotY+plotH-8, "0.0g", fb.ColMuted, 1)
	nyq := float32(a.Set.Settings.SampleRateHz) / 2.0
	if nyq <= 0 {
		nyq = 50.0
	}
	c.DrawText(plotX, 119, "0Hz", fb.ColMuted, 1)
	c.DrawText(plotX+plotW/4-8, 119, fmt.Sprintf("%.0f", nyq*0.25), fb.ColMuted, 1)
	c.DrawText(plotX+plotW/2-8, 119, fmt.Sprintf("%.0f", nyq*0.5), fb.ColMuted, 1)
	c.DrawText(plotX+(3*plotW)/4-8, 119, fmt.Sprintf("%.0f", nyq*0.75), fb.ColMuted, 1)
	c.DrawText(plotX+plotW-22, 119, fmt.Sprintf("%.0fHz", nyq), fb.ColMuted, 1)
	c.DrawText(plotX+plotW-38, plotY+3, fmt.Sprintf("Q:%4.1f", m.QFactor), fb.ColAmber, 1)

	advice := asciiClean(a.snap.Diagnosis.VibAdvice)
	if advice != "" {
		c.FillRect(8, 128, 304, 11, fb.ColSurfaceAlt)
		c.DrawText(11, 130, truncate(advice, 49), isoGradeCol(m.ISOGrade), 1)
	}
}

func (a *App) drawVibWave(c *fb.Canvas) {
	c.FillRect(6, 46, 308, 94, fb.ColSurface)
	c.DrawRect(6, 46, 308, 94, fb.ColBorder)

	waves := [3]struct {
		lbl  string
		vals []float32
		col  uint16
	}{
		{"X", a.snap.Vibration.WaveX, fb.ColCyan},
		{"Y", a.snap.Vibration.WaveY, fb.ColEmerald},
		{"Z", a.snap.Vibration.WaveZ, fb.ColAmber},
	}
	maxAbs := float32(0.15)
	for _, w := range waves {
		for _, v := range w.vals {
			if av := absF32(v); av > maxAbs {
				maxAbs = av
			}
		}
	}
	for i, w := range waves {
		y := 50 + i*29
		c.DrawText(10, y+9, w.lbl, w.col, 1)
		c.FillRect(22, y, 286, 25, fb.ColBg)
		c.DrawRect(22, y, 286, 25, fb.ColBorder)
		c.HLine(23, y+12, 284, fb.ColSurfaceAlt)
		if len(w.vals) > 0 {
			c.DrawSparkline(24, y+2, 282, 21, w.vals, -maxAbs, maxAbs, w.col)
		}
	}
}

func (a *App) drawVibWaterfall(c *fb.Canvas) {
	c.FillRect(6, 46, 308, 94, fb.ColSurface)
	c.DrawRect(6, 46, 308, 94, fb.ColBorder)

	const (
		plotX = 30
		plotY = 50
		plotW = 256
		plotH = 76
	)
	c.FillRect(plotX, plotY, plotW, plotH, fb.ColBg)
	c.DrawRect(plotX, plotY, plotW, plotH, fb.ColBorder)

	rows := a.snap.Vibration.Waterfall
	if len(rows) == 0 {
		c.DrawTextCentered(plotX+plotW/2, plotY+32, "Collecting FFT waterfall...", fb.ColMuted, 1)
		return
	}
	rowH := max(2, plotH/max(1, len(rows)))
	for rIdx := range rows {
		row := rows[len(rows)-1-rIdx] // newest at top
		ry := plotY + 1 + rIdx*rowH
		if ry >= plotY+plotH-1 {
			break
		}
		h := min(rowH, plotY+plotH-1-ry)
		for k := range imudsp.FFTBins {
			t := imudsp.NormalizeLogFFTBin(row[k], 25.0)
			c.FillRect(plotX+k*4, ry, 4, h, fb.WaterfallColor(t))
		}
	}
	c.DrawText(8, plotY+2, "NEW", fb.ColCyan, 1)
	c.DrawText(8, plotY+plotH-8, "OLD", fb.ColMuted, 1)
	c.DrawText(plotX, 130, "0Hz", fb.ColMuted, 1)
	c.DrawText(plotX+plotW/2-10, 130, "25Hz", fb.ColMuted, 1)
	c.DrawText(plotX+plotW-24, 130, "50Hz", fb.ColMuted, 1)
}
