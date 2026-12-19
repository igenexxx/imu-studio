package ui

import (
	"context"
	"fmt"
	"strings"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

const settingsRows = 11

func (a *App) handleSettingsKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeyUp:
		a.Set.Cursor = (a.Set.Cursor + settingsRows - 1) % settingsRows
	case input.KeyDown:
		a.Set.Cursor = (a.Set.Cursor + 1) % settingsRows
	case input.KeyLeft:
		a.adjustSetting(ctx, -1)
	case input.KeyRight, input.KeyEnter, input.KeySoft4:
		a.adjustSetting(ctx, 1)
	case input.KeySoft5:
		a.Set.Settings = config.DefaultSettings()
		a.persistSettings()
		if a.engine != nil {
			a.engine.UpdateSettings(a.Set.Settings)
		}
		a.showToast("Settings reset to defaults", fb.ColAmber)
	case input.KeySoft6:
		a.resetCalibrationToast()
	case input.KeySoft7:
		if a.engine != nil {
			if _, err := a.engine.CalibrateGyroBias(ctx); err != nil {
				a.showToast("Gyro bias err: "+truncate(err.Error(), 18), fb.ColRed)
			} else {
				a.RefreshSnapshot()
				a.showToast("Gyro zero-bias calibrated", fb.ColEmerald)
			}
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) adjustSetting(_ context.Context, dir int) {
	s := &a.Set.Settings
	switch a.Set.Cursor {
	case 0:
		s.ExpertMode = !s.ExpertMode
	case 1:
		idx := 0
		for i, m := range mountPresets {
			if m == s.MountPreset {
				idx = i
				break
			}
		}
		s.MountPreset = mountPresets[(idx+len(mountPresets)+dir)%len(mountPresets)]
	case 2:
		if s.SampleRateHz == config.MinSampleRateHz {
			s.SampleRateHz = config.MaxSampleRateHz
		} else {
			s.SampleRateHz = config.MinSampleRateHz
		}
	case 3:
		s.GeigerAudio = !s.GeigerAudio
	case 4:
		s.TamperSound = !s.TamperSound
	case 5:
		s.TamperSensitivity += float32(dir) * 0.25
		if s.TamperSensitivity < config.MinTamperSensitivity {
			s.TamperSensitivity = config.MaxTamperSensitivity
		} else if s.TamperSensitivity > config.MaxTamperSensitivity {
			s.TamperSensitivity = config.MinTamperSensitivity
		}
	case 6:
		s.DeclinationDeg += float32(dir) * 1.0
		if s.DeclinationDeg < config.MinDeclinationDeg {
			s.DeclinationDeg = config.MinDeclinationDeg
		} else if s.DeclinationDeg > config.MaxDeclinationDeg {
			s.DeclinationDeg = config.MaxDeclinationDeg
		}
	case 7:
		a.resetCalibrationToast()
		return
	case 8:
		s.MCPEnabled = !s.MCPEnabled
	case 9:
		s.BlackBoxAuto = !s.BlackBoxAuto
	case 10:
		if s.MoonrakerURL == "" {
			s.MoonrakerURL = config.DefaultMoonrakerPreset
		} else {
			s.MoonrakerURL = ""
		}
	}
	s.Sanitize()
	a.persistSettings()
	if a.engine != nil {
		if a.Set.Cursor == 9 {
			a.engine.SetBlackBoxAuto(s.BlackBoxAuto)
		}
		a.engine.UpdateSettings(*s)
		a.RefreshSnapshot()
	}
	switch a.Set.Cursor {
	case 8:
		if s.MCPEnabled {
			a.showToast("MCP Server ENABLED (--mcp)", fb.ColEmerald)
		} else {
			a.showToast("MCP Server DISABLED", fb.ColAmber)
		}
	case 9:
		a.showToast("Black-Box Auto: "+onOff(s.BlackBoxAuto), boolCol(s.BlackBoxAuto, fb.ColEmerald, fb.ColAmber))
	case 10:
		if s.MoonrakerURL != "" {
			a.showToast("Moonraker: "+shortMoonrakerHost(s.MoonrakerURL), fb.ColCyan)
		} else {
			a.showToast("Moonraker URL: OFF", fb.ColMuted)
		}
	}
}

func (a *App) resetCalibrationToast() {
	if a.engine == nil {
		return
	}
	if err := a.engine.ResetCalibration(); err != nil {
		a.showToast("Cal reset err: "+truncate(err.Error(), 20), fb.ColRed)
		return
	}
	a.RefreshSnapshot()
	a.showToast("Calibration reset to identity", fb.ColAmber)
}

func (a *App) drawSettings(c *fb.Canvas) {
	s := a.Set.Settings
	modeVal, modeCol := "SIMPLE", fb.ColCyan
	if s.ExpertMode {
		modeVal, modeCol = "EXPERT", fb.ColMagenta
	}
	calVal, calCol := "RESET", fb.ColAmber
	if a.snap.Magnetic.Calibrated {
		calVal, calCol = fmt.Sprintf("CAL %d%%", a.snap.Magnetic.CalQualityPct), fb.ColEmerald
	}

	rows := [settingsRows]struct {
		Label string
		Val   string
		Col   uint16
	}{
		{"UI Mode", modeVal, modeCol},
		{"Mount Preset", strings.ToUpper(s.MountPreset), fb.ColCyan},
		{"Sample Rate", fmt.Sprintf("%d Hz", s.SampleRateHz), fb.ColCyan},
		{"Geiger Audio", onOff(s.GeigerAudio), boolCol(s.GeigerAudio, fb.ColEmerald, fb.ColMuted)},
		{"Tamper Alert Sound", onOff(s.TamperSound), boolCol(s.TamperSound, fb.ColEmerald, fb.ColMuted)},
		{"Tamper Sensitivity", fmt.Sprintf("%.2fx", s.TamperSensitivity), fb.ColAmber},
		{"Declination (deg)", fmt.Sprintf("%+.1f deg", s.DeclinationDeg), fb.ColCyan},
		{"Reset Calibration", calVal, calCol},
		{"MCP Server (--mcp)", onOff(s.MCPEnabled), boolCol(s.MCPEnabled, fb.ColEmerald, fb.ColAmber)},
		{"Black-Box Auto (RAM)", onOff(s.BlackBoxAuto), boolCol(s.BlackBoxAuto, fb.ColEmerald, fb.ColMuted)},
		{"Moonraker URL", shortMoonrakerHost(s.MoonrakerURL), boolCol(s.MoonrakerURL != "", fb.ColCyan, fb.ColMuted)},
	}
	const (
		vis   = 6
		rowH  = 19
		rowY0 = 21
	)
	start := 0
	if a.Set.Cursor >= vis {
		start = a.Set.Cursor - vis + 1
	}
	for i := range min(vis, settingsRows-start) {
		idx := start + i
		r := rows[idx]
		y := rowY0 + i*rowH
		bg, border := fb.ColSurface, fb.ColBorder
		if idx == a.Set.Cursor {
			bg, border = fb.ColNavActive, fb.ColCyan
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, border)
		prefix := "  "
		if idx == a.Set.Cursor {
			prefix = "> "
		}
		c.DrawText(10, y+5, prefix+r.Label, fb.ColFg, 1)
		c.DrawText(220, y+5, truncate(r.Val, 14), r.Col, 1)
	}
	a.drawNavBarStyled(c, [5]string{"EDIT", "DFLT", "RSTC", "BIAS", "HOME"}, [5]uint16{fb.ColCyan, 0, fb.ColAmber, fb.ColEmerald, 0})
}

func onOff(v bool) string {
	if v {
		return "ENABLED"
	}
	return "DISABLED"
}

func boolCol(v bool, yes, no uint16) uint16 {
	if v {
		return yes
	}
	return no
}

func shortMoonrakerHost(raw string) string {
	if raw == "" {
		return "OFF"
	}
	s := strings.TrimPrefix(raw, "http://")
	s = strings.TrimPrefix(s, "https://")
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	return truncate(s, 14)
}
