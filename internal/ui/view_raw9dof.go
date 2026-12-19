package ui

import (
	"context"
	"fmt"
	"strings"

	"imu-studio/internal/fb"
	"imu-studio/internal/input"
)

func (a *App) handleRaw9DoFKey(ctx context.Context, k input.KeyAction) {
	switch k {
	case input.KeySoft4, input.KeyEnter:
		if a.engine != nil {
			if _, err := a.engine.CalibrateGyroBias(ctx); err != nil {
				a.showToast("Gyro bias err: "+truncate(err.Error(), 18), fb.ColRed)
			} else {
				a.RefreshSnapshot()
				a.showToast("Gyro bias calibrated (40 samples)", fb.ColEmerald)
			}
		}
	case input.KeySoft5:
		if a.engine != nil {
			_ = a.engine.TareAttitude()
			a.RefreshSnapshot()
			a.showToast("Attitude tared", fb.ColCyan)
		}
	case input.KeySoft6:
		a.cycleMountPreset()
	case input.KeySoft7:
		a.saveSnapshotToast("raw9dof", "Raw 9-DoF telemetry dump")
	case input.KeySoft8:
		a.SetTab(TabHome)
	}
}

func (a *App) drawRaw9DoF(c *fb.Canvas) {
	tel := a.snap.Telemetry
	q := a.snap.Attitude.Q
	ped := a.snap.Pedometer

	baseTag := "WARM"
	if a.snap.Magnetic.Calibrated {
		baseTag = "CAL"
	} else if a.snap.AutoBaseDone {
		baseTag = "OK"
	}
	bbTag := "OFF"
	if a.snap.BlackBox.Phase == "POST_CAPTURE" {
		bbTag = "REC"
	} else if a.snap.BlackBox.AutoEnabled {
		bbTag = "ON"
	}

	rows := [6]struct {
		lbl string
		val string
		col uint16
	}{
		{"ACC (g)", fmt.Sprintf("X:%+6.3f  Y:%+6.3f  Z:%+6.3f", tel.AccelG[0], tel.AccelG[1], tel.AccelG[2]), fb.ColCyan},
		{"GYR (ds)", fmt.Sprintf("X:%+6.1f  Y:%+6.1f  Z:%+6.1f", tel.GyroDegS[0], tel.GyroDegS[1], tel.GyroDegS[2]), fb.ColEmerald},
		{"MAG (uT)", fmt.Sprintf("X:%+6.1f  Y:%+6.1f  Z:%+6.1f", tel.MagUT[0], tel.MagUT[1], tel.MagUT[2]), fb.ColAmber},
		{"QUAT", fmt.Sprintf("W:%+.2f X:%+.2f Y:%+.2f Z:%+.2f", q.W, q.X, q.Y, q.Z), fb.ColMagenta},
		{"THERMAL", fmt.Sprintf("IMU:%4.1fC BRD:%4.1fC %4.0fmV %3.0fHz", tel.IMUTempC, tel.BoardTempC, tel.RailMV, tel.AchievedHz), fb.ColFg},
		{"PED/SYS", fmt.Sprintf("STP:%d %.0fspm %d%% B:%s BB:%s %s", ped.Steps, ped.CadenceSPM, ped.SymmetryPct, baseTag, bbTag, shortMount(a.Set.Settings.MountPreset)), fb.ColEmerald},
	}

	const (
		rowH  = 20
		rowY0 = 20
	)
	for i, r := range rows {
		y := rowY0 + i*rowH
		c.FillRect(6, y, 308, rowH-2, fb.ColSurface)
		c.DrawRect(6, y, 308, rowH-2, fb.ColBorder)
		c.DrawText(10, y+5, r.lbl, fb.ColMuted, 1)
		c.DrawText(64, y+5, truncate(r.val, 40), r.col, 1)
	}

	a.drawNavBarStyled(
		c,
		[5]string{"BIAS", "TARE", "MNT", "SAVE", "HOME"},
		[5]uint16{fb.ColEmerald, fb.ColCyan, 0, 0, 0},
	)
}

func shortMount(preset string) string {
	switch strings.ToLower(preset) {
	case "flat":
		return "FLAT"
	case "portrait":
		return "PORT"
	default:
		return "LAND"
	}
}
