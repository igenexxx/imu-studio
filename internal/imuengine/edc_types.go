package imuengine

import (
	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

// TapSnapshot holds Wall/Material Tap X-Ray acoustic impulse metrics, IMUTapNet-1D
// classification, ferrous stud magnetic delta, LCD waveform trace, and enrolled surfaces.
type TapSnapshot struct {
	HasTap          bool                      `json:"has_tap"`
	Capturing       bool                      `json:"capturing"`
	Metrics         imudsp.TapMetrics         `json:"metrics"`
	ML              imuml.TapResult           `json:"ml"`
	Waveform        [64]float32               `json:"waveform"`
	MagDeltaUT      float32                   `json:"mag_delta_ut"`
	StudDetected    bool                      `json:"stud_detected"`
	BestSurfaceName string                    `json:"best_surface_name,omitempty"`
	BestSurfaceCos  float32                   `json:"best_surface_cos,omitzero"`
	Surfaces        []imustore.SurfaceProfile `json:"surfaces,omitempty"`
}

// BioSnapshot holds contactless BCG pulse, respiration rate, physiological hand tremor,
// IMUBioNet-1D classification, waveforms, and desk keystroke side-channel cadence.
type BioSnapshot struct {
	Ready      bool                  `json:"ready"`
	Metrics    imudsp.BioMetrics     `json:"metrics"`
	ML         imuml.BioResult       `json:"ml"`
	BCGWave    [64]float32           `json:"bcg_wave"`
	BreathWave [64]float32           `json:"breath_wave"`
	Keystroke  imudsp.KeystrokeStats `json:"keystroke"`
}

// GestureSnapshot holds 3D air-writing Magic Wand capture state, IMUGestureNet-1D
// prediction, normalized 2D LCD ribbon, custom gesture match, and enrolled templates.
type GestureSnapshot struct {
	Recording        bool                     `json:"recording"`
	RawSamples       int                      `json:"raw_samples"`
	HasGesture       bool                     `json:"has_gesture"`
	ML               imuml.GestureResult      `json:"ml"`
	Ribbon           [32][2]float32           `json:"ribbon"`
	MatchedCustom    string                   `json:"matched_custom,omitempty"`
	MatchedCustomCos float32                  `json:"matched_custom_cos,omitzero"`
	CastCount        int                      `json:"cast_count"`
	CustomGestures   []imustore.CustomGesture `json:"custom_gestures,omitempty"`
}
