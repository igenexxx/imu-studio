package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"imu-studio/internal/config"
	"imu-studio/internal/imuengine"
)

const maxPollEventLimit = 128

func (s *Server) registerV02Tools() {
	s.handlers["imu_events_poll"] = s.toolEventsPoll
	s.handlers["imu_blackbox_control"] = s.toolBlackBoxControl
	s.handlers["imu_shaper_dual"] = s.toolShaperDual
	s.handlers["imu_pedometer_status"] = s.toolPedometerStatus
}

func (s *Server) toolEventsPoll(_ context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		SinceID uint64 `json:"since_id"`
		Limit   int    `json:"limit"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Limit < 0 {
		return nil, fmt.Errorf("limit must be >= 0, got %d", args.Limit)
	}
	limit := min(args.Limit, maxPollEventLimit)
	evs := s.engine.PollEvents(args.SinceID, limit)
	if evs == nil {
		evs = []imuengine.StudioEvent{}
	}
	return map[string]any{
		"latest_id": s.engine.LatestEventID(),
		"count":     len(evs),
		"events":    evs,
	}, nil
}

func (s *Server) toolBlackBoxControl(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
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
		return map[string]any{
			"action":   "status",
			"blackbox": s.engine.BlackBoxStatus(),
		}, nil
	case "arm":
		s.engine.SetBlackBoxAuto(true)
		return map[string]any{
			"action":   "arm",
			"blackbox": s.engine.BlackBoxStatus(),
		}, nil
	case "disarm":
		s.engine.SetBlackBoxAuto(false)
		return map[string]any{
			"action":   "disarm",
			"blackbox": s.engine.BlackBoxStatus(),
		}, nil
	case "dump_now":
		if _, err := s.ensureTelemetry(ctx); err != nil {
			return nil, err
		}
		rec, err := s.engine.TriggerBlackBoxDump(args.Reason)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"action":   "dump_now",
			"capture":  rec,
			"blackbox": s.engine.BlackBoxStatus(),
		}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | arm | disarm | dump_now", args.Action)
	}
}

func (s *Server) toolShaperDual(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action       string `json:"action"`
		Name         string `json:"name"`
		MoonrakerURL string `json:"moonraker_url"`
		ConfirmNet   bool   `json:"confirm_net"`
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
		return map[string]any{
			"action": "status",
			"bundle": s.engine.DualShaperStatus(),
		}, nil
	case "record_x":
		return s.toolShaperDualRecord(ctx, "X", "record_x")
	case "record_y":
		return s.toolShaperDualRecord(ctx, "Y", "record_y")
	case "export_cfg":
		return s.toolShaperDualExport(args.Name)
	case "moonraker_status":
		return s.toolShaperDualMoonraker(ctx, args.MoonrakerURL, args.ConfirmNet)
	case "clear":
		s.engine.ClearDualShaper()
		return map[string]any{
			"action":  "clear",
			"cleared": true,
			"bundle":  s.engine.DualShaperStatus(),
		}, nil
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | record_x | record_y | export_cfg | moonraker_status | clear", args.Action)
	}
}

func (s *Server) toolShaperDualRecord(ctx context.Context, axis, action string) (any, error) {
	if _, err := s.ensureVibration(ctx); err != nil {
		return nil, err
	}
	return map[string]any{
		"action": action,
		"bundle": s.engine.RecordShaperAxis(axis),
	}, nil
}

func (s *Server) toolShaperDualExport(rawName string) (any, error) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		name = fmt.Sprintf("shaper_%s.cfg", time.Now().UTC().Format("20060102_150405"))
	} else {
		var err error
		name, err = validateSandboxFilename(name)
		if err != nil {
			return nil, err
		}
	}
	path, err := s.engine.ExportKlipperBundle(name)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"action":   "export_cfg",
		"path":     path,
		"filename": filepath.Base(path),
		"bundle":   s.engine.DualShaperStatus(),
	}, nil
}

func (s *Server) toolShaperDualMoonraker(ctx context.Context, rawURL string, confirmNet bool) (any, error) {
	if !confirmNet {
		return nil, fmt.Errorf("confirm_net=true is required for moonraker_status read-only network probe")
	}
	target := strings.TrimSpace(rawURL)
	if target == "" {
		target = strings.TrimSpace(s.engine.Settings().MoonrakerURL)
	}
	if target == "" {
		target = config.DefaultMoonrakerPreset
	}
	status := s.engine.ProbeMoonraker(ctx, target)
	return map[string]any{
		"action":    "moonraker_status",
		"moonraker": status,
		"bundle":    s.engine.DualShaperStatus(),
	}, nil
}

func (s *Server) toolPedometerStatus(ctx context.Context, raw json.RawMessage) (any, error) {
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
		s.engine.ResetPedometer()
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | reset", args.Action)
	}
	p := s.engine.Snapshot().Pedometer
	return map[string]any{
		"action":       action,
		"steps":        p.Steps,
		"cadence_spm":  p.CadenceSPM,
		"symmetry_pct": p.SymmetryPct,
	}, nil
}
