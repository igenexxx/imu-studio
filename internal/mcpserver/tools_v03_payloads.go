package mcpserver

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"imu-studio/internal/imuengine"
	"imu-studio/internal/imuml"
)

func tapPayload(action string, t imuengine.TapSnapshot) map[string]any {
	surfaces := nonNilSlice(t.Surfaces)
	return map[string]any{
		"action": action, "has_tap": t.HasTap, "capturing": t.Capturing,
		"metrics": t.Metrics, "mag_delta_ut": t.MagDeltaUT, "stud_detected": t.StudDetected,
		"best_surface_name": t.BestSurfaceName, "best_surface_cos": t.BestSurfaceCos,
		"surface_count": len(surfaces), "surfaces": surfaces,
		"ml": map[string]any{
			"class_idx": t.ML.ClassIdx, "label": t.ML.Label, "confidence": t.ML.Confidence,
			"hollowness": t.ML.Hollowness, "hollowness_pct": t.ML.Hollowness * 100,
			"valid": t.ML.Valid, "embedding": slices.Clone(t.ML.Embedding[:]),
		},
	}
}

func tapComparePayload(t imuengine.TapSnapshot, filter string) (map[string]any, error) {
	items := make([]map[string]any, 0, len(t.Surfaces))
	for _, sf := range t.Surfaces {
		if filter != "" && !strings.EqualFold(sf.Name, filter) {
			continue
		}
		var cos float32
		if t.HasTap {
			cos = imuml.CosineSimilarity16(t.ML.Embedding, sf.Embedding)
		}
		items = append(items, map[string]any{
			"name": sf.Name, "material": sf.Material, "cosine_sim": cos,
			"hollowness": sf.Hollowness, "decay_ms": sf.DecayMs, "learned_at": sf.LearnedAt,
		})
	}
	if filter != "" && len(items) == 0 {
		return nil, fmt.Errorf("surface profile %q not found", filter)
	}
	slices.SortFunc(items, func(a, b map[string]any) int {
		return cmp.Or(
			cmp.Compare(b["cosine_sim"].(float32), a["cosine_sim"].(float32)),
			cmp.Compare(a["name"].(string), b["name"].(string)),
		)
	})
	return map[string]any{
		"action": "compare", "has_tap": t.HasTap, "live_material": t.ML.Label,
		"live_hollowness": t.ML.Hollowness, "live_decay_ms": t.Metrics.DecayMs,
		"stud_detected": t.StudDetected, "best_surface_name": t.BestSurfaceName,
		"best_surface_cos": t.BestSurfaceCos, "surface_count": len(items), "comparisons": items,
	}, nil
}

func bioPayload(mode string, reset bool, bio imuengine.BioSnapshot) map[string]any {
	out := map[string]any{
		"mode": mode, "reset": reset, "disclaimer": bioWellnessDisclaimer,
		"ready": bio.Ready, "motion_valid": bio.Metrics.MotionValid, "ml": bio.ML,
	}
	switch mode {
	case "bcg":
		out["heart_rate_bpm"], out["breath_rpm"], out["metrics"] = bio.Metrics.HeartRateBPM, bio.Metrics.BreathRPM, bio.Metrics
	case "tremor":
		out["tremor_rms_mg"], out["tremor_peak_hz"], out["metrics"] = bio.Metrics.TremorRMSMg, bio.Metrics.TremorPeakHz, bio.Metrics
		out["steadiness_score"], out["steadiness_grade"] = bio.Metrics.SteadinessScore, bio.Metrics.SteadinessGrade
	case "sidechannel":
		out["keystroke"], out["key_count"], out["est_wpm"] = bio.Keystroke, bio.Keystroke.KeyCount, bio.Keystroke.EstWPM
		out["entropy_bits"], out["mean_gap_ms"], out["burst_active"] = bio.Keystroke.EntropyBits, bio.Keystroke.MeanGapMs, bio.Keystroke.BurstActive
	}
	return out
}

func gesturePayload(action string, g imuengine.GestureSnapshot) map[string]any {
	customs := nonNilSlice(g.CustomGestures)
	return map[string]any{
		"action": action, "recording": g.Recording, "raw_samples": g.RawSamples,
		"has_gesture": g.HasGesture, "matched_custom": g.MatchedCustom,
		"matched_custom_cos": g.MatchedCustomCos, "cast_count": g.CastCount,
		"custom_count": len(customs), "custom_gestures": customs,
		"ml": map[string]any{
			"class_idx": g.ML.ClassIdx, "label": g.ML.Label, "confidence": g.ML.Confidence,
			"valid": g.ML.Valid, "embedding": slices.Clone(g.ML.Embedding[:]),
		},
	}
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}
