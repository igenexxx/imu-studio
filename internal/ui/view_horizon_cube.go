package ui

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"imu-studio/internal/fb"
	"imu-studio/internal/imudsp"
)

var unitCubeVerts = [8][3]float64{
	{-1, -1, -1}, {1, -1, -1}, {1, 1, -1}, {-1, 1, -1},
	{-1, -1, 1}, {1, -1, 1}, {1, 1, 1}, {-1, 1, 1},
}

var unitCubeEdges = [12][2]int{
	{0, 1}, {1, 2}, {2, 3}, {3, 0},
	{4, 5}, {5, 6}, {6, 7}, {7, 4},
	{0, 4}, {1, 5}, {2, 6}, {3, 7},
}

type projectedEdge struct {
	a, b int
	avgZ float64
}

func (a *App) drawHorizonCube(c *fb.Canvas) {
	att := a.snap.Attitude
	q := att.Q

	// Left 3D viewport box (x=6..154, y=20..138, center=80,80).
	c.FillRect(6, 20, 148, 118, fb.ColSurface)
	c.DrawRect(6, 20, 148, 118, fb.ColBorder)
	c.DrawText(11, 24, "3D QUAT CUBE", fb.ColCyan, 1)

	const (
		cx, cy = 80, 80
		fov    = 112.0
		dist   = 4.2
	)

	var rot [8][3]float64
	var scr [8][2]int
	for i, v := range unitCubeVerts {
		p := applyCubeView(rotateVecByQuat(q, v))
		rot[i] = p
		scr[i] = project3DPoint(p, cx, cy, fov, dist)
	}

	edges := make([]projectedEdge, len(unitCubeEdges))
	for i, e := range unitCubeEdges {
		edges[i] = projectedEdge{a: e[0], b: e[1], avgZ: 0.5 * (rot[e[0]][2] + rot[e[1]][2])}
	}
	// Painter's order: farthest (largest Z) first, nearest (smallest Z) last.
	slices.SortFunc(edges, func(u, v projectedEdge) int {
		return cmp.Compare(v.avgZ, u.avgZ)
	})

	for _, e := range edges {
		col := cubeEdgeColor(e.avgZ)
		p0, p1 := scr[e.a], scr[e.b]
		c.DrawLine(p0[0], p0[1], p1[0], p1[1], col)
	}
	for i, p := range scr {
		if rot[i][2] < 0.2 {
			c.FillRect(p[0]-1, p[1]-1, 3, 3, fb.ColCyan)
		}
	}

	// Bright 3-axis triad from origin (+X Red, +Y Emerald, +Z Amber).
	drawCubeTriad(c, q, cx, cy, fov, dist)

	// Right readout card (x=158..314, y=20..138).
	a.drawHorizonCubePanel(c)
}

func drawCubeTriad(c *fb.Canvas, q imudsp.Quaternion, cx, cy int, fov, dist float64) {
	orig := project3DPoint(applyCubeView([3]float64{0, 0, 0}), cx, cy, fov, dist)
	axes := [3]struct {
		vec [3]float64
		lbl string
		col uint16
	}{
		{[3]float64{1.25, 0, 0}, "X", fb.ColRed},
		{[3]float64{0, 1.25, 0}, "Y", fb.ColEmerald},
		{[3]float64{0, 0, 1.25}, "Z", fb.ColAmber},
	}
	for _, ax := range axes {
		tip := project3DPoint(applyCubeView(rotateVecByQuat(q, ax.vec)), cx, cy, fov, dist)
		c.DrawLine(orig[0], orig[1], tip[0], tip[1], ax.col)
		c.FillCircle(tip[0], tip[1], 1, ax.col)
		lx := max(10, min(145, tip[0]+2))
		ly := max(32, min(129, tip[1]-3))
		c.DrawText(lx, ly, ax.lbl, ax.col, 1)
	}
	c.FillCircle(orig[0], orig[1], 2, fb.ColFg)
}

func (a *App) drawHorizonCubePanel(c *fb.Canvas) {
	att := a.snap.Attitude
	q := att.Q
	e := att.Euler
	ped := a.snap.Pedometer

	c.FillRect(158, 20, 156, 118, fb.ColSurface)
	c.DrawRect(158, 20, 156, 118, fb.ColBorder)

	c.DrawText(164, 24, "QUATERNION", fb.ColMuted, 1)
	if att.LevelLocked {
		c.DrawBadge(260, 22, "LEVEL", fb.ColBg, fb.ColEmerald)
	} else if a.snap.AutoBaseDone || a.snap.Magnetic.Calibrated {
		c.DrawBadge(254, 22, "A-BASE", fb.ColBg, fb.ColCyan)
	} else {
		c.DrawBadge(260, 22, "WARM", fb.ColBg, fb.ColAmber)
	}

	c.DrawText(164, 37, fmt.Sprintf("W:%+.2f  X:%+.2f", q.W, q.X), fb.ColMagenta, 1)
	c.DrawText(164, 48, fmt.Sprintf("Y:%+.2f  Z:%+.2f", q.Y, q.Z), fb.ColMagenta, 1)
	c.HLine(162, 59, 148, fb.ColBorder)

	c.DrawText(164, 63, fmt.Sprintf("R:%+5.1f  P:%+5.1f", e.RollDeg, e.PitchDeg), fb.ColCyan, 1)
	c.DrawText(164, 74, fmt.Sprintf("Y:%+5.1f deg", e.YawDeg), fb.ColFg, 1)
	c.HLine(162, 86, 148, fb.ColBorder)

	c.DrawText(164, 91, "PEDOMETER", fb.ColMuted, 1)
	baseLbl, baseCol := "WARM", fb.ColAmber
	if a.snap.Magnetic.Calibrated {
		baseLbl, baseCol = "CAL:OK", fb.ColEmerald
	} else if a.snap.AutoBaseDone {
		baseLbl, baseCol = "BASE:OK", fb.ColEmerald
	}
	c.DrawText(246, 91, baseLbl, baseCol, 1)

	c.DrawText(164, 104, fmt.Sprintf("STEPS: %d", ped.Steps), fb.ColEmerald, 1)
	c.DrawText(244, 104, fmt.Sprintf("SPM:%3.0f", ped.CadenceSPM), fb.ColCyan, 1)
	c.DrawText(164, 118, fmt.Sprintf("GAIT SYM: %d%%", ped.SymmetryPct), fb.ColAmber, 1)
}

func rotateVecByQuat(q imudsp.Quaternion, v [3]float64) [3]float64 {
	w, x, y, z := float64(q.W), float64(q.X), float64(q.Y), float64(q.Z)
	n := math.Sqrt(w*w + x*x + y*y + z*z)
	if n < 1e-6 || math.IsNaN(n) || math.IsInf(n, 0) {
		return v
	}
	w, x, y, z = w/n, x/n, y/n, z/n
	// v' = v + 2*q_vec x (q_vec x v + w*v)
	tx := 2.0 * (y*v[2] - z*v[1])
	ty := 2.0 * (z*v[0] - x*v[2])
	tz := 2.0 * (x*v[1] - y*v[0])
	return [3]float64{
		v[0] + w*tx + (y*tz - z*ty),
		v[1] + w*ty + (z*tx - x*tz),
		v[2] + w*tz + (x*ty - y*tx),
	}
}

// applyCubeView applies a subtle isometric camera tilt so the 3D cube shows depth even when flat.
func applyCubeView(v [3]float64) [3]float64 {
	const (
		yaw   = -0.40 // -23 deg
		pitch = 0.32  // +18 deg
	)
	cy, sy := math.Cos(yaw), math.Sin(yaw)
	cp, sp := math.Cos(pitch), math.Sin(pitch)
	x1 := v[0]*cy + v[2]*sy
	z1 := -v[0]*sy + v[2]*cy
	y2 := v[1]*cp - z1*sp
	z2 := v[1]*sp + z1*cp
	return [3]float64{x1, y2, z2}
}

func project3DPoint(v [3]float64, cx, cy int, fov, dist float64) [2]int {
	denom := max(0.8, v[2]+dist)
	px := cx + int(math.Round(v[0]*fov/denom))
	py := cy - int(math.Round(v[1]*fov/denom))
	return [2]int{px, py}
}

func cubeEdgeColor(avgZ float64) uint16 {
	switch {
	case avgZ > 0.35:
		return fb.ColBorder
	case avgZ > 0.05:
		return fb.ColMuted
	case avgZ < -0.35:
		return fb.ColEmerald
	default:
		return fb.ColCyan
	}
}
