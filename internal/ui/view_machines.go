package ui

import (
	"fmt"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleMachinesKey(k input.KeyAction) {
	n := len(a.snap.Drifts)
	switch k {
	case input.KeyUp:
		if n > 0 {
			a.Machines.Cursor = (a.Machines.Cursor + n - 1) % n
		}
	case input.KeyDown:
		if n > 0 {
			a.Machines.Cursor = (a.Machines.Cursor + 1) % n
		}
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			a.Machines.LearnCount++
			name := fmt.Sprintf("Machine_%d", max(a.Machines.LearnCount, len(a.snap.Machines)+1))
			if prof, err := a.engine.LearnMachine(name); err != nil {
				a.showToast("Learn err: "+truncate(err.Error(), 22), fb.ColRed)
			} else {
				a.RefreshSnapshot()
				a.showToast("Learned "+prof.Name, fb.ColEmerald)
			}
		}
	case input.KeySoft5, input.KeyDel:
		if a.engine != nil && n > 0 && a.Machines.Cursor < n {
			nm := a.snap.Drifts[a.Machines.Cursor].Name
			if err := a.engine.DeleteMachine(nm); err != nil {
				a.showToast("Del err: "+truncate(err.Error(), 22), fb.ColRed)
			} else {
				a.RefreshSnapshot()
				if a.Machines.Cursor >= len(a.snap.Drifts) && a.Machines.Cursor > 0 {
					a.Machines.Cursor--
				}
				a.showToast("Removed "+truncate(nm, 20), fb.ColAmber)
			}
		}
	case input.KeySoft6:
		a.SetTab(TabVibFFT)
	case input.KeySoft7:
		if a.engine != nil {
			_ = a.engine.ClearMachines()
			a.Machines.Cursor = 0
			a.RefreshSnapshot()
			a.showToast("All machine baselines cleared", fb.ColAmber)
		}
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawMachines(c *fb.Canvas) {
	drifts := a.snap.Drifts
	live := a.snap.Vibration

	// Top live telemetry strip (y = 19..33).
	c.FillRect(6, 19, 308, 14, fb.ColSurfaceAlt)
	c.DrawRect(6, 19, 308, 14, fb.ColBorder)
	strip := fmt.Sprintf("LIVE:%s  RMS:%.2fmm/s  BASE:%d",
		vibClassShort(live.ML.Label), live.Metrics.RMSVelMMs, len(drifts))
	c.DrawText(10, 22, truncate(strip, 49), fb.ColCyan, 1)

	if len(drifts) == 0 {
		c.FillRect(12, 48, 296, 66, fb.ColSurface)
		c.DrawRect(12, 48, 296, 66, fb.ColBorder)
		c.DrawTextCentered(160, 64, "No learned machine baselines yet", fb.ColMuted, 1)
		c.DrawTextCentered(160, 80, "Press 4 LRN to store 16D VibNet profile", fb.ColEmerald, 1)
		c.DrawTextCentered(160, 96, "Saved in ~/.config/imu-studio/known_machines", fb.ColMuted, 1)
		a.drawNavBarStyled(c, [5]string{"LRN", "DEL", "FFT", "CLR", "HOME"}, [5]uint16{fb.ColEmerald, 0, fb.ColCyan, 0, 0})
		return
	}

	if a.Machines.Cursor >= len(drifts) {
		a.Machines.Cursor = len(drifts) - 1
	}
	const (
		vis   = 4
		rowH  = 25
		rowY0 = 36
	)
	start := 0
	if a.Machines.Cursor >= vis {
		start = a.Machines.Cursor - vis + 1
	}
	for i := range min(vis, len(drifts)-start) {
		idx := start + i
		d := drifts[idx]
		y := rowY0 + i*rowH
		stCol := driftStatusCol(d.Status)
		bg, bdr := fb.ColSurface, fb.ColBorder
		if idx == a.Machines.Cursor {
			bg, bdr = fb.ColNavActive, stCol
		}
		c.FillRect(6, y, 308, rowH-2, bg)
		c.DrawRect(6, y, 308, rowH-2, bdr)

		prefix := "  "
		if idx == a.Machines.Cursor {
			prefix = "> "
		}
		c.DrawText(10, y+3, truncate(prefix+d.Name, 26), fb.ColFg, 1)
		c.DrawBadge(311-(len(d.Status)*6+3), y+2, d.Status, fb.ColBg, stCol)

		sub := fmt.Sprintf("COS:%4.2f  dRMS:%+5.0f%%  BASE:%.2f->%.2f",
			d.CosineSim, d.RMSDeltaPct, d.BaseRMSMMs, d.LiveRMSMMs)
		c.DrawText(18, y+13, truncate(sub, 48), fb.ColMuted, 1)
	}

	a.drawNavBarStyled(c, [5]string{"LRN", "DEL", "FFT", "CLR", "HOME"}, [5]uint16{fb.ColEmerald, fb.ColRed, fb.ColCyan, fb.ColAmber, 0})
}
