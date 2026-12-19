package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"imu-studio/internal/imuengine"
)

func (s *Server) registerVibTools() {
	s.handlers["imu_vib_snapshot"] = s.toolVibSnapshot
	s.handlers["imu_shaper_analyze"] = s.toolShaperAnalyze
	s.handlers["imu_machines_compare"] = s.toolMachinesCompare
	s.handlers["imu_machines_manage"] = s.toolMachinesManage
}

func (s *Server) toolVibSnapshot(ctx context.Context, _ json.RawMessage) (any, error) {
	snap, err := s.ensureVibration(ctx)
	if err != nil {
		return nil, err
	}
	v := snap.Vibration
	m := v.Metrics
	emb := make([]float32, len(v.ML.Embedding))
	copy(emb, v.ML.Embedding[:])

	return map[string]any{
		"peak_freq_hz": m.PeakFreqHz,
		"peak_rpm":     m.PeakRPM,
		"peak_mag_g":   m.PeakMagG,
		"rms_g":        m.RMSG,
		"rms_vel_mms":  m.RMSVelMMs,
		"q_factor":     m.QFactor,
		"iso_grade":    m.ISOGrade,
		"iso_zone":     m.ISOZone,
		"summary":      m.Summary,
		"metrics_x":    v.MetricsX,
		"metrics_y":    v.MetricsY,
		"metrics_z":    v.MetricsZ,
		"ml": map[string]any{
			"class_idx":  v.ML.ClassIdx,
			"label":      v.ML.Label,
			"confidence": v.ML.Confidence,
			"valid":      v.ML.Valid,
			"embedding":  emb,
		},
		"shaper": snap.Shaper,
	}, nil
}

func (s *Server) toolShaperAnalyze(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Axis string `json:"axis"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	snap, err := s.ensureVibration(ctx)
	if err != nil {
		return nil, err
	}
	axis := strings.ToLower(strings.TrimSpace(args.Axis))
	switch axis {
	case "":
		return snap.Shaper, nil
	case "mag":
		return imuengine.RecommendInputShaper("MAG", snap.Vibration.Metrics), nil
	case "x":
		return imuengine.RecommendInputShaper("X", snap.Vibration.MetricsX), nil
	case "y":
		return imuengine.RecommendInputShaper("Y", snap.Vibration.MetricsY), nil
	case "z":
		return imuengine.RecommendInputShaper("Z", snap.Vibration.MetricsZ), nil
	default:
		return nil, fmt.Errorf("invalid axis %q: expected mag | x | y | z", args.Axis)
	}
}

func (s *Server) toolMachinesCompare(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name string `json:"name"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	snap, err := s.ensureVibration(ctx)
	if err != nil {
		return nil, err
	}
	drifts := imuengine.CompareMachines(snap.Vibration.ML, snap.Vibration.Metrics, snap.Machines)
	if drifts == nil {
		drifts = []imuengine.MachineDrift{}
	}
	filterName := strings.TrimSpace(args.Name)
	if filterName != "" {
		filtered := make([]imuengine.MachineDrift, 0, 1)
		for _, d := range drifts {
			if strings.EqualFold(d.Name, filterName) {
				filtered = append(filtered, d)
			}
		}
		if len(filtered) == 0 {
			return nil, fmt.Errorf("machine profile %q not found", filterName)
		}
		drifts = filtered
	}
	return map[string]any{
		"machine_count":    len(drifts),
		"live_rms_vel_mms": snap.Vibration.Metrics.RMSVelMMs,
		"live_peak_hz":     snap.Vibration.Metrics.PeakFreqHz,
		"live_vib_class":   snap.Vibration.ML.Label,
		"comparisons":      drifts,
	}, nil
}

func (s *Server) toolMachinesManage(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action  string `json:"action"`
		Name    string `json:"name"`
		Confirm bool   `json:"confirm"`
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
		snap := s.engine.Snapshot()
		return map[string]any{
			"action":        "status",
			"machine_count": len(snap.Machines),
			"machines":      snap.Machines,
			"drifts":        snap.Drifts,
		}, nil
	case "learn":
		if _, err := s.ensureVibration(ctx); err != nil {
			return nil, err
		}
		name := strings.TrimSpace(args.Name)
		if name == "" {
			return nil, fmt.Errorf("name is required when action=learn")
		}
		profile, err := s.engine.LearnMachine(name)
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": "learn", "profile": profile}, nil
	case "delete":
		if !args.Confirm {
			return nil, fmt.Errorf("confirm=true is required to delete a machine profile")
		}
		name := strings.TrimSpace(args.Name)
		if name == "" {
			return nil, fmt.Errorf("name is required when action=delete")
		}
		if err := s.engine.DeleteMachine(name); err != nil {
			return nil, err
		}
		return map[string]any{"action": "delete", "deleted": name}, nil
	case "clear":
		if !args.Confirm {
			return nil, fmt.Errorf("confirm=true is required to clear all machine profiles")
		}
		if err := s.engine.ClearMachines(); err != nil {
			return nil, err
		}
		return map[string]any{"action": "clear", "cleared": true}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | learn | delete | clear", args.Action)
	}
}
