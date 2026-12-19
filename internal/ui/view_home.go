package ui

import (
	"fmt"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

type homeItem struct {
	Title string
	Desc  string
	Tab   Tab
	Col   uint16
}

func (a *App) homeItems() []homeItem {
	items := []homeItem{
		{"1. Quick Missions (8 Wizards)", "Level, Magnet, Machine, Tap X-Ray, Wand", TabMissions, fb.ColEmerald},
		{"2. 3D Horizon & Bubble Level", "Artificial horizon, bullseye & tilt bars", TabHorizon, fb.ColCyan},
		{"3. Metal & Magnet Finder", "3-axis B-field, dUT trace & AE Z-score", TabMagnet, fb.ColAmber},
		{"4. Vibration FFT & ISO Health", "0-50Hz spectrum, RPM, ISO A-F & VibNet", TabVibFFT, fb.ColCyan},
		{"5. 3D Tilt Compass", "Tilt-compensated dial, True/Mag & dip", TabCompass, fb.ColEmerald},
		{"6. Saved & CSV Exports", ".imujson snapshots & Klipper/Excel CSV", TabSaved, fb.ColFg},
		{"7. Settings (Mode/MCP)", "Simple/Expert, mount, rate, audio & --mcp", TabSettings, fb.ColMuted},
	}
	if a.Set.Settings.ExpertMode {
		items = append(items,
			homeItem{"8. Seismograph & Tamper Guard", "STA/LTA micro-seismo, ML risk & JSONL", TabSeismo, fb.ColRed},
			homeItem{"9. 3D-Printer Input Shaper", "Resonance peak, Q-factor & Klipper MZV/EI", TabShaper, fb.ColMagenta},
			homeItem{"10. G-Force Dyno & Drop Log", "2D G-G traction circle & shock impacts", TabGForce, fb.ColAmber},
			homeItem{"11. Machine Baseline Drift", "16D VibNet cosine match & RMS delta", TabMachines, fb.ColEmerald},
			homeItem{"12. Raw 9-DoF & Thermal", "BMI270/BMM150 vectors, Quat & gyro bias", TabRaw9DoF, fb.ColCyan},
			homeItem{"13. Secret Knock Rhythm", "Tempo-invariant knock unlock & bars", TabKnock, fb.ColMagenta},
			homeItem{"14. Wall & Material Tap X-Ray", "Acoustic impulse + BMM150 stud fusion", TabTapInspect, fb.ColAmber},
			homeItem{"15. BCG Pulse, Tremor & Typing", "Non-medical bio, hand & keystroke lab", TabBioSense, fb.ColEmerald},
			homeItem{"16. 3D Air-Gesture Magic Wand", "Draw 3D symbols -> radio-bridge triggers", TabGesture, fb.ColMagenta},
		)
	}
	return items
}

func (a *App) handleHomeKey(k input.KeyAction) {
	items := a.homeItems()
	n := len(items)
	switch k {
	case input.KeyUp:
		a.Home.Cursor = (a.Home.Cursor + n - 1) % n
	case input.KeyDown:
		a.Home.Cursor = (a.Home.Cursor + 1) % n
	case input.KeyEnter, input.KeySoft4:
		if a.Home.Cursor < n {
			a.SetTab(items[a.Home.Cursor].Tab)
		}
	case input.KeySoft5:
		a.SetTab(TabMissions)
	case input.KeySoft6:
		a.SetTab(TabVibFFT)
	case input.KeySoft7:
		a.Set.Settings.ExpertMode = !a.Set.Settings.ExpertMode
		a.persistSettings()
		if a.engine != nil {
			a.engine.UpdateSettings(a.Set.Settings)
		}
		if a.Home.Cursor >= len(a.homeItems()) {
			a.Home.Cursor = 0
		}
		if a.Set.Settings.ExpertMode {
			a.showToast("Expert Mode: +9 Engineering & EDC Labs", fb.ColMagenta)
		} else {
			a.showToast("Simple Mode (7 core screens)", fb.ColCyan)
		}
	case input.KeySoft8:
		a.Chrome.HelpOpen = true
		a.Chrome.HelpPage = 0
	}
}

func (a *App) drawHome(c *fb.Canvas) {
	items := a.homeItems()
	if a.Home.Cursor >= len(items) {
		a.Home.Cursor = 0
	}

	// Top Home Verdict Banner (y = 19..38).
	v := a.snap.Verdict
	bCol := verdictCol(v.Level)
	c.FillRect(6, 19, 308, 20, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 20, bCol)

	headline := asciiClean(v.Headline)
	if headline == "" {
		headline = "All Sensors Nominal"
	}
	subline := asciiClean(v.Subline)
	if v.VibText != "" || v.MagText != "" {
		subline = fmt.Sprintf("ISO %s %.2fmm/s | %.1fuT | %.1fC %.2fV",
			nonEmptyGrade(a.snap.Vibration.Metrics.ISOGrade),
			a.snap.Vibration.Metrics.RMSVelMMs,
			a.snap.Magnetic.NormUT,
			a.snap.Telemetry.IMUTempC,
			a.snap.Telemetry.RailMV/1000.0)
	}
	c.DrawText(10, 21, truncate(headline, 49), bCol, 1)
	c.DrawText(10, 30, truncate(subline, 49), fb.ColMuted, 1)

	// Scrollable menu list (y = 41..140).
	const (
		vis   = 4
		rowH  = 25
		rowY0 = 41
	)
	if a.Home.Cursor < a.Home.Scroll {
		a.Home.Scroll = a.Home.Cursor
	}
	if a.Home.Cursor >= a.Home.Scroll+vis {
		a.Home.Scroll = a.Home.Cursor - vis + 1
	}
	for i := range min(vis, len(items)-a.Home.Scroll) {
		idx := a.Home.Scroll + i
		it := items[idx]
		y := rowY0 + i*rowH
		sel := idx == a.Home.Cursor
		bg, border := fb.ColSurface, fb.ColBorder
		if sel {
			bg, border = fb.ColNavActive, it.Col
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, border)
		prefix := "  "
		if sel {
			prefix = "> "
		}
		c.DrawText(10, y+3, truncate(prefix+it.Title, 47), it.Col, 1)
		c.DrawText(22, y+13, truncate(it.Desc, 46), fb.ColMuted, 1)
	}

	modeLbl, modeCol := "EXPERT", fb.ColMagenta
	if a.Set.Settings.ExpertMode {
		modeLbl, modeCol = "SIMPLE", fb.ColCyan
	}
	a.drawNavBarStyled(c, [5]string{"OPEN", "MISS", "FFT", modeLbl, "HELP"}, [5]uint16{fb.ColEmerald, 0, fb.ColCyan, modeCol, 0})
}

func nonEmptyGrade(g string) string {
	if g == "" {
		return "A"
	}
	return g
}
