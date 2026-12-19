package mcpserver

// ToolSchema describes one MCP tool entry (SSOT).
type ToolSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func objSchema(props map[string]any, req ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(req) > 0 {
		s["required"] = req
	}
	return s
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

func intProp(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func anyProp(desc string) map[string]any {
	return map[string]any{"description": desc}
}

// ToolSchemas returns all 30 canonical imu-studio MCP tool definitions (SSOT).
func ToolSchemas() []ToolSchema {
	return []ToolSchema{
		// Group 1: Sensing & Attitude (6)
		{
			Name:        "imu_status",
			Description: "Inspect BMI270/BMM150/M5IOE1 sensor info, achieved Hz, mount preset, AutoBaselineWarmup lock, calibration flags, loaded 6-model .czml neural suite (Domains 17-22) with SHA-256 digests, settings, verdict, diagnosis, blackbox, pedometer, and simulator state.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_read_9dof",
			Description: "Return instantaneous calibrated BMI270 accelerometer (g), gyroscope (deg/s and rad/s), die temperature, board temperature, rail voltage (mV), and BMM150 magnetometer (uT) readings.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_attitude_snapshot",
			Description: "Return MadgwickAHRS quaternion (w,x,y,z), aerospace Euler roll/pitch/yaw (deg), level lock status, active mount preset, and tare offsets.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_compass_read",
			Description: "Return tilt-compensated magnetic and true heading (0-360 deg), 8-point cardinal bearing, inclination dip angle, declination offset, field distortion flag, and calibration quality.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_tare_attitude",
			Description: "Zero the current physical roll and pitch orientation as the reference plane for Horizon and 2D Bubble Level, persisting calibration.json.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_mount_set",
			Description: "Select physical mounting rotation applied to BMI270 and BMM150 axes: landscape | flat | portrait (also accepts aliases vertical, printer_x, printer_y).",
			InputSchema: objSchema(map[string]any{
				"preset": strProp("Mount preset: landscape | flat | portrait (aliases: vertical, printer_x, printer_y)"),
			}, "preset"),
		},

		// Group 2: Vibration & Engineering (5)
		{
			Name:        "imu_vib_snapshot",
			Description: "Return live 100 Hz Hann-windowed Radix-2 FFT peak Hz/RPM, acceleration RMS, integrated velocity RMS (mm/s), Q-factor, ISO10816Grade (A-F), and IMUVibNet-1D class, confidence, and 16D embedding.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_shaper_analyze",
			Description: "Compute Klipper-style 3D-printer Input Shaper recommendation (ZV, MZV, or EI), shaper_freq_hz, max_accel_mms2, Q-factor, and damping ratio for the dominant or requested axis.",
			InputSchema: objSchema(map[string]any{
				"axis": strProp("Optional vibration axis to analyze: mag | x | y | z (defaults to dominant axis)"),
			}),
		},
		{
			Name:        "imu_shaper_dual",
			Description: "Paired X+Y Klipper/K1C Input Shaper workflow (DualShaperBundle printer.cfg export) and opt-in read-only Moonraker /printer/info probe (moonraker_status requires confirm_net=true).",
			InputSchema: objSchema(map[string]any{
				"action":        strProp("Action: status | record_x | record_y | export_cfg | moonraker_status | clear (default status)"),
				"name":          strProp("Optional sandboxed .cfg filename for export_cfg (no path separators or ..)"),
				"moonraker_url": strProp("Optional Moonraker base URL for moonraker_status (defaults to Settings or http://192.168.31.10:7125)"),
				"confirm_net":   boolProp("REQUIRED (must be true) when action is moonraker_status to authorize the read-only HTTP probe"),
			}),
		},
		{
			Name:        "imu_machines_compare",
			Description: "Compare live vibration RMS velocity, peak frequency, and 16D SupCon embedding against saved MachineProfile baselines.",
			InputSchema: objSchema(map[string]any{
				"name": strProp("Optional MachineProfile name to filter comparison results"),
			}),
		},
		{
			Name:        "imu_machines_manage",
			Description: "Inspect, learn, delete, or clear saved MachineProfile vibration baselines. Deleting or clearing requires confirm=true.",
			InputSchema: objSchema(map[string]any{
				"action":  strProp("Action: status | learn | delete | clear (default status)"),
				"name":    strProp("Machine profile name (required for learn and delete)"),
				"confirm": boolProp("Must be true when action is delete or clear"),
			}),
		},

		// Group 3: Magnetics, Security, Gait & Events (8)
		{
			Name:        "imu_mag_scan",
			Description: "Return calibrated magnetic flux magnitude |B| (uT), Earth-field delta (uT), inclination dip angle, field distortion flag, and IMUMagAnomalyAE anomaly_z, is_anomaly, and fault attribution.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_mag_tare",
			Description: "Lock the current calibrated 3-axis magnetic vector as the zero background reference for Metal, Stud, and Tracker sweeps.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_tamper_status",
			Description: "Return STALTADetector energy ratio, armed state, silent stealth mode status, IMUTamperNet-1D class/confidence/tamper_risk, and recent forensic tamper_log.jsonl events.",
			InputSchema: objSchema(map[string]any{
				"limit": intProp("Maximum number of recent tamper_log.jsonl events to return (default 25, max 200)"),
			}),
		},
		{
			Name:        "imu_tamper_arm",
			Description: "Arm or disarm Desk Tamper Guard and optionally update STA/LTA tamper sensitivity (0.5-2.0 or low | medium | high).",
			InputSchema: objSchema(map[string]any{
				"armed":       boolProp("True to arm Desk Tamper Guard, false to disarm"),
				"sensitivity": anyProp("Optional tamper sensitivity: number in [0.5..2.0] or preset string low | medium | high"),
			}, "armed"),
		},
		{
			Name:        "imu_gforce_status",
			Description: "Return live and peak lateral, acceleration, braking, and total G-Force traction metrics plus DROP_SHOCK events, or reset recorded peaks.",
			InputSchema: objSchema(map[string]any{
				"action": strProp("Action: status | reset (default status)"),
			}),
		},
		{
			Name:        "imu_knock_status",
			Description: "Inspect Secret KnockMatcher enrollment state, interval template, and match count, start rhythm enrollment, or clear the enrolled pattern.",
			InputSchema: objSchema(map[string]any{
				"action": strProp("Action: status | enroll | clear (default status)"),
			}),
		},
		{
			Name:        "imu_pedometer_status",
			Description: "Inspect software gait StepCounter total steps, walking cadence (spm), and alternating stride symmetry %, or reset counters.",
			InputSchema: objSchema(map[string]any{
				"action": strProp("Action: status | reset (default status)"),
			}),
		},
		{
			Name:        "imu_events_poll",
			Description: "Cursor-based StudioEventBus feed (TAMPER_ALERT, DROP_SHOCK, MAG_ANOMALY, VIB_FAULT, KNOCK_MATCH, BLACKBOX_SAVED, TAP_MATERIAL, GESTURE_MATCH) for radio-bridge automation.",
			InputSchema: objSchema(map[string]any{
				"since_id": intProp("Optional monotonic event cursor; returns events with id > since_id"),
				"limit":    intProp("Optional maximum number of events to return (0 returns all buffered events, max 128)"),
			}),
		},

		// Group 4: Unconventional EDC & Neural Suite (4)
		{
			Name:        "imu_tap_inspect",
			Description: "Dual-modal Wall/Material Tap X-Ray (TapCaptureBuffer + IMUTapNet-1D + BMM150 stud fusion): inspect latest impulse hollowness/decay/material, compare or enroll 16D SurfaceProfile baselines, or clear enrolled surfaces (clear requires confirm=true).",
			InputSchema: objSchema(map[string]any{
				"action":  strProp("Action: status | enroll | compare | clear (default status)"),
				"label":   strProp("Optional surface profile label (used for enroll or filtering compare)"),
				"confirm": boolProp("REQUIRED (must be true) when action is clear to authorize deleting enrolled surface profiles"),
			}),
		},
		{
			Name:        "imu_bio_assess",
			Description: "Non-medical IMUBioNet-1D micro-motion assessment: contactless BCG pulse/breathing (BPM/BR/m), 4-12 Hz hand-tremor steadiness (A-F), or desk keystroke timing side-channel cadence/entropy. Wellness and physics research demo only - not a medical device.",
			InputSchema: objSchema(map[string]any{
				"mode":  strProp("Assessment mode: bcg | tremor | sidechannel (default bcg)"),
				"reset": boolProp("Optional: reset active bio filter bank (bcg/tremor) or keystroke stats (sidechannel) before reporting"),
			}),
		},
		{
			Name:        "imu_gesture_assess",
			Description: "3D Air-Writing Magic Wand (StrokeRecorder + IMUGestureNet-1D): inspect gesture recognition, trigger or finish a bounded 3D capture, or enroll/clear 16D custom spells (clear requires confirm=true).",
			InputSchema: objSchema(map[string]any{
				"action":      strProp("Action: status | capture | enroll | clear (default status)"),
				"name":        strProp("Optional custom spell name (required when action is enroll)"),
				"action_hint": strProp("Optional automation action hint stored with an enrolled custom spell"),
				"confirm":     boolProp("REQUIRED (must be true) when action is clear to authorize deleting enrolled custom gestures"),
			}),
		},
		{
			Name:        "imu_neural_suite",
			Description: "Inspect all 6 embedded .czml INT8 neural models (Domains 17-22: IMUVibNet-1D, IMUTamperNet-1D, IMUMagAnomalyAE, IMUTapNet-1D, IMUBioNet-1D, IMUGestureNet-1D), SHA-256 digests, byte sizes, class lists, total byte size, and hot-swap override directory path.",
			InputSchema: objSchema(map[string]any{}),
		},

		// Group 5: Calibration, Black-Box & Storage (7)
		{
			Name:        "imu_calibration_status",
			Description: "Report stored BMI270 gyro zero-rate bias, BMM150 Hard/Soft-Iron MagCalibration, Roll/Pitch tare offsets, and last update timestamp.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_calibration_gyro_bias",
			Description: "Capture 40 stationary BMI270 gyroscope samples, compute zero-rate bias offsets, and persist calibration.json.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_calibration_reset",
			Description: "Reset stored gyro bias, Hard/Soft-Iron magnetometer calibration, and Roll/Pitch tare offsets back to defaults. Requires confirm=true.",
			InputSchema: objSchema(map[string]any{
				"confirm": boolProp("Must be true to authorize resetting calibration data"),
			}, "confirm"),
		},
		{
			Name:        "imu_blackbox_control",
			Description: "Control the 5 s pre + 10 s post RAM PreTriggerRing Black-Box auto-recorder (status, arm, disarm) or trigger an immediate manual dump (dump_now).",
			InputSchema: objSchema(map[string]any{
				"action": strProp("Action: status | arm | disarm | dump_now (default status)"),
				"reason": strProp("Optional trigger tag/reason used when action is dump_now (default manual)"),
			}),
		},
		{
			Name:        "imu_export_csv",
			Description: "Export recent 9-DoF telemetry samples as a sandboxed CSV file strictly inside ~/imu-studio/exports/ (0600).",
			InputSchema: objSchema(map[string]any{
				"name": strProp("Optional sandboxed CSV filename (no path separators or ..)"),
			}),
		},
		{
			Name:        "imu_captures_list",
			Description: "List sandboxed .imujson captures and .csv telemetry exports owned by imu-studio.",
			InputSchema: objSchema(map[string]any{}),
		},
		{
			Name:        "imu_captures_delete",
			Description: "Delete one sandboxed .imujson capture or .csv export strictly inside imu-studio storage (rejects path traversal). Requires confirm=true.",
			InputSchema: objSchema(map[string]any{
				"name":    strProp("Exact filename to delete (no path traversal allowed)"),
				"confirm": boolProp("Must be true to authorize file deletion"),
			}, "name", "confirm"),
		},
	}
}
