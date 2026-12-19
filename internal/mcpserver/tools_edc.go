package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"imu-studio/internal/config"
	"imu-studio/internal/imustore"
)

const (
	defaultTamperEventLimit = 25
	sensPresetLow           = float32(0.6)
	sensPresetMedium        = float32(1.0)
	sensPresetHigh          = float32(1.8)
)

func (s *Server) registerEDCTools() {
	s.handlers["imu_mag_scan"] = s.toolMagScan
	s.handlers["imu_mag_tare"] = s.toolMagTare
	s.handlers["imu_tamper_status"] = s.toolTamperStatus
	s.handlers["imu_tamper_arm"] = s.toolTamperArm
	s.handlers["imu_gforce_status"] = s.toolGForceStatus
	s.handlers["imu_knock_status"] = s.toolKnockStatus
}

func (s *Server) toolMagScan(ctx context.Context, _ json.RawMessage) (any, error) {
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	m := snap.Magnetic
	return map[string]any{
		"mag_ut":          snap.Telemetry.MagUT,
		"mag_delta_ut":    snap.Telemetry.MagDeltaUT,
		"norm_ut":         m.NormUT,
		"delta_norm_ut":   m.DeltaNormUT,
		"earth_base_ut":   m.EarthBaseUT,
		"dip_deg":         snap.Attitude.DipDeg,
		"tared":           m.Tared,
		"calibrated":      m.Calibrated,
		"cal_quality_pct": m.CalQualityPct,
		"field_distorted": m.FieldDistorted,
		"anomaly":         m.Anomaly,
		"anomaly_z":       m.Anomaly.AnomalyZ,
		"is_anomaly":      m.Anomaly.IsAnomaly,
		"fault_reason":    m.Anomaly.FaultReason,
	}, nil
}

func (s *Server) toolMagTare(ctx context.Context, _ json.RawMessage) (any, error) {
	if _, err := s.ensureTelemetry(ctx); err != nil {
		return nil, err
	}
	s.engine.TareMagnetic()
	snap := s.engine.Snapshot()
	return map[string]any{
		"tared":            snap.Magnetic.Tared,
		"reference_mag_ut": snap.Telemetry.MagUT,
		"delta_norm_ut":    snap.Magnetic.DeltaNormUT,
	}, nil
}

func (s *Server) toolTamperStatus(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Limit int `json:"limit"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit <= 0 {
		limit = defaultTamperEventLimit
	}
	if limit > imustore.MaxLogEntries {
		limit = imustore.MaxLogEntries
	}
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	cfg := s.engine.Settings()
	events := s.engine.ListTamperEvents(limit)
	if events == nil {
		events = []imustore.TamperEvent{}
	}
	return map[string]any{
		"armed":             snap.Tamper.Armed,
		"silent_mode":       !cfg.TamperSound,
		"sensitivity":       cfg.TamperSensitivity,
		"sta_lta":           snap.Tamper.STALTA,
		"sta_lta_triggered": snap.Tamper.STALTATriggered,
		"peak_dyn_g":        snap.Tamper.PeakDynG,
		"ml":                snap.Tamper.ML,
		"event_count":       len(events),
		"events":            events,
	}, nil
}

func (s *Server) toolTamperArm(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Armed       *bool           `json:"armed"`
		Sensitivity json.RawMessage `json:"sensitivity"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Armed == nil {
		return nil, fmt.Errorf("armed (boolean) is required")
	}
	if trimmed := bytes.TrimSpace(args.Sensitivity); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		sens, err := parseTamperSensitivity(trimmed)
		if err != nil {
			return nil, err
		}
		cfg := s.engine.Settings()
		cfg.TamperSensitivity = sens
		s.engine.UpdateSettings(cfg)
	}
	s.engine.SetTamperArmed(*args.Armed)
	cfg := s.engine.Settings()
	return map[string]any{
		"armed":       s.engine.Snapshot().Tamper.Armed,
		"sensitivity": cfg.TamperSensitivity,
		"silent_mode": !cfg.TamperSound,
	}, nil
}

func parseTamperSensitivity(raw []byte) (float32, error) {
	var label string
	if err := json.Unmarshal(raw, &label); err == nil {
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "low":
			return sensPresetLow, nil
		case "medium", "med", "normal":
			return sensPresetMedium, nil
		case "high":
			return sensPresetHigh, nil
		default:
			return 0, fmt.Errorf("invalid sensitivity preset %q: expected low | medium | high or number in [%.1f..%.1f]",
				label, config.MinTamperSensitivity, config.MaxTamperSensitivity)
		}
	}
	var num float64
	if err := json.Unmarshal(raw, &num); err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
		return 0, fmt.Errorf("invalid sensitivity value: expected low | medium | high or number in [%.1f..%.1f]",
			config.MinTamperSensitivity, config.MaxTamperSensitivity)
	}
	if num < float64(config.MinTamperSensitivity) || num > float64(config.MaxTamperSensitivity) {
		return 0, fmt.Errorf("sensitivity %.2f out of range [%.1f..%.1f]",
			num, config.MinTamperSensitivity, config.MaxTamperSensitivity)
	}
	return float32(num), nil
}

func (s *Server) toolGForceStatus(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}
	switch action {
	case "status":
		if _, err := s.ensureTelemetry(ctx); err != nil {
			return nil, err
		}
	case "reset":
		s.engine.ResetGForce()
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | reset", args.Action)
	}
	gf := s.engine.Snapshot().GForce
	return map[string]any{
		"action":      action,
		"lat_g":       gf.LatG,
		"long_g":      gf.LongG,
		"total_g":     gf.TotalG,
		"max_lat_g":   gf.MaxLatG,
		"max_acc_g":   gf.MaxAccG,
		"max_brk_g":   gf.MaxBrkG,
		"max_total_g": gf.MaxTotalG,
		"shock_count": len(gf.Shocks),
		"shocks":      gf.Shocks,
	}, nil
}

func (s *Server) toolKnockStatus(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}
	switch action {
	case "status":
		if _, err := s.ensureTelemetry(ctx); err != nil {
			return nil, err
		}
	case "enroll":
		s.engine.StartKnockEnroll()
	case "clear":
		if err := s.engine.ClearKnock(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | enroll | clear", args.Action)
	}
	k := s.engine.Snapshot().Knock
	return map[string]any{
		"action":         action,
		"enrolled":       k.Enrolled,
		"enrolling":      k.Enrolling,
		"template":       k.Template,
		"last_intervals": k.LastIntervals,
		"last_score":     k.LastScore,
		"matched":        k.Matched,
		"match_count":    k.MatchCount,
		"last_match_at":  k.LastMatchAt,
	}, nil
}
