package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"imu-studio/internal/config"
	"imu-studio/internal/imudrv"
	"imu-studio/internal/imuengine"
	"imu-studio/internal/imuml"
)

func (s *Server) registerSenseTools() {
	s.handlers["imu_status"] = s.toolStatus
	s.handlers["imu_read_9dof"] = s.toolRead9DoF
	s.handlers["imu_attitude_snapshot"] = s.toolAttitudeSnapshot
	s.handlers["imu_compass_read"] = s.toolCompassRead
	s.handlers["imu_tare_attitude"] = s.toolTareAttitude
	s.handlers["imu_mount_set"] = s.toolMountSet
}

func (s *Server) toolStatus(ctx context.Context, _ json.RawMessage) (any, error) {
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	sensor, serr := s.engine.SensorInfo(ctx)
	if serr != nil {
		sensor = snap.Sensor
	}
	cfg := s.engine.Settings()
	models := s.engine.ModelsInfo()
	if models == nil {
		models = []imuml.ModelInfo{}
	}
	bias := snap.Calibration.GyroBias
	gyroBiasSet := bias[0] != 0 || bias[1] != 0 || bias[2] != 0
	attitudeTared := snap.Calibration.TareRoll != 0 || snap.Calibration.TarePitch != 0

	return map[string]any{
		"sensor":       sensor,
		"achieved_hz":  snap.Telemetry.AchievedHz,
		"mount_preset": cfg.MountPreset,
		"calibration_flags": map[string]any{
			"mag_calibrated":  snap.Magnetic.Calibrated,
			"mag_quality_pct": snap.Magnetic.CalQualityPct,
			"mag_tared":       snap.Magnetic.Tared,
			"gyro_bias_set":   gyroBiasSet,
			"attitude_tared":  attitudeTared,
		},
		"models":         models,
		"settings":       cfg,
		"verdict":        snap.Verdict,
		"auto_base_done": snap.AutoBaseDone,
		"diagnosis":      snap.Diagnosis,
		"blackbox":       snap.BlackBox,
		"pedometer":      snap.Pedometer,
		"is_sim":         sensor.IsSim,
		"sim_scene":      imudrv.SceneName(snap.SimScene),
	}, nil
}

func (s *Server) toolRead9DoF(ctx context.Context, _ json.RawMessage) (any, error) {
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	t := snap.Telemetry
	return map[string]any{
		"timestamp":       t.Timestamp,
		"achieved_hz":     t.AchievedHz,
		"mount_preset":    s.engine.Settings().MountPreset,
		"accel_g":         t.AccelG,
		"dyn_accel_g":     t.DynAccelG,
		"gyro_degs":       t.GyroDegS,
		"gyro_rads":       t.GyroRadS,
		"mag_ut":          t.MagUT,
		"mag_norm_ut":     t.MagNormUT,
		"imu_temp_c":      t.IMUTempC,
		"board_temp_c":    t.BoardTempC,
		"rail_mv":         t.RailMV,
		"earth_base_ut":   t.EarthBaseUT,
		"field_distorted": snap.Attitude.FieldDistorted,
	}, nil
}

func (s *Server) toolAttitudeSnapshot(ctx context.Context, _ json.RawMessage) (any, error) {
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	q := snap.Attitude.Q
	e := snap.Attitude.Euler
	return map[string]any{
		"quaternion": map[string]float32{
			"w": q.W, "x": q.X, "y": q.Y, "z": q.Z,
		},
		"euler": map[string]float32{
			"roll_deg":  e.RollDeg,
			"pitch_deg": e.PitchDeg,
			"yaw_deg":   e.YawDeg,
		},
		"level_locked":   snap.Attitude.LevelLocked,
		"mount_preset":   s.engine.Settings().MountPreset,
		"tare_roll_deg":  snap.Calibration.TareRoll,
		"tare_pitch_deg": snap.Calibration.TarePitch,
		"tared":          snap.Calibration.TareRoll != 0 || snap.Calibration.TarePitch != 0,
	}, nil
}

func (s *Server) toolCompassRead(ctx context.Context, _ json.RawMessage) (any, error) {
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	att := snap.Attitude
	cfg := s.engine.Settings()
	return map[string]any{
		"mag_heading_deg":  att.MagHeadingDeg,
		"true_heading_deg": att.TrueHeadingDeg,
		"cardinal":         imuengine.FormatHeadingCardinal(att.TrueHeadingDeg),
		"dip_deg":          att.DipDeg,
		"declination_deg":  cfg.DeclinationDeg,
		"field_distorted":  att.FieldDistorted,
		"calibrated":       snap.Magnetic.Calibrated,
		"cal_quality_pct":  snap.Magnetic.CalQualityPct,
		"norm_ut":          snap.Magnetic.NormUT,
	}, nil
}

func (s *Server) toolTareAttitude(ctx context.Context, _ json.RawMessage) (any, error) {
	if _, err := s.ensureTelemetry(ctx); err != nil {
		return nil, err
	}
	if err := s.engine.TareAttitude(); err != nil {
		return nil, err
	}
	snap := s.engine.Snapshot()
	return map[string]any{
		"tared":          true,
		"tare_roll_deg":  snap.Calibration.TareRoll,
		"tare_pitch_deg": snap.Calibration.TarePitch,
		"euler": map[string]float32{
			"roll_deg":  snap.Attitude.Euler.RollDeg,
			"pitch_deg": snap.Attitude.Euler.PitchDeg,
			"yaw_deg":   snap.Attitude.Euler.YawDeg,
		},
		"level_locked": snap.Attitude.LevelLocked,
	}, nil
}

func (s *Server) toolMountSet(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Preset string `json:"preset"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	canonical, ok := parseMountPreset(args.Preset)
	if !ok {
		return nil, fmt.Errorf("invalid mount preset %q: expected landscape | flat | portrait (or aliases vertical | printer_x | printer_y)", args.Preset)
	}
	s.engine.SetMountPreset(canonical)
	return map[string]any{
		"mount_preset": s.engine.Settings().MountPreset,
		"requested":    strings.TrimSpace(args.Preset),
	}, nil
}

func parseMountPreset(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case config.MountLandscape, "printer_x", "printer-x":
		return config.MountLandscape, true
	case config.MountFlat, "printer_y", "printer-y":
		return config.MountFlat, true
	case config.MountPortrait, "vertical":
		return config.MountPortrait, true
	default:
		return "", false
	}
}
