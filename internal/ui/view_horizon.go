package ui

import (
	"fmt"
	"math"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleHorizonKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			_ = a.engine.TareAttitude()
			a.RefreshSnapshot()
			a.showToast("Attitude tared (0.0 deg)", fb.ColEmerald)
		}
	case input.KeySoft5:
		a.cycleMountPreset()
	case input.KeySoft6, input.KeyTab, input.KeyRight:
		a.Horizon.View = (a.Horizon.View + 1) % 4
	case input.KeyLeft:
		a.Horizon.View = (a.Horizon.View + 3) % 4
	case input.KeySoft7:
		a.SetTab(TabCompass)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawHorizon(c *fb.Canvas) {
	switch a.Horizon.View {
	case HorizonBubble:
		a.drawHorizonBubble(c)
	case HorizonTiltBars:
		a.drawHorizonTiltBars(c)
	case HorizonCube:
		a.drawHorizonCube(c)
	default:
		a.drawHorizonArtificial(c)
	}
	a.drawNavBarStyled(
		c,
		[5]string{"TARE", "MNT", a.Horizon.View.Label(), "COMP", "HOME"},
		[5]uint16{fb.ColEmerald, 0, fb.ColCyan, fb.ColEmerald, 0},
	)
}

func (a *App) drawHorizonArtificial(c *fb.Canvas) {
	att := a.snap.Attitude
	e := att.Euler
	cx, cy, r := 76, 80, 50

	skyCol := fb.RGB565(0x0c, 0x24, 0x3b)
	gndCol := fb.RGB565(0x2b, 0x1b, 0x10)
	rollRad := float64(e.RollDeg) * math.Pi / 180.0
	sinR, cosR := math.Sin(rollRad), math.Cos(rollRad)
	pitchPx := max(-34.0, min(34.0, float64(e.PitchDeg)*1.2))

	r2 := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy > r2 {
				continue
			}
			// Project (dx, dy) onto rotated vertical axis relative to horizon offset.
			rotY := float64(dx)*sinR + float64(dy)*cosR - pitchPx
			col := skyCol
			if rotY >= 0 {
				col = gndCol
			}
			c.SetPixel(cx+dx, cy+dy, col)
		}
	}

	// Crisp horizon line & pitch ladder ticks (-20, -10, +10, +20 deg).
	drawHorizonLine(c, cx, cy, r-2, sinR, cosR, pitchPx, fb.ColCyan)
	for _, deg := range []float64{-20, -10, 10, 20} {
		off := pitchPx + deg*1.2
		drawPitchTick(c, cx, cy, r-6, sinR, cosR, off, 14, fb.ColFg)
	}

	// Outer bezel + roll pointer tick at top.
	c.DrawCircle(cx, cy, r, fb.ColCyan)
	c.DrawCircle(cx, cy, r+1, fb.ColBorder)
	rx := cx + int(math.Round(float64(r-5)*math.Sin(rollRad)))
	ry := cy - int(math.Round(float64(r-5)*math.Cos(rollRad)))
	c.FillCircle(rx, ry, 2, fb.ColAmber)

	// Fixed aircraft center wings reticle.
	c.HLine(cx-20, cy, 14, fb.ColAmber)
	c.HLine(cx+7, cy, 14, fb.ColAmber)
	c.VLine(cx-6, cy, 4, fb.ColAmber)
	c.VLine(cx+6, cy, 4, fb.ColAmber)
	c.FillCircle(cx, cy, 2, fb.ColAmber)

	a.drawHorizonRightPanel(c, e.PitchDeg, e.RollDeg, e.YawDeg, att.LevelLocked)
}

func drawHorizonLine(c *fb.Canvas, cx, cy, r int, sinR, cosR, pitchPx float64, col uint16) {
	x0 := cx + int(math.Round(-float64(r)*cosR+pitchPx*sinR))
	y0 := cy + int(math.Round(float64(r)*sinR+pitchPx*cosR))
	x1 := cx + int(math.Round(float64(r)*cosR+pitchPx*sinR))
	y1 := cy + int(math.Round(-float64(r)*sinR+pitchPx*cosR))
	r2 := r * r
	steps := max(absInt(x1-x0), absInt(y1-y0))
	if steps == 0 {
		return
	}
	for i := 0; i <= steps; i++ {
		px := x0 + (x1-x0)*i/steps
		py := y0 + (y1-y0)*i/steps
		dx, dy := px-cx, py-cy
		if dx*dx+dy*dy <= r2 {
			c.SetPixel(px, py, col)
		}
	}
}

func drawPitchTick(c *fb.Canvas, cx, cy, r int, sinR, cosR, off float64, halfW int, col uint16) {
	x0 := cx + int(math.Round(-float64(halfW)*cosR+off*sinR))
	y0 := cy + int(math.Round(float64(halfW)*sinR+off*cosR))
	x1 := cx + int(math.Round(float64(halfW)*cosR+off*sinR))
	y1 := cy + int(math.Round(-float64(halfW)*sinR+off*cosR))
	r2 := r * r
	steps := max(absInt(x1-x0), absInt(y1-y0))
	if steps == 0 {
		return
	}
	for i := 0; i <= steps; i++ {
		px := x0 + (x1-x0)*i/steps
		py := y0 + (y1-y0)*i/steps
		dx, dy := px-cx, py-cy
		if dx*dx+dy*dy <= r2 {
			c.SetPixel(px, py, col)
		}
	}
}

func (a *App) drawHorizonRightPanel(c *fb.Canvas, pitch, roll, yaw float32, locked bool) {
	c.FillRect(138, 22, 176, 116, fb.ColSurface)
	c.DrawRect(138, 22, 176, 116, fb.ColBorder)

	c.DrawText(146, 28, "PITCH", fb.ColMuted, 1)
	pTxt := fmt.Sprintf("%+6.1f", pitch)
	c.DrawText(190, 26, pTxt, fb.ColCyan, 2)
	drawDegMark(c, 190+len(pTxt)*12+2, 26, fb.ColCyan, 2)

	c.DrawText(146, 52, "ROLL", fb.ColMuted, 1)
	rTxt := fmt.Sprintf("%+6.1f", roll)
	c.DrawText(190, 50, rTxt, fb.ColEmerald, 2)
	drawDegMark(c, 190+len(rTxt)*12+2, 50, fb.ColEmerald, 2)

	c.DrawText(146, 76, "YAW", fb.ColMuted, 1)
	c.DrawText(190, 76, fmt.Sprintf("%+6.1f deg", yaw), fb.ColFg, 1)

	c.HLine(144, 90, 164, fb.ColBorder)
	if locked {
		c.DrawBadge(146, 96, "LEVEL LOCKED!", fb.ColBg, fb.ColEmerald)
	} else {
		c.DrawBadge(146, 96, "TILT ACTIVE", fb.ColBg, fb.ColAmber)
	}
	c.DrawText(146, 113, "MOUNT: "+strings.ToUpper(a.Set.Settings.MountPreset), fb.ColMuted, 1)
	c.DrawText(146, 125, fmt.Sprintf("RATE: %.0f Hz  AHRS 9DoF", a.snap.Telemetry.AchievedHz), fb.ColMuted, 1)
}

func (a *App) drawHorizonBubble(c *fb.Canvas) {
	att := a.snap.Attitude
	e := att.Euler
	cx, cy, r := 76, 80, 48

	c.FillCircle(cx, cy, r, fb.ColSurface)
	c.DrawCircle(cx, cy, r, fb.ColCyan)
	c.DrawCircle(cx, cy, r/2, fb.ColBorder)
	c.DrawCircle(cx, cy, 9, fb.ColEmerald)
	c.HLine(cx-r+4, cy, 2*r-8, fb.ColBorder)
	c.VLine(cx, cy-r+4, 2*r-8, fb.ColBorder)

	bCol := fb.ColAmber
	if att.LevelLocked {
		bCol = fb.ColEmerald
	}
	bx := cx + int(max(-38, min(38, e.RollDeg*2.2)))
	by := cy + int(max(-38, min(38, e.PitchDeg*2.2)))
	c.FillCircle(bx, by, 7, bCol)
	c.DrawCircle(bx, by, 7, fb.ColFg)

	// Right panel: X & Y spirit level tubes + values.
	c.FillRect(138, 22, 176, 116, fb.ColSurface)
	c.DrawRect(138, 22, 176, 116, fb.ColBorder)
	c.DrawText(146, 28, "2D BULLSEYE LEVEL", fb.ColCyan, 1)
	if att.LevelLocked {
		c.DrawBadge(146, 40, "LEVEL LOCKED!", fb.ColBg, fb.ColEmerald)
	} else {
		c.DrawBadge(146, 40, "ADJUST TILT", fb.ColBg, fb.ColAmber)
	}
	drawLevelTube(c, 146, 58, 158, "ROLL ", e.RollDeg, bCol)
	drawLevelTube(c, 146, 94, 158, "PITCH", e.PitchDeg, bCol)
}

func drawLevelTube(c *fb.Canvas, x, y, w int, lbl string, deg float32, col uint16) {
	c.DrawText(x, y, fmt.Sprintf("%s %+6.2f deg", lbl, deg), fb.ColFg, 1)
	ty := y + 11
	c.FillRect(x, ty, w, 14, fb.ColBg)
	c.DrawRect(x, ty, w, 14, fb.ColBorder)
	mid := x + w/2
	c.VLine(mid-8, ty+1, 12, fb.ColMuted)
	c.VLine(mid+8, ty+1, 12, fb.ColMuted)
	off := int(max(-float32(w/2-8), min(float32(w/2-8), deg*3.0)))
	c.FillRect(mid+off-6, ty+2, 13, 10, col)
}

func (a *App) drawHorizonTiltBars(c *fb.Canvas) {
	att := a.snap.Attitude
	e := att.Euler
	col := fb.ColAmber
	pill := "TILTED"
	if att.LevelLocked {
		col = fb.ColEmerald
		pill = "LEVEL LOCKED!"
	}

	c.FillRect(6, 20, 308, 56, fb.ColSurface)
	c.DrawRect(6, 20, 308, 56, fb.ColCyan)
	c.DrawText(14, 26, "PITCH (FRONT/BACK)", fb.ColMuted, 1)
	c.DrawBadge(214, 24, pill, fb.ColBg, col)
	c.DrawText(14, 42, fmt.Sprintf("%+6.2f deg", e.PitchDeg), fb.ColCyan, 2)

	c.FillRect(6, 82, 308, 56, fb.ColSurface)
	c.DrawRect(6, 82, 308, 56, fb.ColEmerald)
	c.DrawText(14, 88, "ROLL (LEFT/RIGHT)", fb.ColMuted, 1)
	c.DrawText(214, 88, "MNT:"+strings.ToUpper(a.Set.Settings.MountPreset), fb.ColMuted, 1)
	c.DrawText(14, 104, fmt.Sprintf("%+6.2f deg", e.RollDeg), fb.ColEmerald, 2)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
