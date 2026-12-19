package main

import (
	"context"

	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/ui"
)

type shotSpec struct {
	name  string
	setup func()
}

func v03Shots(ctx context.Context, eng *imuengine.Engine, app *ui.App, pump func(int)) []shotSpec {
	return []shotSpec{
		{"tap_inspect", func() {
			eng.SetTamperArmed(false)
			_ = eng.ClearSurfaces()
			eng.ResetTap()
			eng.SetSimScene(imudrv.SceneTapHollowWall)
			for range 260 {
				_ = eng.StepOnce(ctx)
				if s := eng.Snapshot(); s.Tap.HasTap && s.Tap.StudDetected {
					break
				}
			}
			_, _ = eng.EnrollSurface("Good_Tile")
			for range 150 {
				_ = eng.StepOnce(ctx)
				if s := eng.Snapshot(); s.Tap.HasTap && s.Tap.StudDetected && s.Tap.BestSurfaceName != "" {
					break
				}
			}
			app.Set.Settings.ExpertMode = true
			app.SetTab(ui.TabTapInspect)
		}},
		{"bio_sense", func() {
			eng.SetTamperArmed(false)
			eng.ResetBio()
			eng.SetSimScene(imudrv.SceneBioChestPulse)
			pump(650)
			app.Set.Settings.ExpertMode = true
			app.Bio.View = ui.BioViewBCG
			app.SetTab(ui.TabBioSense)
		}},
		{"gesture_wand", func() {
			eng.SetTamperArmed(false)
			_ = eng.ClearCustomGestures()
			eng.SetSimScene(imudrv.SceneGestureCircle)
			pump(25)
			eng.StartGestureCapture()
			pump(115)
			_ = eng.FinishGestureCapture()
			app.Set.Settings.ExpertMode = true
			app.SetTab(ui.TabGesture)
		}},
	}
}
