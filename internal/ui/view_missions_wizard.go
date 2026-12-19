package ui

import (
	"context"
	"fmt"
	"math"
	"math/bits"
	"time"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

var machineNamePresets = []string{"K1C_CoreXY", "Server_Fan", "Washer", "Car_Idle"}

type missionReadyGuide struct {
	PlaceLine  string
	ActionLine string
	Duration   string
}

func readyGuideFor(kind MissionKind) missionReadyGuide {
	switch kind {
	case MissionBubbleLevel:
		return missionReadyGuide{
			PlaceLine:  "Place CardputerZero flat on target surface.",
			ActionLine: "Hold steady 1.5s to zero roll & pitch tare.",
			Duration:   "1.5s settle",
		}
	case MissionMagnetFinder:
		return missionReadyGuide{
			PlaceLine:  "Hold device away from steel, desks & wires.",
			ActionLine: "2.0s quiet baseline locks room Earth field.",
			Duration:   "2.0s room tare",
		}
	case MissionMachineCheck:
		return missionReadyGuide{
			PlaceLine:  "Press chassis firmly on running machine.",
			ActionLine: "3.0s multi-FFT measures ISO grade & faults.",
			Duration:   "3.0s capture",
		}
	case MissionTamperGuard:
		return missionReadyGuide{
			PlaceLine:  "Set device on guarded desk, bag, or door.",
			ActionLine: "Hands off! 4.0s countdown arms stealth guard.",
			Duration:   "4.0s countdown",
		}
	case MissionCompassCal:
		return missionReadyGuide{
			PlaceLine:  "Stand clear of magnets & metal furniture.",
			ActionLine: "Rotate slowly in Figure-8 across all 8 octants.",
			Duration:   "Interactive 8-octant fit",
		}
	case MissionTapXRay, MissionMagicWand:
		return readyGuideV03(kind)
	default:
		return missionReadyGuide{
			PlaceLine:  "Hold firmly against healthy running machine.",
			ActionLine: "3.0s FFT + QWERTY name saves 16D baseline.",
			Duration:   "3.0s + name",
		}
	}
}

func (a *App) drawMissionReady(c *fb.Canvas, snap missionSnap) {
	it := imuMissionItems[int(snap.Active)%len(imuMissionItems)]
	g := readyGuideFor(snap.Active)

	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, it.Col)
	c.DrawText(10, 23, "STEP 1/3: "+truncate(it.Title, 36), it.Col, 1)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)
	c.DrawBadge(14, 46, "PREPARE", fb.ColBg, it.Col)
	c.DrawText(74, 48, g.Duration, fb.ColMuted, 1)

	c.DrawText(14, 68, truncate(g.PlaceLine, 48), fb.ColFg, 1)
	c.DrawText(14, 84, truncate(g.ActionLine, 48), fb.ColCyan, 1)
	c.HLine(14, 102, 292, fb.ColBorder)
	c.DrawTextCentered(160, 112, "Press Enter or 4 START when positioned", fb.ColEmerald, 1)

	startLbl := "START"
	if snap.Active == MissionMagicWand {
		startLbl = "CAST"
	}
	a.drawNavBarStyled(c, [5]string{startLbl, "", "", "", "BACK"}, [5]uint16{fb.ColEmerald, 0, 0, 0, 0})
}

func (a *App) drawMissionRunning(c *fb.Canvas, snap missionSnap) {
	it := imuMissionItems[int(snap.Active)%len(imuMissionItems)]
	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, fb.ColAmber)
	c.DrawText(10, 23, "STEP 2/3: "+truncate(it.Title, 36), fb.ColAmber, 1)

	if snap.Active == MissionCompassCal {
		a.drawCompassCalWheel(c)
		return
	}
	if snap.Active == MissionTapXRay || snap.Active == MissionMagicWand {
		a.drawMissionRunningV03(c, snap)
		return
	}

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)

	dur := missionRunDuration(snap.Active)
	elapsed := time.Since(snap.StartedAt)
	remSec := max(0.0, (dur - elapsed).Seconds())
	pct := 100
	if dur > 0 {
		pct = max(0, min(100, int((elapsed*100)/dur)))
	}

	prompt, barCol := runningPrompt(snap.Active, remSec, pct)
	c.DrawTextCentered(160, 54, truncate(prompt, 48), fb.ColFg, 1)
	c.DrawTextCentered(160, 68, fmt.Sprintf("Progress: %d%%  (%.1fs left)", pct, remSec), barCol, 1)

	c.FillRect(26, 84, 268, 14, fb.ColBg)
	c.DrawRect(26, 84, 268, 14, barCol)
	if w := (264 * pct) / 100; w > 0 {
		c.FillRect(28, 86, w, 10, barCol)
	}
	c.DrawTextCentered(160, 110, "Sampling 9-DoF IMU... Press 5 NOW to skip", fb.ColMuted, 1)
	a.drawNavBarStyled(c, [5]string{"", "NOW", "", "", "BACK"}, [5]uint16{0, fb.ColAmber, 0, 0, 0})
}

func runningPrompt(kind MissionKind, remSec float64, pct int) (string, uint16) {
	switch kind {
	case MissionTamperGuard:
		return fmt.Sprintf("Hands off! Arming in %.1fs...", remSec), fb.ColRed
	case MissionMachineCheck:
		return fmt.Sprintf("Hold steady on machine... %d%%", pct), fb.ColCyan
	case MissionLearnMachine:
		return fmt.Sprintf("Capturing healthy baseline... %d%%", pct), fb.ColMagenta
	case MissionMagnetFinder:
		return fmt.Sprintf("Hold away from metal... %.1fs", remSec), fb.ColAmber
	default:
		return fmt.Sprintf("Hold flat and still... %.1fs", remSec), fb.ColEmerald
	}
}

func (a *App) drawCompassCalWheel(c *fb.Canvas) {
	mag := a.snap.Magnetic
	mask := mag.OctantsMask
	pct := mag.CalQualityPct
	lit := bits.OnesCount8(mask)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)

	// Left: Live 8-wedge 3D octant coverage wheel (cx=74, cy=84, r=36).
	const (
		cx, cy = 74, 84
		rOut   = 36
		rIn    = 11
	)
	missCol := fb.RGB565(0x3a, 0x26, 0x0a)
	rOut2, rIn2 := rOut*rOut, rIn*rIn
	for dy := -rOut; dy <= rOut; dy++ {
		for dx := -rOut; dx <= rOut; dx++ {
			d2 := dx*dx + dy*dy
			if d2 > rOut2 || d2 < rIn2 {
				continue
			}
			ang := math.Atan2(float64(dy), float64(dx))
			if ang < 0 {
				ang += 2.0 * math.Pi
			}
			wedge := int(ang/(math.Pi/4.0)) % 8
			col := missCol
			if (mask & (1 << uint(wedge))) != 0 {
				col = fb.ColEmerald
			}
			c.SetPixel(cx+dx, cy+dy, col)
		}
	}
	for i := range 8 {
		ang := float64(i) * math.Pi / 4.0
		x0 := cx + int(math.Round(float64(rIn)*math.Cos(ang)))
		y0 := cy + int(math.Round(float64(rIn)*math.Sin(ang)))
		x1 := cx + int(math.Round(float64(rOut)*math.Cos(ang)))
		y1 := cy + int(math.Round(float64(rOut)*math.Sin(ang)))
		c.DrawLine(x0, y0, x1, y1, fb.ColBg)
	}
	c.DrawCircle(cx, cy, rOut, fb.ColCyan)
	c.FillCircle(cx, cy, rIn-1, fb.ColBg)
	c.DrawCircle(cx, cy, rIn, fb.ColBorder)
	c.DrawTextCentered(cx, cy-3, fmt.Sprintf("%d/8", lit), fb.ColCyan, 1)
	c.DrawTextCentered(cx, 124, "8-OCTANT MAP", fb.ColMuted, 1)

	// Right: Quality bar & live Figure-8 instructions (x=124..308).
	c.DrawText(124, 44, "3D FIGURE-8 COVERAGE", fb.ColCyan, 1)
	qCol := fb.ColAmber
	if pct >= 60 {
		qCol = fb.ColEmerald
	}
	c.DrawText(124, 57, fmt.Sprintf("QUALITY: %d%%   (%d/8 OCT)", pct, lit), qCol, 1)

	c.FillRect(124, 70, 180, 12, fb.ColBg)
	c.DrawRect(124, 70, 180, 12, qCol)
	if w := (176 * min(100, max(0, pct))) / 100; w > 0 {
		c.FillRect(126, 72, w, 8, qCol)
	}
	c.DrawText(124, 88, "Rotate in Figure-8 until", fb.ColFg, 1)
	c.DrawText(124, 100, "all 8 wedges light green", fb.ColEmerald, 1)
	c.DrawText(124, 118, "Press 4 DONE / Enter to save", fb.ColMuted, 1)

	a.drawNavBarStyled(c, [5]string{"DONE", "", "", "", "BACK"}, [5]uint16{fb.ColEmerald, 0, 0, 0, 0})
}

func (a *App) drawMissionNaming(c *fb.Canvas, snap missionSnap) {
	c.FillRect(6, 19, 308, 15, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 15, fb.ColMagenta)
	c.DrawText(10, 23, "STEP 2/3: NAME MACHINE BASELINE", fb.ColMagenta, 1)

	c.FillRect(6, 38, 308, 99, fb.ColSurface)
	c.DrawRect(6, 38, 308, 99, fb.ColBorder)

	// Text entry box.
	c.FillRect(14, 45, 292, 20, fb.ColBg)
	c.DrawRect(14, 45, 292, 20, fb.ColCyan)
	c.DrawText(20, 51, truncate(snap.NameBuf, 28)+"_", fb.ColCyan, 1)

	// Preset chips row (y=71).
	px := 14
	for i, preset := range machineNamePresets {
		w := len(preset)*6 + 8
		if px+w > 308 {
			break
		}
		bg, bdr, fg := fb.ColSurfaceAlt, fb.ColBorder, fb.ColMuted
		if i == snap.PresetIdx%len(machineNamePresets) {
			bg, bdr, fg = fb.ColNavActive, fb.ColEmerald, fb.ColEmerald
		}
		c.FillRect(px, 71, w, 14, bg)
		c.DrawRect(px, 71, w, 14, bdr)
		c.DrawText(px+4, 74, preset, fg, 1)
		px += w + 4
	}

	m := a.snap.Vibration.Metrics
	if snap.HasSampledVib {
		m = snap.SampledMetrics
	}
	c.DrawText(14, 94, fmt.Sprintf("CAPTURED: %.1fHz | %.2fmm/s | ISO %s", m.PeakFreqHz, m.RMSVelMMs, nonEmptyGrade(m.ISOGrade)), fb.ColFg, 1)
	c.DrawText(14, 114, "Type QWERTY name | Z/C preset | Enter SAVE", fb.ColMuted, 1)

	a.drawNavBarStyled(c, [5]string{"SAVE", "PRST", "CLR", "", "BACK"}, [5]uint16{fb.ColEmerald, fb.ColCyan, fb.ColAmber, 0, 0})
}

func (a *App) handleMissionNamingEvent(ctx context.Context, ev input.KeyEvent) {
	switch ev.TextNav {
	case input.KeyBack:
		a.setMissionStage(StageMenu)
		return
	case input.KeyEnter:
		a.saveNamedMachine()
		return
	case input.KeyDel:
		a.popMachineNameRune()
		return
	case input.KeyLeft:
		a.cycleMachinePreset(-1)
		return
	case input.KeyRight, input.KeyTab:
		a.cycleMachinePreset(1)
		return
	}
	if ev.Rune != 0 {
		a.appendMachineNameRune(ev.Rune)
		return
	}
	if ev.Action != input.KeyNone {
		a.handleMissionNamingKey(ctx, ev.Action)
	}
}

func (a *App) handleMissionNamingKey(_ context.Context, k input.KeyAction) {
	switch k {
	case input.KeyEnter, input.KeySoft4:
		a.saveNamedMachine()
	case input.KeyLeft:
		a.cycleMachinePreset(-1)
	case input.KeyRight, input.KeyTab, input.KeySoft5:
		a.cycleMachinePreset(1)
	case input.KeyDel:
		a.popMachineNameRune()
	case input.KeySoft6:
		a.Missions.mu.Lock()
		a.Missions.NameBuf = ""
		a.Missions.mu.Unlock()
	case input.KeySoft8, input.KeyBack:
		a.setMissionStage(StageMenu)
	}
}

func (a *App) appendMachineNameRune(r rune) {
	if r == ' ' {
		r = '_'
	}
	valid := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
	if !valid {
		return
	}
	a.Missions.mu.Lock()
	if len(a.Missions.NameBuf) < 20 {
		a.Missions.NameBuf += string(r)
	}
	a.Missions.mu.Unlock()
}

func (a *App) popMachineNameRune() {
	a.Missions.mu.Lock()
	if n := len(a.Missions.NameBuf); n > 0 {
		a.Missions.NameBuf = a.Missions.NameBuf[:n-1]
	}
	a.Missions.mu.Unlock()
}

func (a *App) cycleMachinePreset(dir int) {
	n := len(machineNamePresets)
	a.Missions.mu.Lock()
	a.Missions.PresetIdx = (a.Missions.PresetIdx + n + dir) % n
	a.Missions.NameBuf = machineNamePresets[a.Missions.PresetIdx]
	a.Missions.mu.Unlock()
}
