package ui

import (
	"fmt"
	"math"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleGForceKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyDel:
		if a.engine != nil {
			a.engine.ResetGForce()
			a.RefreshSnapshot()
			a.showToast("G-Force peaks & trail reset", fb.ColAmber)
		}
	case input.KeySoft5, input.KeyTab:
		a.GForce.Scale2G = !a.GForce.Scale2G
		if a.GForce.Scale2G {
			a.showToast("G-G Scale: 2.0g", fb.ColCyan)
		} else {
			a.showToast("G-G Scale: 1.0g", fb.ColCyan)
		}
	case input.KeySoft6:
		a.saveSnapshotToast("gforce", "G-Force Dyno snapshot")
	case input.KeySoft7:
		a.SetTab(TabSeismo)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawGForce(c *fb.Canvas) {
	gf := a.snap.GForce
	maxG := float32(1.0)
	scaleLbl := "1G"
	if a.GForce.Scale2G {
		maxG = 2.0
		scaleLbl = "2G"
	}

	// Left motorsport 2D G-G Friction Circle (cx=74, cy=80, r=48).
	cx, cy, r := 74, 80, 48
	c.FillCircle(cx, cy, r, fb.ColSurface)
	c.DrawCircle(cx, cy, r, fb.ColCyan)
	c.DrawCircle(cx, cy, r/2, fb.ColBorder)
	c.HLine(cx-r+2, cy, 2*r-4, fb.ColBorder)
	c.VLine(cx, cy-r+2, 2*r-4, fb.ColBorder)

	// Ring labels.
	c.DrawText(cx-8, cy-r+3, "ACC", fb.ColMuted, 1)
	c.DrawText(cx-8, cy+r-10, "BRK", fb.ColMuted, 1)
	c.DrawText(cx+r-18, cy+r-8, fmt.Sprintf("%.0fG", maxG), fb.ColMuted, 1)

	mapPt := func(lat, lon float32) (int, int) {
		fx := float64(lat) / float64(maxG)
		fy := float64(lon) / float64(maxG)
		if norm := math.Hypot(fx, fy); norm > 0.96 {
			fx = fx / norm * 0.96
			fy = fy / norm * 0.96
		}
		px := cx + int(math.Round(fx*float64(r-4)))
		py := cy - int(math.Round(fy*float64(r-4)))
		return px, py
	}

	// Cyan trail.
	if len(gf.Trail) > 1 {
		px0, py0 := mapPt(gf.Trail[0][0], gf.Trail[0][1])
		for i := 1; i < len(gf.Trail); i++ {
			px1, py1 := mapPt(gf.Trail[i][0], gf.Trail[i][1])
			c.DrawLine(px0, py0, px1, py1, fb.ColCyan)
			px0, py0 = px1, py1
		}
	}

	// Live G vector + bright amber/red dot.
	lx, ly := mapPt(gf.LatG, gf.LongG)
	dotCol := fb.ColAmber
	if gf.TotalG >= 0.75*maxG {
		dotCol = fb.ColRed
	}
	c.DrawLine(cx, cy, lx, ly, dotCol)
	c.FillCircle(lx, ly, 4, dotCol)
	c.DrawCircle(lx, ly, 4, fb.ColFg)

	// Right metrics & shock log card (x=134..314, y=20..140).
	c.FillRect(134, 20, 180, 120, fb.ColSurface)
	c.DrawRect(134, 20, 180, 120, fb.ColBorder)

	c.DrawText(140, 25, fmt.Sprintf("TOTAL: %.2fg", gf.TotalG), dotCol, 1)
	c.DrawText(254, 25, "SCL:"+scaleLbl, fb.ColMuted, 1)
	c.DrawText(140, 38, fmt.Sprintf("LAT:%+5.2fg  LON:%+5.2fg", gf.LatG, gf.LongG), fb.ColCyan, 1)
	c.HLine(138, 50, 172, fb.ColBorder)

	c.DrawText(140, 55, fmt.Sprintf("MAX LAT : %.2fg", gf.MaxLatG), fb.ColEmerald, 1)
	c.DrawText(140, 67, fmt.Sprintf("MAX ACC : %.2fg", gf.MaxAccG), fb.ColFg, 1)
	c.DrawText(140, 79, fmt.Sprintf("MAX BRK : %.2fg", gf.MaxBrkG), fb.ColAmber, 1)
	c.HLine(138, 91, 172, fb.ColBorder)

	c.DrawText(140, 96, "DROP / IMPACT SHOCKS:", fb.ColRed, 1)
	if len(gf.Shocks) == 0 {
		c.DrawText(140, 111, "No impacts (>1.5g)", fb.ColMuted, 1)
	} else {
		for i := range min(2, len(gf.Shocks)) {
			sh := gf.Shocks[i]
			c.DrawText(140, 109+i*13, fmt.Sprintf("#%d %.2fg %dms (%s)", i+1, sh.PeakG, sh.DurationMs, sh.Axis), fb.ColAmber, 1)
		}
	}

	a.drawNavBarStyled(
		c,
		[5]string{"RST", "SCL:" + scaleLbl, "SAVE", "SEIS", "HOME"},
		[5]uint16{fb.ColAmber, fb.ColCyan, fb.ColEmerald, 0, 0},
	)
}
