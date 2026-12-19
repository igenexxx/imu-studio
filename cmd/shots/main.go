package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
	"imu-studio/internal/input"
	"imu-studio/internal/ui"
)

type shotTransport struct {
	*imudrv.SimTransport
	pulseG      float32
	stepG       float32
	magOverride bool
	magVec      [3]float32
}

func (s *shotTransport) ReadSample(ctx context.Context) (imudrv.RawSample, error) {
	raw, err := s.SimTransport.ReadSample(ctx)
	if err != nil {
		return raw, err
	}
	if s.pulseG != 0 {
		raw.AccelMS2[1] += s.pulseG * imudrv.GravityMS2
	}
	if s.stepG != 0 {
		raw.AccelMS2[0] -= s.stepG * imudrv.GravityMS2
	}
	if s.magOverride {
		raw.MagUT = s.magVec
	}
	return raw, nil
}

func main() {
	outDir := flag.String("out", "assets/screenshots", "Output directory for 19 320x170 screenshots")
	iconPath := flag.String("icon", "assets/images/imu-studio-icon.png", "Output path for 256x256 icon PNG")
	flag.Parse()
	if err := run(*outDir, *iconPath); err != nil {
		fmt.Fprintf(os.Stderr, "shots: %v\n", err)
		os.Exit(1)
	}
}

func run(outDir, iconPath string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if iconPath != "" {
		if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
			return err
		}
		if err := writeIcon(iconPath); err != nil {
			return err
		}
		fmt.Printf("wrote %s\n", iconPath)
	}
	suite, err := imuml.LoadSuite("")
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "imu-studio-shots-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	calPath := filepath.Join(tmp, "calibration.json")
	cal := imustore.DefaultCalibrationFile()
	cal.Mag = imudsp.MagCalibration{
		SoftIron: [3]float32{1, 1, 1}, EarthNormUT: 48.0, BaseDipDeg: 62.0, Calibrated: true, QualityPct: 96,
	}
	_ = imustore.SaveCalibration(calPath, cal)

	tr := &shotTransport{SimTransport: imudrv.NewSimTransport(imudrv.SceneQuietDesk)}
	cfg := config.DefaultSettings()
	eng := imuengine.NewEngine(
		tr, suite,
		imustore.NewCaptureStore(filepath.Join(tmp, "captures")),
		imustore.NewMachineStore(filepath.Join(tmp, "known_machines.json")),
		imustore.NewTamperLogStore(filepath.Join(tmp, "tamper_log.jsonl"), 50),
		calPath, filepath.Join(tmp, "exports"), cfg,
	)
	canvas, err := fb.NewCanvas("")
	if err != nil {
		return err
	}
	app := ui.NewApp(eng, canvas, nil, cfg, filepath.Join(tmp, "config.json"))
	ctx := context.Background()
	pump := func(n int) {
		for range n {
			_ = eng.StepOnce(ctx)
		}
	}

	shots := []shotSpec{
		{"home", func() {
			eng.SetTamperArmed(false)
			eng.SetSimScene(imudrv.SceneQuietDesk)
			pump(180)
			_ = eng.TareAttitude()
			pump(16)
			app.Set.Settings.ExpertMode = false
			app.Home.Cursor = 0
			app.SetTab(ui.TabHome)
		}},
		{"missions", func() {
			eng.SetSimScene(imudrv.SceneFanImbalance)
			pump(200)
			app.Set.Settings.ExpertMode = false
			app.SetTab(ui.TabMissions)
			app.Missions.Cursor = int(ui.MissionMachineCheck)
			app.HandleKey(ctx, input.KeyEnter) // StageReady
			app.HandleKey(ctx, input.KeyEnter) // StageRunning
			app.HandleKey(ctx, input.KeySoft5) // NOW -> StageDone
		}},
		{"compass_cal", func() {
			eng.SetSimScene(imudrv.SceneQuietDesk)
			app.Set.Settings.ExpertMode = false
			app.SetTab(ui.TabMissions)
			app.HandleKey(ctx, input.KeySoft8) // unwind to StageMenu
			app.Missions.Cursor = int(ui.MissionCompassCal)
			app.HandleKey(ctx, input.KeyEnter) // StageReady
			app.HandleKey(ctx, input.KeyEnter) // StageRunning (StartMagCal)
			pumpCompassOctants(ctx, eng, tr)
		}},
		{"horizon", func() {
			_, _ = eng.FinishMagCal()
			_ = eng.ClearAttitudeTare()
			eng.SetSimScene(imudrv.SceneCarGForce)
			pump(145)
			app.Set.Settings.ExpertMode = false
			app.Horizon.View = ui.HorizonArtificial
			app.SetTab(ui.TabHorizon)
		}},
		{"horizon_cube", func() {
			_ = eng.ClearAttitudeTare()
			eng.ResetPedometer()
			eng.SetSimScene(imudrv.SceneQuietDesk)
			pumpWalkingSteps(ctx, eng, tr, 10)
			eng.SetSimScene(imudrv.SceneCarGForce)
			pump(145)
			app.Set.Settings.ExpertMode = false
			app.Horizon.View = ui.HorizonCube
			app.SetTab(ui.TabHorizon)
		}},
		{"magnet", func() {
			eng.SetSimScene(imudrv.SceneHiddenMagnet)
			eng.ClearMagneticTare()
			for range 450 {
				_ = eng.StepOnce(ctx)
				if s := eng.Snapshot(); len(s.Magnetic.History) >= 28 && s.Magnetic.DeltaNormUT >= 110.0 {
					break
				}
			}
			app.Set.Settings.ExpertMode = false
			app.SetTab(ui.TabMagnet)
		}},
		{"vib_fft", func() {
			eng.SetSimScene(imudrv.SceneFanImbalance)
			pump(150)
			eng.ResetPeakHold()
			eng.SetPeakHold(true)
			pump(110)
			app.Set.Settings.ExpertMode = false
			app.Vib.Axis, app.Vib.View = ui.VibAxisMag, ui.VibViewSpectrum
			app.SetTab(ui.TabVibFFT)
		}},
		{"compass", func() {
			eng.SetSimScene(imudrv.SceneQuietDesk)
			app.Set.Settings.DeclinationDeg = 14.0
			eng.UpdateSettings(app.Set.Settings)
			pump(140)
			app.Set.Settings.ExpertMode = false
			app.SetTab(ui.TabCompass)
		}},
		{"seismo", func() {
			eng.SetSimScene(imudrv.SceneTamperPickup)
			_ = eng.ClearTamperEvents()
			eng.SetTamperArmed(true)
			for range 700 {
				_ = eng.StepOnce(ctx)
				if s := eng.Snapshot(); len(s.Tamper.Events) > 0 && s.Tamper.ML.TamperRisk >= 0.65 {
					pump(35)
					break
				}
			}
			app.Set.Settings.ExpertMode = true
			app.SetTab(ui.TabSeismo)
		}},
		{"shaper", func() {
			eng.SetTamperArmed(false)
			eng.SetSimScene(imudrv.ScenePrinterResonance)
			pump(240)
			app.Set.Settings.ExpertMode = true
			app.Shaper.DualMode, app.Shaper.AxisIdx = false, 1
			app.SetTab(ui.TabShaper)
		}},
		{"shaper_dual", func() {
			eng.SetTamperArmed(false)
			eng.SetSimScene(imudrv.ScenePrinterResonance)
			pump(220)
			eng.ClearDualShaper()
			eng.RecordShaperAxis("X")
			pump(35)
			eng.RecordShaperAxis("Y")
			eng.ProbeMoonraker(ctx, config.DefaultMoonrakerPreset)
			app.Set.Settings.ExpertMode = true
			app.Shaper.DualMode = true
			app.SetTab(ui.TabShaper)
		}},
		{"gforce", func() {
			eng.SetSimScene(imudrv.SceneCarGForce)
			eng.ResetGForce()
			pump(160)
			tr.pulseG = 1.85
			pump(3)
			tr.pulseG = 0
			pump(55)
			app.Set.Settings.ExpertMode = true
			app.GForce.Scale2G = false
			app.SetTab(ui.TabGForce)
		}},
		{"machines", func() {
			_ = eng.ClearMachines()
			eng.SetSimScene(imudrv.ScenePrinterResonance)
			pump(180)
			_, _ = eng.LearnMachine("K1C_CoreXY")
			eng.SetSimScene(imudrv.SceneQuietDesk)
			pump(180)
			_, _ = eng.LearnMachine("Desk_Quiet")
			eng.SetSimScene(imudrv.SceneFanImbalance)
			pump(180)
			_, _ = eng.LearnMachine("Server_Fan")
			pump(20)
			app.Set.Settings.ExpertMode = true
			app.Machines.Cursor = 0
			app.SetTab(ui.TabMachines)
		}},
		{"raw9dof", func() {
			eng.SetSimScene(imudrv.SceneQuietDesk)
			pump(120)
			app.Set.Settings.ExpertMode = true
			app.SetTab(ui.TabRaw9DoF)
		}},
		{"knock", func() {
			eng.SetSimScene(imudrv.SceneQuietDesk)
			pump(20)
			eng.StartKnockEnroll()
			pumpKnockSequence(ctx, eng, tr, []int{28, 16, 28})
			pumpKnockSequence(ctx, eng, tr, []int{28, 16, 28})
			app.Set.Settings.ExpertMode = true
			app.SetTab(ui.TabKnock)
		}},
		{"saved_replay", func() {
			eng.SetSimScene(imudrv.ScenePrinterResonance)
			pump(240)
			_, _ = eng.SaveCapture("k1c_corexy_sweep", "CoreXY 38Hz belt resonance")
			app.Set.Settings.ExpertMode = false
			app.SetTab(ui.TabSaved)
			for i, it := range app.Saved.Items {
				if strings.HasPrefix(it.Name, "k1c_corexy_sweep") {
					app.Saved.Cursor = i
					break
				}
			}
			app.HandleKey(ctx, input.KeyEnter) // Action Sheet
			app.HandleKey(ctx, input.KeyEnter) // Interactive Replay (FFT)
		}},
	}
	shots = append(shots, v03Shots(ctx, eng, app, pump)...)

	for _, sh := range shots {
		sh.setup()
		app.RefreshSnapshot()
		app.Chrome.ToastTicks = 0
		app.Render(canvas)
		p := filepath.Join(outDir, sh.name+".png")
		if err := canvas.SavePNG(p, 1); err != nil {
			return err
		}
		fmt.Printf("wrote %s\n", p)
	}
	return nil
}

func pumpCompassOctants(ctx context.Context, eng *imuengine.Engine, tr *shotTransport) {
	tr.magOverride = true
	defer func() { tr.magOverride = false }()
	hold := func(v [3]float32) {
		tr.magVec = v
		for range 12 {
			_ = eng.StepOnce(ctx)
		}
	}
	// Magnetometer samples at 10 Hz (every ~10 ticks); hold each vector 12 ticks.
	for _, v := range [][3]float32{{35, 35, 35}, {-35, -35, -35}, {35, -35, 35}, {-35, 35, -35}, {35, 35, -35}, {-35, -35, 35}} {
		hold(v)
	}
	sixOcts := [][3]float32{{34, 34, 34}, {-34, 34, 34}, {34, -34, 34}, {-34, -34, 34}, {34, 34, -34}, {-34, 34, -34}}
	for range 8 {
		for _, v := range sixOcts {
			hold(v)
		}
	}
}

func pumpWalkingSteps(ctx context.Context, eng *imuengine.Engine, tr *shotTransport, steps int) {
	defer func() { tr.stepG = 0 }()
	for i := range steps * 55 {
		tr.stepG = float32(0.45 * math.Sin(2.0*math.Pi*float64(i%55)/55.0))
		_ = eng.StepOnce(ctx)
	}
}

func pumpKnockSequence(ctx context.Context, eng *imuengine.Engine, tr *shotTransport, gapsTicks []int) {
	tap := func() {
		tr.pulseG = 0.85
		_ = eng.StepOnce(ctx)
		tr.pulseG = 0
		_ = eng.StepOnce(ctx)
	}
	tap()
	for _, g := range gapsTicks {
		for range g {
			_ = eng.StepOnce(ctx)
		}
		tap()
	}
	for range 130 {
		_ = eng.StepOnce(ctx)
	}
}
