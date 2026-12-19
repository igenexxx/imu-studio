package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/fb"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
	"imu-studio/internal/input"
	"imu-studio/internal/mcpserver"
	"imu-studio/internal/ui"
)

const (
	probeSimTicks = 160
	probeHWTicks  = 45
	probeHWStep   = 10 * time.Millisecond
)

// Options configures imu-studio CLI execution modes and optional DI I/O streams.
type Options struct {
	SimMode    bool
	SimScene   string
	MCPMode    bool
	ProbeMode  bool
	FBPath     string
	ConfigPath string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
}

// Run is the Composition Root wiring config, 6-model .czml suite (Domains 17-22), transport, engine, UI, and MCP.
func Run(ctx context.Context, opts Options) error {
	stdin, stdout := resolveIO(opts)

	cfgPath, cfg, err := loadRuntimeConfig(opts)
	if err != nil {
		return err
	}

	// Enforce Default-Deny MCP Opt-In Invariant before touching IIO hardware or starting background loops.
	if opts.MCPMode {
		if err := mcpserver.CheckOptIn(cfg.MCPEnabled); err != nil {
			return err
		}
	}

	overrideDir, _ := config.ModelsOverrideDir()
	suite, err := imuml.LoadSuite(overrideDir)
	if err != nil {
		return fmt.Errorf("imu-studio: load neural suite: %w", err)
	}

	tr, err := buildTransport(opts)
	if err != nil {
		return err
	}
	defer func() { _ = tr.Close() }()

	eng, exportsDir := buildEngine(tr, suite, cfg)

	if opts.ProbeMode {
		return runProbe(ctx, stdout, tr, eng, suite, cfg)
	}

	eng.Start(ctx)
	defer eng.Stop()

	if opts.MCPMode {
		srv := mcpserver.NewServer(eng, exportsDir)
		return srv.ServeStdio(ctx, stdin, stdout)
	}

	return runInteractiveUI(ctx, opts, eng, cfg, cfgPath)
}

func resolveIO(opts Options) (io.Reader, io.Writer) {
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	return stdin, stdout
}

func loadRuntimeConfig(opts Options) (string, config.Settings, error) {
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultPath()
		if err != nil {
			return "", config.Settings{}, err
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return "", config.Settings{}, err
	}
	return cfgPath, cfg, nil
}

func buildTransport(opts Options) (imudrv.Transport, error) {
	if opts.SimMode {
		scene, _ := imudrv.ParseSimScene(opts.SimScene)
		return imudrv.NewSimTransport(scene), nil
	}
	tr, err := imudrv.NewLinuxIIOTransport()
	if err != nil {
		return nil, fmt.Errorf("imu-studio: open linux IIO sensors: %w", err)
	}
	return tr, nil
}

func buildEngine(tr imudrv.Transport, suite *imuml.Suite, cfg config.Settings) (*imuengine.Engine, string) {
	capDir, _ := config.CapturesDir()
	exportsDir, _ := config.ExportsDir()
	calPath, _ := config.CalibrationPath()
	machinesPath, _ := config.MachinesPath()
	tamperPath, _ := config.TamperLogPath()

	eng := imuengine.NewEngine(
		tr,
		suite,
		imustore.NewCaptureStore(capDir),
		imustore.NewMachineStore(machinesPath),
		imustore.NewTamperLogStore(tamperPath, imustore.MaxLogEntries),
		calPath,
		exportsDir,
		cfg,
	)
	return eng, exportsDir
}

func runProbe(
	ctx context.Context,
	w io.Writer,
	tr imudrv.Transport,
	eng *imuengine.Engine,
	suite *imuml.Suite,
	cfg config.Settings,
) error {
	sensor, sensorErr := eng.SensorInfo(ctx)
	sampleErr := sampleForProbe(ctx, tr, eng)

	snap := eng.Snapshot()
	models := suite.Infos()
	if models == nil {
		models = []imuml.ModelInfo{}
	}

	out := map[string]any{
		"sensor":            sensor,
		"sim_scene":         imudrv.SceneName(snap.SimScene),
		"telemetry":         snap.Telemetry,
		"attitude":          snap.Attitude,
		"vibration_metrics": snap.Vibration.Metrics,
		"magnetic":          snap.Magnetic,
		"model_count":       len(models),
		"models":            models,
		"settings":          cfg,
		"verdict":           snap.Verdict,
		"auto_base_done":    snap.AutoBaseDone,
		"diagnosis":         snap.Diagnosis,
		"blackbox":          snap.BlackBox,
		"pedometer":         snap.Pedometer,
		"tap":               snap.Tap,
		"bio":               snap.Bio,
		"gesture":           snap.Gesture,
	}
	if sensorErr != nil {
		out["sensor_error"] = sensorErr.Error()
	}
	if sampleErr != nil {
		out["sample_error"] = sampleErr.Error()
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func sampleForProbe(ctx context.Context, tr imudrv.Transport, eng *imuengine.Engine) error {
	if tr.IsSim() {
		for range probeSimTicks {
			if err := eng.StepOnce(ctx); err != nil {
				return err
			}
		}
		return nil
	}
	for i := range probeHWTicks {
		if err := eng.StepOnce(ctx); err != nil {
			return err
		}
		if i+1 < probeHWTicks {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(probeHWStep):
			}
		}
	}
	return nil
}

func runInteractiveUI(
	ctx context.Context,
	opts Options,
	eng *imuengine.Engine,
	cfg config.Settings,
	cfgPath string,
) error {
	fbPath := cmp.Or(opts.FBPath, "/dev/fb0")
	if opts.SimMode {
		if _, err := os.Stat(fbPath); err != nil {
			fbPath = ""
		}
	}
	canvas, err := fb.NewCanvas(fbPath)
	if err != nil {
		return fmt.Errorf("imu-studio: open framebuffer %s: %w", fbPath, err)
	}
	defer func() { _ = canvas.Close() }()

	keys := input.StartEvdevReader()
	defer func() { _ = keys.Close() }()

	app := ui.NewApp(eng, canvas, keys, cfg, cfgPath)
	return app.Run(ctx)
}
