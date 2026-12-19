package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"imu-studio/internal/config"
	"imu-studio/internal/imuengine"
)

const (
	bioWellnessDisclaimer = "Wellness and physics research demo only - not a medical device."
	simGestureCaptureTick = 120
)

func (s *Server) registerV03Tools() {
	s.handlers["imu_tap_inspect"] = s.toolTapInspect
	s.handlers["imu_bio_assess"] = s.toolBioAssess
	s.handlers["imu_gesture_assess"] = s.toolGestureAssess
	s.handlers["imu_neural_suite"] = s.toolNeuralSuite
}

func (s *Server) toolTapInspect(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action  string `json:"action"`
		Label   string `json:"label"`
		Confirm bool   `json:"confirm"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	action := cmp.Or(strings.ToLower(strings.TrimSpace(args.Action)), "status")
	switch action {
	case "status", "compare":
		snap, err := s.ensureTap(ctx)
		if err != nil {
			return nil, err
		}
		if action == "compare" {
			return tapComparePayload(snap.Tap, strings.TrimSpace(args.Label))
		}
		return tapPayload("status", snap.Tap), nil
	case "enroll":
		return s.toolTapEnroll(ctx, args.Label)
	case "clear":
		if !args.Confirm {
			return nil, fmt.Errorf("confirm=true is required to clear enrolled surface profiles")
		}
		if err := s.engine.ClearSurfaces(); err != nil {
			return nil, err
		}
		out := tapPayload("clear", s.engine.Snapshot().Tap)
		out["cleared"] = true
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | enroll | compare | clear", args.Action)
	}
}

func (s *Server) toolTapEnroll(ctx context.Context, rawLabel string) (any, error) {
	label := strings.TrimSpace(rawLabel)
	if label == "" {
		return nil, fmt.Errorf("label is required when action=enroll")
	}
	if _, err := s.ensureTap(ctx); err != nil {
		return nil, err
	}
	prof, err := s.engine.EnrollSurface(label)
	if err != nil {
		return nil, err
	}
	out := tapPayload("enroll", s.engine.Snapshot().Tap)
	out["profile"] = prof
	return out, nil
}

func (s *Server) toolBioAssess(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Mode  string `json:"mode"`
		Reset bool   `json:"reset"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	mode := cmp.Or(strings.ToLower(strings.TrimSpace(args.Mode)), "bcg")
	if mode != "bcg" && mode != "tremor" && mode != "sidechannel" {
		return nil, fmt.Errorf("unsupported mode %q: expected bcg | tremor | sidechannel", args.Mode)
	}
	var snap imuengine.EngineSnapshot
	if args.Reset {
		if mode == "sidechannel" {
			s.engine.ResetKeystroke()
		} else {
			s.engine.ResetBio()
		}
		snap = s.engine.Snapshot()
	} else {
		var err error
		if snap, err = s.ensureBio(ctx); err != nil {
			return nil, err
		}
	}
	return bioPayload(mode, args.Reset, snap.Bio), nil
}

func (s *Server) toolGestureAssess(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Action     string `json:"action"`
		Name       string `json:"name"`
		ActionHint string `json:"action_hint"`
		Confirm    bool   `json:"confirm"`
	}
	if err := unmarshalArgs(raw, &args); err != nil {
		return nil, err
	}
	switch cmp.Or(strings.ToLower(strings.TrimSpace(args.Action)), "status") {
	case "status":
		snap, err := s.ensureTelemetry(ctx)
		if err != nil {
			return nil, err
		}
		return gesturePayload("status", snap.Gesture), nil
	case "capture":
		return s.toolGestureCapture(ctx)
	case "enroll":
		name := strings.TrimSpace(args.Name)
		if name == "" {
			return nil, fmt.Errorf("name is required when action=enroll")
		}
		cg, err := s.engine.EnrollCustomGesture(name, args.ActionHint)
		if err != nil {
			return nil, err
		}
		out := gesturePayload("enroll", s.engine.Snapshot().Gesture)
		out["gesture"] = cg
		return out, nil
	case "clear":
		if !args.Confirm {
			return nil, fmt.Errorf("confirm=true is required to clear enrolled custom gestures")
		}
		if err := s.engine.ClearCustomGestures(); err != nil {
			return nil, err
		}
		out := gesturePayload("clear", s.engine.Snapshot().Gesture)
		out["cleared"] = true
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported action %q: expected status | capture | enroll | clear", args.Action)
	}
}

func (s *Server) toolGestureCapture(ctx context.Context) (any, error) {
	snap, err := s.ensureTelemetry(ctx)
	if err != nil {
		return nil, err
	}
	if snap.Gesture.Recording {
		return gesturePayload("capture", s.engine.FinishGestureCapture()), nil
	}
	s.engine.StartGestureCapture()
	if !snap.Sensor.IsSim {
		return gesturePayload("capture", s.engine.Snapshot().Gesture), nil
	}
	for range simGestureCaptureTick {
		if err := s.engine.StepOnce(ctx); err != nil {
			return nil, err
		}
	}
	return gesturePayload("capture", s.engine.FinishGestureCapture()), nil
}

func (s *Server) toolNeuralSuite(_ context.Context, _ json.RawMessage) (any, error) {
	models := nonNilSlice(s.engine.ModelsInfo())
	totalBytes, domains := 0, make([]uint16, 0, len(models))
	for _, m := range models {
		totalBytes += m.ByteSize
		domains = append(domains, m.Domain)
	}
	overrideDir, _ := config.ModelsOverrideDir()
	return map[string]any{
		"model_count": len(models), "total_byte_size": totalBytes,
		"override_dir": overrideDir, "domains": domains, "models": models,
	}, nil
}
