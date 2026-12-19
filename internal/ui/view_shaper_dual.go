package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imustore"
	"imu-studio/internal/input"
)

func (a *App) handleShaperDualKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeySoft4:
		if a.engine != nil {
			ds := a.engine.RecordShaperAxis("X")
			a.RefreshSnapshot()
			a.showToast(fmt.Sprintf("X OK: %s %.1fHz", ds.AxisX.ShaperType, ds.AxisX.ShaperFreqHz), fb.ColCyan)
		}
	case input.KeySoft5:
		if a.engine != nil {
			ds := a.engine.RecordShaperAxis("Y")
			a.RefreshSnapshot()
			a.showToast(fmt.Sprintf("Y OK: %s %.1fHz", ds.AxisY.ShaperType, ds.AxisY.ShaperFreqHz), fb.ColEmerald)
		}
	case input.KeySoft6:
		a.exportDualShaperBundle()
	case input.KeySoft7:
		a.probeMoonrakerToast(ctx)
	case input.KeyDel:
		if a.engine != nil {
			a.engine.ClearDualShaper()
			a.RefreshSnapshot()
			a.showToast("Dual shaper sweeps cleared", fb.ColAmber)
		}
	case input.KeySoft8:
		a.Shaper.DualMode = false
	}
}

func (a *App) exportDualShaperBundle() {
	if a.engine == nil {
		return
	}
	cfgPath, err := a.engine.ExportKlipperBundle("k1c_shaper")
	if err != nil {
		a.showToast("CFG err: "+truncate(err.Error(), 24), fb.ColRed)
		return
	}
	_, _, _ = a.engine.ExportCSV("shaper_x")
	_, _, _ = a.engine.ExportCSV("shaper_y")
	a.showToast("Saved "+truncate(filepath.Base(cfgPath), 20)+" + X/Y CSV", fb.ColEmerald)
}

func (a *App) probeMoonrakerToast(ctx context.Context) {
	if a.engine == nil {
		return
	}
	url := a.Set.Settings.MoonrakerURL
	if url == "" {
		url = config.DefaultMoonrakerPreset
	}
	st := a.engine.ProbeMoonraker(ctx, url)
	a.RefreshSnapshot()
	if st.Online {
		a.showToast("K1C ONLINE: "+truncate(st.Hostname, 18), fb.ColEmerald)
		return
	}
	a.showToast("K1C offline: "+truncate(st.Error, 22), fb.ColAmber)
}

func (a *App) drawShaperDual(c *fb.Canvas) {
	ds := a.snap.DualShaper

	// Top bar (y=19..35): Title + read-only Moonraker pill.
	c.FillRect(6, 19, 308, 16, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 16, fb.ColMagenta)
	c.DrawText(10, 23, "K1C / KLIPPER DUAL-AXIS SHAPER", fb.ColMagenta, 1)

	if ds.PrinterOnline {
		c.DrawBadge(248, 21, "K1C:ONLINE", fb.ColBg, fb.ColEmerald)
	} else if a.Set.Settings.MoonrakerURL != "" {
		c.DrawBadge(266, 21, "LAN:OFF", fb.ColBg, fb.ColMuted)
	} else {
		c.DrawText(268, 23, "LAN:OFF", fb.ColMuted, 1)
	}

	// Middle Left (x=6..144): X-AXIS and Y-AXIS sweep cards.
	drawDualAxisCard(c, 6, 38, 138, 48, "X-AXIS", fb.ColCyan, ds.HasX, ds.AxisX, "4 REC X")
	drawDualAxisCard(c, 6, 90, 138, 48, "Y-AXIS", fb.ColEmerald, ds.HasY, ds.AxisY, "5 REC Y")

	// Middle Right (x=148..314): Live [input_shaper] printer.cfg preview.
	bdrCol := fb.ColBorder
	if ds.HasX || ds.HasY {
		bdrCol = fb.ColCyan
	}
	c.FillRect(148, 38, 166, 100, fb.ColSurface)
	c.DrawRect(148, 38, 166, 100, bdrCol)
	c.DrawText(154, 43, "[input_shaper] cfg", fb.ColCyan, 1)
	c.HLine(152, 54, 158, fb.ColBorder)

	xType, xFreq := "---", "--.-"
	if ds.HasX {
		xType = strings.ToLower(ds.AxisX.ShaperType)
		xFreq = fmt.Sprintf("%.1f", ds.AxisX.ShaperFreqHz)
	}
	yType, yFreq := "---", "--.-"
	if ds.HasY {
		yType = strings.ToLower(ds.AxisY.ShaperType)
		yFreq = fmt.Sprintf("%.1f", ds.AxisY.ShaperFreqHz)
	}
	accStr := "---"
	if ds.MaxAccelMMs2 > 0 {
		accStr = fmt.Sprintf("%d", ds.MaxAccelMMs2)
	}

	c.DrawText(154, 59, fmt.Sprintf("shaper_type_x: %s", xType), fb.ColFg, 1)
	c.DrawText(154, 70, fmt.Sprintf("shaper_freq_x: %s", xFreq), fb.ColCyan, 1)
	c.DrawText(154, 82, fmt.Sprintf("shaper_type_y: %s", yType), fb.ColFg, 1)
	c.DrawText(154, 93, fmt.Sprintf("shaper_freq_y: %s", yFreq), fb.ColEmerald, 1)
	c.DrawText(154, 105, fmt.Sprintf("max_accel: %s", accStr), fb.ColAmber, 1)
	c.HLine(152, 117, 158, fb.ColBorder)

	infoTxt, infoCol := "7 K1C probes Moonraker", fb.ColMuted
	if ds.PrinterOnline && ds.PrinterInfo != "" {
		infoTxt, infoCol = asciiClean(ds.PrinterInfo), fb.ColEmerald
	} else if ds.PrinterInfo != "" {
		infoTxt, infoCol = asciiClean(ds.PrinterInfo), fb.ColAmber
	}
	c.DrawText(154, 123, truncate(infoTxt, 25), infoCol, 1)

	cfgCol := uint16(0)
	if ds.HasX || ds.HasY {
		cfgCol = fb.ColMagenta
	}
	a.drawNavBarStyled(
		c,
		[5]string{"REC X", "REC Y", "CFG", "K1C", "BACK"},
		[5]uint16{fb.ColCyan, fb.ColEmerald, cfgCol, fb.ColAmber, 0},
	)
}

func drawDualAxisCard(
	c *fb.Canvas, x, y, w, h int, title string, accent uint16, has bool, res imustore.ShaperAxisResult, hint string,
) {
	bdr := fb.ColBorder
	if has {
		bdr = accent
	}
	c.FillRect(x, y, w, h, fb.ColSurface)
	c.DrawRect(x, y, w, h, bdr)
	c.DrawText(x+6, y+5, title, accent, 1)
	if has {
		c.DrawBadge(x+w-22, y+3, "OK", fb.ColBg, fb.ColEmerald)
		c.DrawText(x+6, y+19, fmt.Sprintf("%s @ %.1f Hz", res.ShaperType, res.ShaperFreqHz), fb.ColFg, 1)
		c.DrawText(x+6, y+32, fmt.Sprintf("Q:%.1f Max:%d", res.QFactor, res.MaxAccelMMs2), fb.ColMuted, 1)
		return
	}
	c.DrawBadge(x+w-32, y+3, "WAIT", fb.ColBg, fb.ColAmber)
	c.DrawText(x+6, y+20, "Press "+hint, fb.ColMuted, 1)
	c.DrawText(x+6, y+32, "during axis sweep", fb.ColMuted, 1)
}
