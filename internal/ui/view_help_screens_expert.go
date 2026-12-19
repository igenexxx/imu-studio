package ui

func helpForSeismo(armed bool) ScreenHelp {
	k4 := HelpKeyHint{"4/Ent", "Arm silent STA/LTA Tamper Guard", true}
	if armed {
		k4 = HelpKeyHint{"4/Ent", "Disarm Tamper Guard to SAFE", true}
	}
	return ScreenHelp{
		ScreenTitle: "SEISMO & TAMPER GUARD",
		Summary: [2]string{
			"High-gain micro-seismograph, STA/LTA trigger,",
			"IMUTamperNet-1D risk & tamper_log.jsonl.",
		},
		Keys: []HelpKeyHint{
			k4,
			{"5/Del", "Clear recorded tamper alert log", true},
			{"6 SAVE", "Save seismograph tamper snapshot", true},
			{"7 KNOK", "Jump to Secret Knock Rhythm lab", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForShaper(dual bool) ScreenHelp {
	if dual {
		return ScreenHelp{
			ScreenTitle: "INPUT SHAPER (DUAL X+Y)",
			Summary: [2]string{
				"Paired K1C/Klipper X+Y sweep -> printer.cfg",
				"[input_shaper] block & read-only Moonraker.",
			},
			Keys: []HelpKeyHint{
				{"4 RECX", "Record live X-axis resonance sweep", true},
				{"5 RECY", "Record live Y-axis resonance sweep", true},
				{"6 CFG", "Export printer.cfg + X/Y CSV bundle", true},
				{"7 K1C", "Probe read-only Moonraker LAN status", true},
				{"Del", "Clear recorded X & Y axis sweeps", false},
				{"Esc/8", "Exit Dual Mode to single-axis Shaper", true},
			},
		}
	}
	return ScreenHelp{
		ScreenTitle: "3D-PRINTER INPUT SHAPER",
		Summary: [2]string{
			"0-50 Hz axis resonance peak, Q-factor & live",
			"Klipper ZV/MZV/EI shaper_freq & max_accel.",
		},
		Keys: []HelpKeyHint{
			{"4/Z/C", "Cycle analyzed printer axis (X/Y/Z)", true},
			{"5/Ent", "Open Dual-Axis K1C X+Y Shaper mode", true},
			{"Space", "Toggle Peak-Hold envelope ON/OFF", false},
			{"6 CSV", "Export active axis resonance CSV", true},
			{"7 FFT", "Jump to 100 Hz Vibration FFT", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForGForce() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "G-FORCE DYNO & DROPS",
		Summary: [2]string{
			"2D lateral/longitudinal G-G friction circle",
			"with cyan trail, peaks & >1.5g shock logger.",
		},
		Keys: []HelpKeyHint{
			{"4/Del", "Reset peak G-forces, trail & shocks", true},
			{"5/Tab", "Toggle G-G circle scale (1.0g/2.0g)", true},
			{"6 SAVE", "Save G-Force Dyno snapshot", true},
			{"7 SEIS", "Jump to Seismograph & Tamper Guard", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForMachines() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "MACHINE BASELINE DRIFT",
		Summary: [2]string{
			"Compares live vibration vs saved 16D VibNet",
			"baselines via cosine similarity & dRMS %.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select learned machine baseline", false},
			{"4/Ent", "Learn live 16D machine baseline", true},
			{"5/Del", "Delete highlighted machine profile", true},
			{"6 FFT", "Jump to 100 Hz Vibration FFT", true},
			{"7 CLR", "Clear all saved machine baselines", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForRaw9DoF() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "RAW 9-DOF & THERMAL",
		Summary: [2]string{
			"Calibrated BMI270 accel/gyro, BMM150 mag,",
			"Madgwick quaternion, thermal & pedometer.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Calibrate gyro zero-rate bias (40pt)", true},
			{"5 TARE", "Tare current attitude to 0.0 deg", true},
			{"6 MNT", "Cycle mount preset (LAND/FLAT/PORT)", true},
			{"7 SAVE", "Save raw 9-DoF telemetry snapshot", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForKnock() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SECRET KNOCK RHYTHM",
		Summary: [2]string{
			"Tempo-invariant 3-8 tap rhythm matcher via",
			"high-pass jerk -> emits KNOCK_MATCH events.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Start rhythm enrollment (tap 3-8x)", true},
			{"5/Del", "Clear saved secret knock template", true},
			{"6 SEIS", "Jump to Seismograph & Tamper Guard", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForTapInspect() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "WALL & TAP X-RAY",
		Summary: [2]string{
			"Fuses 64pt impulse ring-down (IMUTapNet-1D)",
			"with BMM150 dUT stud delta & Hollowness %.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Enroll 16D reference surface profile", true},
			{"5/Del", "Clear last captured tap impulse", true},
			{"6 MAG", "Jump to Metal & Magnet Finder", true},
			{"7 SAV", "Save tap X-Ray impulse snapshot", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForBioSense(v BioView) ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "BIO & TREMOR (" + v.Label() + ")",
		Summary: [2]string{
			"Non-medical IMUBioNet-1D demo: BCG pulse,",
			"4-12 Hz hand tremor & desk keystroke timing.",
		},
		Keys: []HelpKeyHint{
			{"4/Tab", "Cycle mode: BCG -> TREMOR -> KEYS", true},
			{"Z/C", "Previous / next Bio Lab sub-view", false},
			{"5/Del", "Reset BCG/tremor or keystroke stats", true},
			{"6 SEIS", "Jump to Seismograph & Tamper Guard", true},
			{"7 SAVE", "Save Bio/Tremor demo snapshot", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForGesture(recording bool) ScreenHelp {
	k4 := HelpKeyHint{"4/Ent", "Start casting 3D air-gesture stroke", true}
	if recording {
		k4 = HelpKeyHint{"4/Ent", "Stop & classify 3D air stroke now", true}
	}
	return ScreenHelp{
		ScreenTitle: "3D MAGIC WAND",
		Summary: [2]string{
			"Arc-length 3D stroke matcher (IMUGestureNet)",
			"with custom 16D spells & GESTURE_MATCH bus.",
		},
		Keys: []HelpKeyHint{
			k4,
			{"Space", "Toggle CAST / STOP stroke capture", false},
			{"5 ENRL", "Enroll last stroke as 16D spell", true},
			{"6/Del", "Clear all custom enrolled spells", true},
			{"7 KNOK", "Jump to Secret Knock Rhythm lab", true},
			{"Esc/8", "Stop capture & return to Home Menu", true},
		},
	}
}
