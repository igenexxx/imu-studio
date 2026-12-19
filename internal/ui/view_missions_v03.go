package ui

import (
	"context"
	"fmt"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/input"
)

func readyGuideV03(kind MissionKind) missionReadyGuide {
	if kind == MissionTapXRay {
		return missionReadyGuide{
			PlaceLine:  "Hold flat against wall/tank, tap once with knuckle",
			ActionLine: "IMUTapNet-1D + BMM150 stud fusion scores cavity.",
			Duration:   "Acoustic tap trigger",
		}
	}
	return missionReadyGuide{
		PlaceLine:  "Press 4 CAST, draw Circle/Z/Figure-8 in air",
		ActionLine: "Press 4 STOP to classify & fire GESTURE_MATCH.",
		Duration:   "Live 3D air-stroke",
	}
}

func (a *App) tickMissionV03(snap missionSnap) bool {
	switch snap.Active {
	case MissionTapXRay:
		if a.snap.Tap.HasTap {
			a.setMissionStage(StageDone)
		}
		return true
	case MissionMagicWand:
		if !a.snap.Gesture.Recording && a.snap.Gesture.HasGesture {
			a.setMissionStage(StageDone)
		}
		return true
	default:
		return false
	}
}

func (a *App) handleMissionV03RunningKey(snap missionSnap, k input.KeyAction) bool {
	switch snap.Active {
	case MissionTapXRay:
		if k == input.KeySoft5 {
			a.setMissionStage(StageMenu)
			a.SetTab(TabTapInspect)
		}
		return true
	case MissionMagicWand:
		if k == input.KeySoft4 || k == input.KeyEnter || k == input.KeySpace || k == input.KeySoft5 {
			a.finishMagicWandMission()
		}
		return true
	default:
		return false
	}
}

func (a *App) finishMagicWandMission() {
	if a.engine == nil {
		a.setMissionError("IMU engine unavailable")
		return
	}
	_ = a.engine.FinishGestureCapture()
	a.snap = a.engine.Snapshot()
	a.setMissionStage(StageDone)
}

func (a *App) drawMissionRunningV03(c *fb.Canvas, snap missionSnap) {
	if snap.Active == MissionTapXRay {
		a.drawMissionTapXRayRunning(c)
		return
	}
	a.drawMissionMagicWandRunning(c)
}

func (a *App) drawMissionTapXRayRunning(c *fb.Canvas) {
	tap := a.snap.Tap
	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)

	stateLbl, stateCol := "WAITING FOR TAP (>0.32g)", fb.ColAmber
	if tap.Capturing {
		stateLbl, stateCol = "CAPTURING IMPULSE...", fb.ColCyan
	}
	c.DrawBadge(160-(len(stateLbl)*6+3)/2, 46, stateLbl, fb.ColBg, stateCol)
	c.DrawTextCentered(160, 66, "Hold flat against wall/tank & tap once!", fb.ColFg, 1)

	studLbl, studCol := "BMM150: CLEAR", fb.ColEmerald
	if tap.StudDetected {
		studLbl = fmt.Sprintf("BMM150: STUD / METAL (+%.0fuT)", tap.MagDeltaUT)
		studCol = fb.ColAmber
	}
	c.DrawTextCentered(160, 86, studLbl, studCol, 1)
	c.DrawTextCentered(160, 110, "Auto-advances on tap | 5 NOW opens Tap Lab", fb.ColMuted, 1)

	a.drawNavBarStyled(c, [5]string{"", "NOW", "", "", "BACK"}, [5]uint16{0, fb.ColAmber, 0, 0, 0})
}

func (a *App) drawMissionMagicWandRunning(c *fb.Canvas) {
	g := a.snap.Gesture
	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColRed)

	c.DrawBadge(122, 46, "[CASTING...]", fb.ColBg, fb.ColRed)
	c.DrawTextCentered(160, 65, "Draw Circle, Z-Slash, or Figure-8 in air", fb.ColFg, 1)

	pct := min(100, (g.RawSamples*100)/max(1, imudsp.GestureMaxRaw))
	c.FillRect(26, 82, 268, 12, fb.ColBg)
	c.DrawRect(26, 82, 268, 12, fb.ColMagenta)
	if w := (264 * pct) / 100; w > 0 {
		c.FillRect(28, 84, w, 8, fb.ColMagenta)
	}
	c.DrawTextCentered(160, 100, fmt.Sprintf("STROKE SAMPLES: %d / %d", g.RawSamples, imudsp.GestureMaxRaw), fb.ColCyan, 1)
	c.DrawTextCentered(160, 116, "Press 4 STOP when finished", fb.ColMuted, 1)

	a.drawNavBarStyled(c, [5]string{"STOP", "", "", "", "BACK"}, [5]uint16{fb.ColRed, 0, 0, 0, 0})
}

func (a *App) drawMissionTapXRayDone(c *fb.Canvas) {
	tap := a.snap.Tap
	hollowPct := max(float32(0), min(float32(100), tap.ML.Hollowness*100))
	hCol := hollownessCol(hollowPct)
	studPill, studCol := "CLEAR", fb.ColEmerald
	if tap.StudDetected {
		studPill, studCol = "STUD / METAL", fb.ColAmber
		if tap.MagDeltaUT >= 30 {
			studCol = fb.ColRed
		}
	}

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, hCol)
	c.DrawText(10, 23, "STEP 3/3: WALL / TANK TAP X-RAY", hCol, 1)
	c.DrawBadge(312-(len(studPill)*6+3), 21, studPill, fb.ColBg, studCol)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	mat := tapMaterialLabel(tap.ML.Label)
	c.DrawText(14, 44, fmt.Sprintf("%s (%.0f%%)", truncate(mat, 18), tap.ML.Confidence*100), hCol, 1)
	c.DrawText(14, 58, fmt.Sprintf("HOLLOWNESS: %3.0f%%", hollowPct), hCol, 1)
	drawHollownessBar(c, 124, 58, 180, 9, hollowPct)

	c.DrawText(14, 75, fmt.Sprintf("DECAY: %.0fms   DRUM: %.1fHz   PEAK: %.2fg", tap.Metrics.DecayMs, tap.Metrics.DrumHz, tap.Metrics.PeakG), fb.ColFg, 1)
	c.DrawText(14, 89, fmt.Sprintf("BMM150 dB: +%.1fuT (%s)", tap.MagDeltaUT, studPill), studCol, 1)
	c.HLine(12, 102, 296, fb.ColBorder)
	c.DrawText(14, 110, "Press 4 LAB for ring-down waveform & 16D enroll", fb.ColCyan, 1)

	a.drawNavBarStyled(c, [5]string{"LAB", "AGAIN", "", "", "BACK"}, [5]uint16{fb.ColAmber, fb.ColCyan, 0, 0, 0})
}

func (a *App) drawMissionMagicWandDone(c *fb.Canvas) {
	g := a.snap.Gesture
	cmd := gestureCommandLabel(g.ML.Label)
	if !g.HasGesture {
		cmd = "NO STROKE"
	}
	col := fb.ColMagenta
	if !g.HasGesture {
		col = fb.ColAmber
	}

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, col)
	c.DrawText(10, 23, "STEP 3/3: 3D AIR MAGIC WAND", col, 1)
	c.DrawBadge(229, 21, "GESTURE_MATCH", fb.ColBg, fb.ColEmerald)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	c.DrawTextCentered(160, 46, truncate(cmd, 18), col, 2)
	c.DrawTextCentered(160, 68, fmt.Sprintf("CONFIDENCE: %.0f%%   CASTS: %d", g.ML.Confidence*100, g.CastCount), fb.ColCyan, 1)
	bridgeLine := "radio-bridge: EVENT GESTURE_MATCH fired"
	if !g.HasGesture {
		bridgeLine = "Stroke too short (<10 ticks) - try 5 CAST"
	}
	c.DrawTextCentered(160, 86, bridgeLine, fb.ColEmerald, 1)
	c.HLine(12, 101, 296, fb.ColBorder)
	c.DrawTextCentered(160, 110, "Press 4 WAND for 3D ribbon & custom spells", fb.ColMuted, 1)

	a.drawNavBarStyled(c, [5]string{"WAND", "CAST", "", "", "BACK"}, [5]uint16{fb.ColMagenta, fb.ColEmerald, 0, 0, 0})
}

func (a *App) handleMissionTapXRayKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.setMissionStage(StageMenu)
		a.SetTab(TabTapInspect)
	case input.KeySoft5:
		a.startMission(ctx, MissionTapXRay)
	}
}

func (a *App) handleMissionMagicWandKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		a.setMissionStage(StageMenu)
		a.SetTab(TabGesture)
	case input.KeySoft5:
		a.startMission(ctx, MissionMagicWand)
	}
}
