package ui

import (
	"fmt"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleBioSenseKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyTab, input.KeyRight:
		a.Bio.View = (a.Bio.View + 1) % 3
	case input.KeyLeft:
		a.Bio.View = (a.Bio.View + 2) % 3
	case input.KeySoft5, input.KeyDel:
		if a.engine != nil {
			if a.Bio.View == BioViewKeystroke {
				a.engine.ResetKeystroke()
				a.showToast("Keystroke cadence reset", fb.ColMuted)
			} else {
				a.engine.ResetBio()
				a.showToast("Bio BCG & tremor reset", fb.ColMuted)
			}
			a.RefreshSnapshot()
		}
	case input.KeySoft6:
		a.SetTab(TabSeismo)
	case input.KeySoft7:
		a.saveSnapshotToast("bio_sense", "Non-medical BCG/tremor/keystroke demo")
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawBioSense(c *fb.Canvas) {
	// Top non-medical disclaimer / sub-view pill bar (y = 19..33).
	c.FillRect(6, 19, 308, 14, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 14, fb.ColAmber)
	if a.Bio.View == BioViewKeystroke {
		c.DrawText(10, 22, "SIDE-CHANNEL DEMO - DESK IMU VIBRATION", fb.ColMagenta, 1)
	} else {
		c.DrawText(10, 22, "WELLNESS/PHYSICS DEMO - NOT MEDICAL", fb.ColAmber, 1)
	}
	modeTag := fmt.Sprintf("%d/3 %s", int(a.Bio.View)+1, a.Bio.View.Label())
	c.DrawBadge(312-(len(modeTag)*6+3), 20, modeTag, fb.ColBg, fb.ColCyan)

	switch a.Bio.View {
	case BioViewTremor:
		a.drawBioTremorSubView(c)
	case BioViewKeystroke:
		a.drawBioKeystrokeSubView(c)
	default:
		a.drawBioBCGSubView(c)
	}

	a.drawNavBarStyled(
		c,
		[5]string{"MODE", "RST", "SEIS", "SAVE", "HOME"},
		[5]uint16{fb.ColCyan, fb.ColAmber, fb.ColRed, fb.ColEmerald, 0},
	)
}

func (a *App) drawBioBCGSubView(c *fb.Canvas) {
	bio := a.snap.Bio
	m := bio.Metrics

	// Left: Dual 64-pt waveforms (BCG Cardiac Recoil + Chest Breath Wave).
	drawBioWavePanel(c, 6, 36, 190, 50, "BCG CARDIAC RECOIL", bio.BCGWave[:], 4.0, fb.ColCyan, bio.Ready)
	drawBioWavePanel(c, 6, 89, 190, 50, "CHEST BREATH WAVE", bio.BreathWave[:], 0.4, fb.ColEmerald, bio.Ready)

	// Right KPI Cards (x = 200..314).
	artifact := bioIsMotionArtifact(m.MotionValid, bio.ML.ClassIdx, bio.ML.Label)
	hrTxt, hrCol := "-- BPM", fb.ColMuted
	if bio.Ready && !artifact && m.HeartRateBPM > 0 {
		hrTxt, hrCol = fmt.Sprintf("%.0f BPM", m.HeartRateBPM), fb.ColCyan
	}
	c.FillRect(200, 36, 114, 33, fb.ColSurface)
	c.DrawRect(200, 36, 114, 33, hrCol)
	c.DrawText(205, 39, "BCG PULSE", fb.ColMuted, 1)
	c.DrawText(205, 50, hrTxt, hrCol, 2)

	qualPct := max(float32(0), min(float32(100), bio.ML.Quality*100))
	qCol := fb.ColEmerald
	if artifact || qualPct < 45 {
		qCol = fb.ColAmber
	}
	brTxt := "-- BR/m"
	if bio.Ready && !artifact && m.BreathRPM > 0 {
		brTxt = fmt.Sprintf("%.0f BR/m", m.BreathRPM)
	}
	c.FillRect(200, 72, 114, 34, fb.ColSurface)
	c.DrawRect(200, 72, 114, 34, fb.ColBorder)
	c.DrawText(205, 75, "BR:   "+brTxt, fb.ColEmerald, 1)
	c.DrawText(205, 86, fmt.Sprintf("QUAL: %3.0f%%", qualPct), qCol, 1)
	c.FillRect(205, 97, 104, 5, fb.ColBg)
	if w := int(104 * qualPct / 100.0); w > 0 {
		c.FillRect(205, 97, w, 5, qCol)
	}

	stateLbl, stateCol := bioStatePill(bio.Ready, artifact, bio.ML.Label)
	c.FillRect(200, 109, 114, 30, fb.ColSurface)
	c.DrawRect(200, 109, 114, 30, stateCol)
	c.DrawText(205, 112, "IMUBioNet-1D", fb.ColMuted, 1)
	c.DrawBadge(205, 123, stateLbl, fb.ColBg, stateCol)
}

func drawBioWavePanel(c *fb.Canvas, x, y, w, h int, title string, wave []float32, minSpan float32, col uint16, ready bool) {
	c.FillRect(x, y, w, h, fb.ColSurface)
	c.DrawRect(x, y, w, h, fb.ColBorder)
	c.DrawText(x+4, y+3, title, col, 1)
	px, py, pw, ph := x+4, y+13, w-8, h-16
	c.FillRect(px, py, pw, ph, fb.ColBg)
	c.DrawRect(px, py, pw, ph, fb.ColBorder)
	c.HLine(px+1, py+ph/2, pw-2, fb.ColSurfaceAlt)

	peak := minSpan
	for _, v := range wave {
		peak = max(peak, absF32(v))
	}
	c.DrawSparkline(px+2, py+2, pw-4, ph-4, wave, -peak, peak, col)
	if !ready {
		c.DrawTextCentered(px+pw/2, py+ph/2-3, "Settling 3.2s...", fb.ColMuted, 1)
	}
}

func (a *App) drawBioTremorSubView(c *fb.Canvas) {
	bio := a.snap.Bio
	m := bio.Metrics
	grade := nonEmptyGrade(m.SteadinessGrade)
	gCol := isoGradeCol(grade)
	artifact := bioIsMotionArtifact(m.MotionValid, bio.ML.ClassIdx, bio.ML.Label)

	// Left: Steadiness Grade A-F badge + Score 0..100.
	c.FillRect(6, 36, 92, 103, fb.ColSurface)
	c.DrawRect(6, 36, 92, 103, gCol)
	c.DrawTextCentered(52, 42, "STEADINESS", fb.ColMuted, 1)
	c.DrawTextCentered(52, 56, grade, gCol, 4)
	c.DrawTextCentered(52, 96, fmt.Sprintf("SCORE %d/100", m.SteadinessScore), fb.ColFg, 1)
	c.DrawTextCentered(52, 118, "4-12Hz BAND", fb.ColMuted, 1)

	// Right: Tremor RMS, Dominant Hz, Horizontal Gauge & IMUBioNet-1D Verdict.
	c.FillRect(102, 36, 212, 103, fb.ColSurface)
	c.DrawRect(102, 36, 212, 103, fb.ColBorder)
	c.DrawText(108, 42, fmt.Sprintf("TREMOR RMS: %5.1f mg", m.TremorRMSMg), fb.ColCyan, 1)
	c.DrawText(108, 54, fmt.Sprintf("DOMINANT:   %5.1f Hz", m.TremorPeakHz), fb.ColFg, 1)

	tremPct := max(float32(0), min(float32(100), m.TremorRMSMg))
	drawHollownessBar(c, 108, 67, 198, 11, tremPct)
	c.DrawText(108, 80, "0mg", fb.ColMuted, 1)
	c.DrawText(195, 80, "50mg", fb.ColMuted, 1)
	c.DrawText(278, 80, "100mg", fb.ColMuted, 1)

	c.HLine(108, 92, 198, fb.ColBorder)
	c.DrawText(108, 97, "IMUBioNet-1D VERDICT:", fb.ColMuted, 1)
	vText, vCol := tremorVerdict(artifact, m.TremorRMSMg, m.SteadinessScore, bio.ML.Label)
	c.DrawBadge(108, 110, truncate(vText, 30), fb.ColBg, vCol)
	c.DrawText(108, 126, "Rest flat in open palm 4s (non-medical)", fb.ColMuted, 1)
}

func (a *App) drawBioKeystrokeSubView(c *fb.Canvas) {
	ks := a.snap.Bio.Keystroke

	// Header banner with burst indicator.
	c.FillRect(6, 36, 308, 18, fb.ColSurface)
	c.DrawRect(6, 36, 308, 18, fb.ColMagenta)
	c.DrawText(10, 41, "DESK KEYSTROKE SIDE-CHANNEL LAB", fb.ColMagenta, 1)
	bLbl, bCol := "IDLE", fb.ColMuted
	if ks.BurstActive {
		bLbl, bCol = "BURST!", fb.ColAmber
	}
	c.DrawBadge(312-(len(bLbl)*6+3), 39, bLbl, fb.ColBg, bCol)

	// 2x2 KPI Grid (y = 58..117).
	drawKeyTile(c, 6, 58, 151, 27, "KEYS", fmt.Sprintf("%d", ks.KeyCount), fb.ColCyan)
	drawKeyTile(c, 163, 58, 151, 27, "EST WPM", fmt.Sprintf("%.0f", ks.EstWPM), fb.ColEmerald)
	drawKeyTile(c, 6, 89, 151, 27, "ENTROPY", fmt.Sprintf("%.2fb", ks.EntropyBits), fb.ColAmber)
	drawKeyTile(c, 163, 89, 151, 27, "MEAN GAP", fmt.Sprintf("%.0fms", ks.MeanGapMs), fb.ColFg)

	// Bottom explanation strip.
	c.FillRect(6, 120, 308, 19, fb.ColSurface)
	c.DrawRect(6, 120, 308, 19, fb.ColBorder)
	c.DrawText(10, 126, "MEMS IMU desk-vibration timing demo", fb.ColFg, 1)
}

func drawKeyTile(c *fb.Canvas, x, y, w, h int, label, val string, col uint16) {
	c.FillRect(x, y, w, h, fb.ColSurface)
	c.DrawRect(x, y, w, h, fb.ColBorder)
	c.DrawText(x+6, y+9, label, fb.ColMuted, 1)
	valX := max(x+62, x+w-len(val)*12-6)
	c.DrawText(valX, y+6, val, col, 2)
}

func bioIsMotionArtifact(motionValid bool, classIdx int, label string) bool {
	if !motionValid || classIdx == 5 {
		return true
	}
	low := strings.ToLower(label)
	return strings.Contains(low, "motion") || strings.Contains(low, "artifact")
}

func bioStatePill(ready, artifact bool, label string) (string, uint16) {
	if !ready {
		return "SETTLING...", fb.ColMuted
	}
	if artifact {
		return "MOTION ARTIFACT", fb.ColAmber
	}
	switch label {
	case "Resting_Calm_BCG", "Resting_Pulse":
		return "RESTING CALM", fb.ColEmerald
	case "Elevated_HR_Cardio", "Heart_Elevated":
		return "ELEVATED HR", fb.ColAmber
	case "Deep_Slow_Breathing", "Deep_Breath":
		return "DEEP BREATH", fb.ColCyan
	case "Steady_Precision_Hand":
		return "STEADY HAND", fb.ColEmerald
	case "Caffeine_Fatigue_Tremor":
		return "HAND TREMOR", fb.ColAmber
	default:
		if label == "" {
			return "MONITORING", fb.ColCyan
		}
		return truncate(strings.ToUpper(strings.ReplaceAll(label, "_", " ")), 15), fb.ColCyan
	}
}

func tremorVerdict(artifact bool, rmsMg float32, score int, mlLabel string) (string, uint16) {
	if artifact {
		return "MOTION ARTIFACT", fb.ColAmber
	}
	if strings.Contains(mlLabel, "Tremor") || rmsMg > 22.0 || score < 70 {
		col := fb.ColAmber
		if rmsMg > 50.0 {
			col = fb.ColRed
		}
		return "Caffeine/Fatigue Tremor", col
	}
	return "Steady Precision Hand", fb.ColEmerald
}
