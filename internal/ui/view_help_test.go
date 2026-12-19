package ui

import (
	"context"
	"testing"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imustore"
	"imu-studio/internal/input"
)

func TestContextAwareHelpAllScreensAndBounds(t *testing.T) {
	h := newTestHarness(t, imudrv.SceneFanImbalance)
	ctx := context.Background()
	app := h.app

	// Seed a saved capture so Saved Action Sheet and Replay Viewer can be opened cleanly.
	_, _ = h.eng.SaveCapture("help_test_cap", "test notes")
	app.reloadSaved()

	setupCases := []struct {
		name      string
		setup     func()
		wantTitle string
	}{
		{"home simple", func() {
			app.Set.Settings.ExpertMode = false
			app.SetTab(TabHome)
		}, "HOME MENU"},
		{"home expert", func() {
			app.Set.Settings.ExpertMode = true
			app.SetTab(TabHome)
		}, "HOME MENU"},
		{"missions menu", func() {
			app.SetTab(TabMissions)
			app.setMissionStage(StageMenu)
		}, "QUICK MISSIONS"},
		{"missions ready", func() {
			app.SetTab(TabMissions)
			app.openMissionReady(MissionMachineCheck)
		}, "MISSION READY (1/3)"},
		{"missions running timed", func() {
			app.SetTab(TabMissions)
			app.startMission(ctx, MissionMachineCheck)
		}, "MISSION RUNNING (2/3)"},
		{"missions running compass cal", func() {
			app.SetTab(TabMissions)
			app.startMission(ctx, MissionCompassCal)
		}, "COMPASS CAL (2/3)"},
		{"missions naming", func() {
			app.SetTab(TabMissions)
			app.setMissionStage(StageNaming)
		}, "NAME BASELINE (2/3)"},
		{"missions done", func() {
			app.SetTab(TabMissions)
			app.setMissionStage(StageDone)
		}, "MISSION RESULT (3/3)"},
		{"horizon artificial", func() {
			app.Horizon.View = HorizonArtificial
			app.SetTab(TabHorizon)
		}, "3D HORIZON (HORIZ)"},
		{"horizon cube", func() {
			app.Horizon.View = HorizonCube
			app.SetTab(TabHorizon)
		}, "3D HORIZON (CUBE)"},
		{"magnet", func() {
			app.SetTab(TabMagnet)
		}, "METAL & MAGNET FINDER"},
		{"vib fft spectrum", func() {
			app.Vib.View = VibViewSpectrum
			app.SetTab(TabVibFFT)
		}, "VIBRATION FFT (FFT)"},
		{"vib fft waterfall", func() {
			app.Vib.View = VibViewWaterfall
			app.SetTab(TabVibFFT)
		}, "VIBRATION FFT (FALL)"},
		{"compass idle", func() {
			app.snap.Magnetic.CalActive = false
			app.SetTab(TabCompass)
		}, "3D TILT COMPASS"},
		{"compass cal active", func() {
			app.SetTab(TabCompass)
			app.snap.Magnetic.CalActive = true
		}, "3D TILT COMPASS"},
		{"saved list", func() {
			app.SetTab(TabSaved)
		}, "SAVED & CSV EXPORTS"},
		{"saved action sheet", func() {
			app.SetTab(TabSaved)
			app.Saved.ActionOpen = true
		}, "SAVED ACTION SHEET"},
		{"saved replay", func() {
			app.SetTab(TabSaved)
			app.openSavedReplay(imustore.CaptureRecord{Name: "help_test_cap.imujson", ISOGrade: "A"})
		}, "SAVED REPLAY VIEWER"},
		{"settings simple", func() {
			app.Set.Settings.ExpertMode = false
			app.SetTab(TabSettings)
		}, "SETTINGS (SIMPLE)"},
		{"settings expert", func() {
			app.Set.Settings.ExpertMode = true
			app.SetTab(TabSettings)
		}, "SETTINGS (EXPERT)"},
		{"seismo safe", func() {
			app.SetTab(TabSeismo)
			app.snap.Tamper.Armed = false
		}, "SEISMO & TAMPER GUARD"},
		{"seismo armed", func() {
			app.SetTab(TabSeismo)
			app.snap.Tamper.Armed = true
		}, "SEISMO & TAMPER GUARD"},
		{"shaper single", func() {
			app.Shaper.DualMode = false
			app.SetTab(TabShaper)
		}, "3D-PRINTER INPUT SHAPER"},
		{"shaper dual", func() {
			app.Shaper.DualMode = true
			app.SetTab(TabShaper)
		}, "INPUT SHAPER (DUAL X+Y)"},
		{"gforce", func() {
			app.SetTab(TabGForce)
		}, "G-FORCE DYNO & DROPS"},
		{"machines", func() {
			app.SetTab(TabMachines)
		}, "MACHINE BASELINE DRIFT"},
		{"raw9dof", func() {
			app.SetTab(TabRaw9DoF)
		}, "RAW 9-DOF & THERMAL"},
		{"knock", func() {
			app.SetTab(TabKnock)
		}, "SECRET KNOCK RHYTHM"},
		{"tap inspect", func() {
			app.SetTab(TabTapInspect)
		}, "WALL & TAP X-RAY"},
		{"bio sense bcg", func() {
			app.Bio.View = BioViewBCG
			app.SetTab(TabBioSense)
		}, "BIO & TREMOR (BCG)"},
		{"bio sense keys", func() {
			app.Bio.View = BioViewKeystroke
			app.SetTab(TabBioSense)
		}, "BIO & TREMOR (KEYS)"},
		{"gesture idle", func() {
			app.SetTab(TabGesture)
			app.snap.Gesture.Recording = false
		}, "3D MAGIC WAND"},
		{"gesture recording", func() {
			app.SetTab(TabGesture)
			app.snap.Gesture.Recording = true
		}, "3D MAGIC WAND"},
	}

	for _, tc := range setupCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup()
			sh := app.ActiveScreenHelp()
			if sh.ScreenTitle != tc.wantTitle {
				t.Fatalf("ScreenTitle = %q, want %q", sh.ScreenTitle, tc.wantTitle)
			}
			if sh.Summary[0] == "" {
				t.Fatalf("Summary[0] must not be empty")
			}
			if len(sh.Summary[0]) > helpSummaryMaxCh || len(sh.Summary[1]) > helpSummaryMaxCh {
				t.Fatalf("summary line exceeds %d chars: %q / %q", helpSummaryMaxCh, sh.Summary[0], sh.Summary[1])
			}
			if len(sh.Keys) == 0 {
				t.Fatalf("Keys must not be empty")
			}
			for _, k := range sh.Keys {
				if k.Key == "" || len(k.Key) > 7 {
					t.Fatalf("keycap label %q must be 1..7 chars", k.Key)
				}
				if k.Desc == "" || len(k.Desc) > helpDescMaxCh {
					t.Fatalf("key desc %q must be 1..%d chars", k.Desc, helpDescMaxCh)
				}
			}

			// Open Help, render every page without panic, test wrap, and close on Back and Help.
			app.HandleKey(ctx, input.KeyH)
			if !app.Chrome.HelpOpen || app.Chrome.HelpPage != 0 {
				t.Fatalf("expected HelpOpen=true HelpPage=0, got open=%v page=%d", app.Chrome.HelpOpen, app.Chrome.HelpPage)
			}
			pages := sh.PageCount()
			for p := range pages {
				if app.Chrome.HelpPage != p {
					t.Fatalf("HelpPage = %d, want %d", app.Chrome.HelpPage, p)
				}
				app.Render(h.canvas)
				if pages > 1 {
					app.HandleKey(ctx, input.KeyRight)
				}
			}
			if pages > 1 && app.Chrome.HelpPage != 0 {
				t.Fatalf("expected HelpPage wrap back to 0, got %d", app.Chrome.HelpPage)
			}
			if pages > 1 {
				app.HandleKey(ctx, input.KeyLeft)
				if app.Chrome.HelpPage != pages-1 {
					t.Fatalf("expected KeyLeft wrap to %d, got %d", pages-1, app.Chrome.HelpPage)
				}
			}
			app.HandleKey(ctx, input.KeyBack)
			if app.Chrome.HelpOpen {
				t.Fatalf("expected KeyBack to close Help modal")
			}

			// Also verify KeyH toggles Help closed cleanly.
			app.HandleKey(ctx, input.KeyH)
			if !app.Chrome.HelpOpen {
				t.Fatalf("expected KeyH to open Help modal")
			}
			app.HandleKey(ctx, input.KeyH)
			if app.Chrome.HelpOpen {
				t.Fatalf("expected KeyH to close Help modal")
			}
		})
	}
}
