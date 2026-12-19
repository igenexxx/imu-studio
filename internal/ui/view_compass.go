package ui

import (
	"fmt"
	"math"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/input"
)

func (a *App) handleCompassKey(k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			if a.snap.Magnetic.CalActive {
				res, _ := a.engine.FinishMagCal()
				a.RefreshSnapshot()
				a.showToast(fmt.Sprintf("Compass Cal done (%d%%)", res.QualityPct), fb.ColEmerald)
			} else {
				a.engine.StartMagCal()
				a.RefreshSnapshot()
				a.showToast("Figure-8 Cal started - press 4 DONE", fb.ColCyan)
			}
		}
	case input.KeySoft5, input.KeyLeft:
		a.adjustDeclination(-1.0)
	case input.KeySoft6, input.KeyRight:
		a.adjustDeclination(1.0)
	case input.KeySoft7:
		a.SetTab(TabHorizon)
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) adjustDeclination(delta float32) {
	d := a.Set.Settings.DeclinationDeg + delta
	d = max(config.MinDeclinationDeg, min(config.MaxDeclinationDeg, d))
	a.Set.Settings.DeclinationDeg = d
	a.persistSettings()
	if a.engine != nil {
		a.engine.UpdateSettings(a.Set.Settings)
		a.RefreshSnapshot()
	}
	a.showToast(fmt.Sprintf("Declination: %+.1f deg", d), fb.ColCyan)
}

func (a *App) drawCompass(c *fb.Canvas) {
	att := a.snap.Attitude
	mag := a.snap.Magnetic

	// Left circular compass dial (cx=76, cy=80, r=48).
	cx, cy, r := 76, 80, 48
	c.FillCircle(cx, cy, r, fb.ColSurface)
	c.DrawCircle(cx, cy, r, fb.ColCyan)
	c.DrawCircle(cx, cy, r-6, fb.ColBorder)

	// 8 compass tick marks around bezel.
	for i := range 8 {
		ang := float64(i) * math.Pi / 4.0
		inR := float64(r - 5)
		if i%2 == 0 {
			inR = float64(r - 8)
		}
		x0 := cx + int(math.Round(inR*math.Sin(ang)))
		y0 := cy - int(math.Round(inR*math.Cos(ang)))
		x1 := cx + int(math.Round(float64(r-1)*math.Sin(ang)))
		y1 := cy - int(math.Round(float64(r-1)*math.Cos(ang)))
		c.DrawLine(x0, y0, x1, y1, fb.ColMuted)
	}

	// Cardinal labels inside outer bezel.
	c.DrawTextCentered(cx, cy-r+10, "N", fb.ColRed, 1)
	c.DrawTextCentered(cx, cy+r-16, "S", fb.ColMuted, 1)
	c.DrawText(cx+r-15, cy-3, "E", fb.ColFg, 1)
	c.DrawText(cx-r+10, cy-3, "W", fb.ColFg, 1)

	// Rotating North needle (red) + South tail (cyan).
	rad := -float64(att.TrueHeadingDeg) * math.Pi / 180.0
	sinA, cosA := math.Sin(rad), math.Cos(rad)
	tipR := float64(r - 17)
	nx := cx + int(math.Round(tipR*sinA))
	ny := cy - int(math.Round(tipR*cosA))
	sx := cx - int(math.Round((tipR-6)*sinA))
	sy := cy + int(math.Round((tipR-6)*cosA))
	px := int(math.Round(4.0 * cosA))
	py := int(math.Round(4.0 * sinA))

	c.DrawLine(cx, cy, nx, ny, fb.ColRed)
	c.DrawLine(cx+px, cy+py, nx, ny, fb.ColRed)
	c.DrawLine(cx-px, cy-py, nx, ny, fb.ColRed)
	c.FillCircle(nx, ny, 2, fb.ColRed)

	c.DrawLine(cx, cy, sx, sy, fb.ColCyan)
	c.DrawLine(cx+px, cy+py, sx, sy, fb.ColMuted)
	c.DrawLine(cx-px, cy-py, sx, sy, fb.ColMuted)
	c.FillCircle(cx, cy, 4, fb.ColFg)
	c.FillCircle(cx, cy, 2, fb.ColBg)

	// Right readout card (x=138..314, y=20..139).
	c.FillRect(138, 20, 176, 119, fb.ColSurface)
	c.DrawRect(138, 20, 176, 119, fb.ColBorder)

	card := imuengine.FormatHeadingCardinal(att.TrueHeadingDeg)
	hdgNum := fmt.Sprintf("%03.0f", att.TrueHeadingDeg)
	c.DrawText(146, 26, hdgNum, fb.ColCyan, 2)
	drawDegMark(c, 146+len(hdgNum)*12+2, 26, fb.ColCyan, 2)
	c.DrawText(146+len(hdgNum)*12+12, 26, card, fb.ColEmerald, 2)

	c.HLine(144, 46, 164, fb.ColBorder)
	c.DrawText(146, 52, fmt.Sprintf("TRUE: %5.1f deg", att.TrueHeadingDeg), fb.ColFg, 1)
	c.DrawText(146, 65, fmt.Sprintf("MAG : %5.1f deg", att.MagHeadingDeg), fb.ColMuted, 1)
	c.DrawText(146, 78, fmt.Sprintf("DECL: %+5.1f  DIP:%+3.0fd", a.Set.Settings.DeclinationDeg, att.DipDeg), fb.ColMuted, 1)
	c.DrawText(146, 91, fmt.Sprintf("FIELD: %5.1f uT", mag.NormUT), fb.ColCyan, 1)

	if att.FieldDistorted {
		c.DrawBadge(146, 106, "DISTORTED!", fb.ColBg, fb.ColRed)
	} else {
		c.DrawBadge(146, 106, "FIELD OK", fb.ColBg, fb.ColEmerald)
	}
	calTxt := fmt.Sprintf("CAL:%d%%", mag.CalQualityPct)
	calCol := fb.ColMuted
	if mag.CalActive {
		calTxt = fmt.Sprintf("FIG8:%d%%", mag.CalQualityPct)
		calCol = fb.ColAmber
	} else if mag.Calibrated {
		calCol = fb.ColEmerald
	}
	c.DrawText(238, 108, calTxt, calCol, 1)
	c.DrawText(146, 125, fmt.Sprintf("TILT R:%+.0f P:%+.0f", att.Euler.RollDeg, att.Euler.PitchDeg), fb.ColMuted, 1)

	calBtn, calBtnCol := "CAL", fb.ColCyan
	if mag.CalActive {
		calBtn, calBtnCol = "DONE", fb.ColEmerald
	}
	a.drawNavBarStyled(
		c,
		[5]string{calBtn, "DEC-", "DEC+", "HORZ", "HOME"},
		[5]uint16{calBtnCol, 0, 0, fb.ColCyan, 0},
	)
}
