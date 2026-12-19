package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imustore"
	"imu-studio/internal/input"
)

var savedActions = [5]struct {
	Label string
	Col   uint16
}{
	{"1. Interactive Replay (FFT / Wave / G-G)", fb.ColCyan},
	{"2. Export CSV (~/imu-studio/exports/)", fb.ColEmerald},
	{"3. Export Markdown Report (.md)", fb.ColMagenta},
	{"4. Compare vs Live Machine", fb.ColAmber},
	{"5. Delete Capture", fb.ColRed},
}

func (a *App) handleSavedActionKey(k input.KeyAction) {
	n := len(savedActions)
	switch k {
	case input.KeyUp:
		a.Saved.ActionCursor = (a.Saved.ActionCursor + n - 1) % n
	case input.KeyDown:
		a.Saved.ActionCursor = (a.Saved.ActionCursor + 1) % n
	case input.KeySoft8:
		a.Saved.ActionOpen = false
	case input.KeyEnter, input.KeySoft4:
		a.runSavedAction(a.Saved.ActionCursor)
	}
}

func (a *App) runSavedAction(idx int) {
	if a.Saved.Cursor >= len(a.Saved.Items) {
		a.Saved.ActionOpen = false
		return
	}
	rec := a.Saved.Items[a.Saved.Cursor]
	a.Saved.ActionOpen = false
	switch idx {
	case 0:
		a.openSavedReplay(rec)
	case 1:
		base := strings.TrimSuffix(rec.Name, ".imujson")
		a.exportCSVToast(base)
	case 2:
		a.exportMarkdownToast(rec.Name)
	case 3:
		live := a.snap.Vibration.Metrics
		a.showToast(
			fmt.Sprintf("vs Live: dRMS %+.2f | dPk %+.1fHz", live.RMSVelMMs-rec.RMSVelMMs, live.PeakFreqHz-rec.PeakFreqHz),
			fb.ColAmber,
		)
	case 4:
		a.Saved.ConfirmDelete = true
	}
}

func (a *App) openSavedReplay(rec imustore.CaptureRecord) {
	a.Saved.ReplayCache = computeReplayAnalysis(rec, float32(a.Set.Settings.SampleRateHz))
	a.Saved.ReplayView = ReplayFFT
	a.Saved.ReplayOpen = true
}

func (a *App) exportMarkdownToast(captureName string) {
	if a.engine == nil {
		return
	}
	p, err := a.engine.ExportDiagnosticMarkdown(captureName)
	if err != nil {
		a.showToast("MD err: "+truncate(err.Error(), 24), fb.ColRed)
		return
	}
	a.showToast("MD saved: "+truncate(filepath.Base(p), 24), fb.ColMagenta)
}

func (a *App) drawSavedActionSheet(c *fb.Canvas, rec imustore.CaptureRecord) {
	c.FillRect(16, 24, 288, 114, fb.ColSurface)
	c.DrawRect(16, 24, 288, 114, fb.ColCyan)
	c.FillRect(17, 25, 286, 14, fb.ColSurfaceAlt)
	c.DrawText(22, 28, truncate("ACTION: "+rec.Name, 45), fb.ColCyan, 1)

	for i, act := range savedActions {
		y := 42 + i*18
		sel := i == a.Saved.ActionCursor
		bg, bdr := fb.ColSurface, fb.ColBorder
		if sel {
			bg, bdr = fb.ColNavActive, act.Col
		}
		c.FillRect(22, y, 276, 16, bg)
		c.DrawRect(22, y, 276, 16, bdr)
		prefix := "  "
		if sel {
			prefix = "> "
		}
		c.DrawText(26, y+4, truncate(prefix+act.Label, 43), act.Col, 1)
	}
	a.drawNavBarStyled(c, [5]string{"RUN", "", "", "", "BACK"}, [5]uint16{fb.ColEmerald, 0, 0, 0, 0})
}

func (a *App) handleSavedReplayKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyTab, input.KeyRight:
		a.Saved.ReplayView = (a.Saved.ReplayView + 1) % 3
	case input.KeyLeft:
		a.Saved.ReplayView = (a.Saved.ReplayView + 2) % 3
	case input.KeySoft5:
		if a.Saved.ReplayCache != nil {
			base := strings.TrimSuffix(a.Saved.ReplayCache.Record.Name, ".imujson")
			a.exportCSVToast(base)
		}
	case input.KeySoft6:
		if a.Saved.ReplayCache != nil {
			a.exportMarkdownToast(a.Saved.ReplayCache.Record.Name)
		}
	case input.KeySoft8:
		a.Saved.ReplayOpen = false
		a.Saved.ReplayCache = nil
	}
}

func computeReplayAnalysis(rec imustore.CaptureRecord, fallbackSR float32) *ReplayAnalysis {
	sr := estimateReplaySR(rec.Samples, fallbackSR)
	n := len(rec.Samples)
	var mean [3]float64
	for _, s := range rec.Samples {
		mean[0] += float64(s.AccelG[0])
		mean[1] += float64(s.AccelG[1])
		mean[2] += float64(s.AccelG[2])
	}
	if n > 0 {
		inv := 1.0 / float64(n)
		mean[0], mean[1], mean[2] = mean[0]*inv, mean[1]*inv, mean[2]*inv
	}

	var inX, inY, inZ [imudsp.FFTSize]float32
	win := rec.Samples[max(0, n-imudsp.FFTSize):]
	waveX, waveY, waveZ := make([]float32, 0, len(win)), make([]float32, 0, len(win)), make([]float32, 0, len(win))
	gg := make([][2]float32, 0, len(win))
	maxG := float32(0.25)
	for i, s := range win {
		dx := float32(float64(s.AccelG[0]) - mean[0])
		dy := float32(float64(s.AccelG[1]) - mean[1])
		dz := float32(float64(s.AccelG[2]) - mean[2])
		if i < imudsp.FFTSize {
			inX[i], inY[i], inZ[i] = dx, dy, dz
		}
		waveX, waveY, waveZ = append(waveX, dx), append(waveY, dy), append(waveZ, dz)
		gg = append(gg, [2]float32{dx, dy})
		if mag := float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz))); mag > maxG {
			maxG = mag
		}
	}

	var spec, sx, sy, sz [imudsp.FFTBins]float32
	if len(win) > 0 {
		plan := imudsp.NewFFTPlan()
		plan.ComputeMagnitude(&inX, &sx)
		plan.ComputeMagnitude(&inY, &sy)
		plan.ComputeMagnitude(&inZ, &sz)
		for k := range imudsp.FFTBins {
			spec[k] = float32(math.Sqrt(float64(sx[k]*sx[k] + sy[k]*sy[k] + sz[k]*sz[k])))
		}
	}
	metrics := imudsp.ComputeVibMetrics(&spec, sr)
	if len(win) == 0 && rec.ISOGrade != "" {
		metrics.ISOGrade, metrics.PeakFreqHz, metrics.RMSVelMMs = rec.ISOGrade, rec.PeakFreqHz, rec.RMSVelMMs
	}
	return &ReplayAnalysis{
		Record: rec, Spectrum: spec, Metrics: metrics,
		WaveX: waveX, WaveY: waveY, WaveZ: waveZ, GGPoints: gg, MaxG: maxG, SampleRateHz: sr,
	}
}

func estimateReplaySR(samples []imustore.SamplePoint, fallback float32) float32 {
	sr := fallback
	if sr <= 0 {
		sr = imudsp.NominalSampleRateHz
	}
	if n := len(samples); n >= 2 {
		if dt := samples[n-1].TimeS - samples[0].TimeS; dt > 0.05 {
			if est := float32(n-1) / dt; est >= 20 && est <= 250 {
				return est
			}
		}
	}
	return sr
}

func (a *App) drawSavedReplay(c *fb.Canvas) {
	an := a.Saved.ReplayCache
	if an == nil {
		a.Saved.ReplayOpen = false
		return
	}
	m := an.Metrics
	grade := nonEmptyGrade(m.ISOGrade)
	gCol := isoGradeCol(grade)

	// Top header strip (y=19..41).
	c.FillRect(6, 19, 308, 22, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 22, fb.ColCyan)
	c.DrawBadge(9, 21, a.Saved.ReplayView.Label(), fb.ColBg, fb.ColCyan)
	c.DrawText(44, 22, truncate(an.Record.Name, 36), fb.ColFg, 1)
	c.DrawBadge(274, 21, "ISO "+grade, fb.ColBg, gCol)
	c.DrawText(10, 32, fmt.Sprintf("PK:%4.1fHz RMS:%4.2fmm/s N:%d SR:%.0fHz",
		m.PeakFreqHz, m.RMSVelMMs, len(an.Record.Samples), an.SampleRateHz), fb.ColMuted, 1)

	switch a.Saved.ReplayView {
	case ReplayWave:
		drawReplayWave(c, an)
	case ReplayGG:
		drawReplayGG(c, an)
	default:
		drawReplayFFT(c, an)
	}

	a.drawNavBarStyled(
		c,
		[5]string{"VIEW", "CSV", "MD", "", "BACK"},
		[5]uint16{fb.ColCyan, fb.ColEmerald, fb.ColMagenta, 0, 0},
	)
}

func drawReplayFFT(c *fb.Canvas, an *ReplayAnalysis) {
	c.FillRect(6, 44, 308, 96, fb.ColSurface)
	c.DrawRect(6, 44, 308, 96, fb.ColBorder)

	const (
		plotX = 30
		plotY = 48
		plotW = 256
		plotH = 77
	)
	c.FillRect(plotX, plotY, plotW, plotH, fb.ColBg)
	c.DrawRect(plotX, plotY, plotW, plotH, fb.ColBorder)
	c.HLine(plotX+1, plotY+plotH/2, plotW-2, fb.ColSurfaceAlt)

	maxV := float32(0.05)
	peakBin := 1
	var peakVal float32
	for k := 1; k < imudsp.FFTBins; k++ {
		if an.Spectrum[k] > maxV {
			maxV = an.Spectrum[k]
		}
		if an.Spectrum[k] > peakVal {
			peakVal = an.Spectrum[k]
			peakBin = k
		}
	}
	scaleMax := maxV * 1.15
	for k := range imudsp.FFTBins {
		bx := plotX + k*4
		bh := int(math.Round(float64(an.Spectrum[k]/scaleMax) * float64(plotH-4)))
		bh = max(0, min(plotH-3, bh))
		if bh > 0 {
			col := fb.ColCyan
			if k == peakBin && peakVal > 0.01 {
				col = fb.ColAmber
			} else if bh > (plotH*2)/3 {
				col = fb.ColEmerald
			}
			c.FillRect(bx+1, plotY+plotH-1-bh, 3, bh, col)
		}
	}
	nyq := an.SampleRateHz / 2.0
	c.DrawText(8, plotY, fmt.Sprintf("%.2f", scaleMax), fb.ColMuted, 1)
	c.DrawText(8, plotY+plotH-8, "0.0g", fb.ColMuted, 1)
	c.DrawText(plotX, 128, "0Hz", fb.ColMuted, 1)
	c.DrawText(plotX+plotW/2-10, 128, fmt.Sprintf("%.0fHz", nyq/2), fb.ColMuted, 1)
	c.DrawText(plotX+plotW-24, 128, fmt.Sprintf("%.0fHz", nyq), fb.ColMuted, 1)
	c.DrawText(plotX+plotW-46, plotY+3, fmt.Sprintf("Q:%4.1f", an.Metrics.QFactor), fb.ColAmber, 1)
}

func drawReplayWave(c *fb.Canvas, an *ReplayAnalysis) {
	c.FillRect(6, 44, 308, 96, fb.ColSurface)
	c.DrawRect(6, 44, 308, 96, fb.ColBorder)
	waves := [3]struct {
		lbl  string
		vals []float32
		col  uint16
	}{
		{"X", an.WaveX, fb.ColCyan},
		{"Y", an.WaveY, fb.ColEmerald},
		{"Z", an.WaveZ, fb.ColAmber},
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
		y := 48 + i*30
		c.DrawText(10, y+9, w.lbl, w.col, 1)
		c.FillRect(22, y, 286, 26, fb.ColBg)
		c.DrawRect(22, y, 286, 26, fb.ColBorder)
		c.HLine(23, y+13, 284, fb.ColSurfaceAlt)
		if len(w.vals) > 0 {
			c.DrawSparkline(24, y+2, 282, 22, w.vals, -maxAbs, maxAbs, w.col)
		}
	}
}

func drawReplayGG(c *fb.Canvas, an *ReplayAnalysis) {
	c.FillRect(6, 44, 144, 96, fb.ColSurface)
	c.DrawRect(6, 44, 144, 96, fb.ColBorder)
	cx, cy, r := 78, 92, 40
	c.FillCircle(cx, cy, r, fb.ColBg)
	c.DrawCircle(cx, cy, r, fb.ColCyan)
	c.DrawCircle(cx, cy, r/2, fb.ColBorder)
	c.HLine(cx-r+2, cy, 2*r-4, fb.ColBorder)
	c.VLine(cx, cy-r+2, 2*r-4, fb.ColBorder)

	scale := max(float32(0.5), an.MaxG*1.1)
	for _, pt := range an.GGPoints {
		px := cx + int(max(-float32(r-2), min(float32(r-2), (pt[0]/scale)*float32(r-2))))
		py := cy - int(max(-float32(r-2), min(float32(r-2), (pt[1]/scale)*float32(r-2))))
		c.FillRect(px, py, 2, 2, fb.ColAmber)
	}

	c.FillRect(154, 44, 160, 96, fb.ColSurface)
	c.DrawRect(154, 44, 160, 96, fb.ColBorder)
	c.DrawText(160, 50, "REPLAY SUMMARY", fb.ColCyan, 1)
	c.DrawText(160, 64, fmt.Sprintf("PEAK G: %.2fg", an.MaxG), fb.ColAmber, 1)
	c.DrawText(160, 78, fmt.Sprintf("CLASS : %s", vibClassShort(an.Record.VibClass)), fb.ColMagenta, 1)
	c.DrawText(160, 92, fmt.Sprintf("MAG   : %.1f uT", an.Record.MagNormUT), fb.ColFg, 1)
	c.DrawText(160, 106, truncate("SCENE: "+an.Record.Scene, 24), fb.ColMuted, 1)
	c.DrawText(160, 120, truncate(asciiClean(an.Record.Notes), 24), fb.ColMuted, 1)
}
