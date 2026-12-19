package ui

func helpForHome(expert bool) ScreenHelp {
	summary := [2]string{
		"9-DoF IMU launcher in Simple Mode (7 screens).",
		"Press 7 EXPERT to unlock +9 engineering labs.",
	}
	modeHint := HelpKeyHint{"7 EXP", "Unlock +9 Expert & EDC physics labs", true}
	if expert {
		summary = [2]string{
			"9-DoF IMU launcher in Expert Mode (16 tools).",
			"Auto-Base locks gyro bias & room Earth field.",
		}
		modeHint = HelpKeyHint{"7 SMPL", "Return to Simple Mode (7 core screens)", true}
	}
	return ScreenHelp{
		ScreenTitle: "HOME MENU",
		Summary:     summary,
		Keys: []HelpKeyHint{
			{"F/X", "Move selection up / down", false},
			{"4/Ent", "Open highlighted IMU screen", true},
			{"5 MISS", "Jump to 8 Guided Quick Missions", true},
			{"6 FFT", "Jump to 100 Hz Vibration FFT", true},
			modeHint,
			{"8 HELP", "Show or hide this Help window", true},
			{"Esc", "Exit prompt (Enter/Esc confirms)", false},
			{"R / Q", "Cycle SIM scene / Quit immediately", false},
		},
	}
}

func helpForMissions(snap missionSnap) ScreenHelp {
	switch snap.Stage {
	case StageReady:
		return ScreenHelp{
			ScreenTitle: "MISSION READY (1/3)",
			Summary: [2]string{
				"Position CardputerZero as instructed on screen.",
				"Start the timed settle or interactive capture.",
			},
			Keys: []HelpKeyHint{
				{"4/Ent", "Start / cast active mission step", true},
				{"Esc/8", "Cancel & return to Missions list", true},
				{"H", "Show or hide this Help window", false},
			},
		}
	case StageRunning:
		if snap.Active == MissionCompassCal {
			return ScreenHelp{
				ScreenTitle: "COMPASS CAL (2/3)",
				Summary: [2]string{
					"Rotate slowly in 3D Figure-8 across all 8",
					"octants until wedges light emerald green.",
				},
				Keys: []HelpKeyHint{
					{"4/Ent", "Finish & save Hard/Soft-Iron fit", true},
					{"Esc/8", "Stop calibration & return to menu", true},
					{"H", "Show or hide this Help window", false},
				},
			}
		}
		return ScreenHelp{
			ScreenTitle: "MISSION RUNNING (2/3)",
			Summary: [2]string{
				"Sampling 9-DoF IMU sensors for guided mission.",
				"Hold steady or follow on-screen motion prompt.",
			},
			Keys: []HelpKeyHint{
				{"5 NOW", "Skip countdown & complete capture", true},
				{"4/Ent", "Stop Wand cast (Magic Wand mission)", true},
				{"Esc/8", "Abort & return to Missions list", true},
				{"H", "Show or hide this Help window", false},
			},
		}
	case StageNaming:
		return ScreenHelp{
			ScreenTitle: "NAME BASELINE (2/3)",
			Summary: [2]string{
				"Type a machine baseline name on QWERTY keys",
				"or cycle quick presets before saving 16D ref.",
			},
			Keys: []HelpKeyHint{
				{"A-Z/0-9", "Type machine name characters", false},
				{"Del", "Backspace last character", false},
				{"Z/C/5", "Cycle machine name presets", true},
				{"4/Ent", "Save 16D VibNet machine baseline", true},
				{"6 CLR", "Clear current name text buffer", true},
				{"Esc/8", "Cancel & return to Missions list", true},
			},
		}
	case StageDone:
		return ScreenHelp{
			ScreenTitle: "MISSION RESULT (3/3)",
			Summary: [2]string{
				"Guided measurement complete with next actions.",
				"Use 4..6 softkeys to open the matching lab.",
			},
			Keys: []HelpKeyHint{
				{"4/Ent", "Run primary next-step lab action", true},
				{"5 / 6", "Secondary lab jump or save action", true},
				{"Esc/8", "Return to Quick Missions menu", true},
				{"H", "Show or hide this Help window", false},
			},
		}
	default:
		return ScreenHelp{
			ScreenTitle: "QUICK MISSIONS",
			Summary: [2]string{
				"8 guided 3-step physical wizards for leveling,",
				"magnets, FFT health, tamper, cal, tap & wand.",
			},
			Keys: []HelpKeyHint{
				{"F/X", "Select one of the 8 guided wizards", false},
				{"4/Ent", "Open Step 1 prepare guide", true},
				{"5 HORZ", "Jump to 3D Horizon & Bubble Level", true},
				{"6 FFT", "Jump to 100 Hz Vibration FFT", true},
				{"Esc/8", "Return to Home Menu", true},
				{"H / R", "Toggle Help / Cycle SIM scenario", false},
			},
		}
	}
}

func helpForHorizon(v HorizonView) ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "3D HORIZON (" + v.Label() + ")",
		Summary: [2]string{
			"Quaternion MadgwickAHRS attitude (no gimbal",
			"lock): Horizon, Bubble, Tilt Bars & 3D Cube.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Tare current surface as 0.0 deg", true},
			{"5 MNT", "Cycle mount preset (LAND/FLAT/PORT)", true},
			{"6/Tab", "Cycle view: HORIZ/BUBBLE/TILT/CUBE", true},
			{"Z/C", "Previous / next Horizon sub-view", false},
			{"7 COMP", "Jump to 3D Tilt Compass", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForMagnet() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "METAL & MAGNET FINDER",
		Summary: [2]string{
			"3-axis BMM150 field, dUT trace & MagAnomalyAE",
			"Z-score for steel studs, magnets & trackers.",
		},
		Keys: []HelpKeyHint{
			{"4/Ent", "Toggle Earth field zero-tare", true},
			{"5 GEIG", "Toggle Geiger audio clicks ON/OFF", true},
			{"6 CAL", "Launch 8-Wedge Figure-8 calibration", true},
			{"7 SAVE", "Save magnetic finder snapshot", true},
			{"Esc/8", "Return to Home Menu", true},
			{"R", "Cycle SIM scenario (in SIM mode)", false},
		},
	}
}

func helpForVibFFT(v VibView) ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "VIBRATION FFT (" + v.Label() + ")",
		Summary: [2]string{
			"100 Hz Hann Radix-2 FFT, RPM, ISO 10816 A-F",
			"& IMUVibNet-1D rotating machinery diagnosis.",
		},
		Keys: []HelpKeyHint{
			{"4/F/X", "Cycle FFT axis (MAG / X / Y / Z)", true},
			{"5 HOLD", "Toggle magenta Peak-Hold envelope", true},
			{"Spc/Del", "Reset Peak-Hold markers cleanly", false},
			{"6/Tab", "Cycle view: FFT / WAVE / WATERFALL", true},
			{"Z/C", "Previous / next FFT visualization", false},
			{"7 SHPR", "Jump to 3D-Printer Input Shaper", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForCompass(calActive bool) ScreenHelp {
	k4 := HelpKeyHint{"4/Ent", "Start Figure-8 Hard/Soft-Iron cal", true}
	if calActive {
		k4 = HelpKeyHint{"4/Ent", "Finish & save Figure-8 calibration", true}
	}
	return ScreenHelp{
		ScreenTitle: "3D TILT COMPASS",
		Summary: [2]string{
			"Tilt-compensated True/Mag heading, cardinal",
			"rose, magnetic dip angle & field distortion.",
		},
		Keys: []HelpKeyHint{
			k4,
			{"5/Z", "Decrease magnetic declination (-1d)", true},
			{"6/C", "Increase magnetic declination (+1d)", true},
			{"7 HORZ", "Jump to 3D Horizon & Bubble Level", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}

func helpForSavedList() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SAVED & CSV EXPORTS",
		Summary: [2]string{
			"Manage .imujson snapshots, Black-Box dumps &",
			"sandboxed CSV exports in ~/imu-studio/.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Move cursor through saved captures", false},
			{"Enter", "Open Action Sheet (Replay/CSV/MD)", false},
			{"4 SAVE", "Save a fresh manual IMU snapshot", true},
			{"5/Spc", "Mark/unmark [x] for batch delete", true},
			{"6 CSV", "Export live telemetry CSV file", true},
			{"7/Del", "Delete selected (2-step confirm)", true},
			{"Esc/8", "Clear marks or return to Home Menu", true},
		},
	}
}

func helpForSavedAction() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SAVED ACTION SHEET",
		Summary: [2]string{
			"Run offline Replay, CSV/Markdown export, live",
			"machine compare, or delete on this capture.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select action (Replay/CSV/MD/Cmp/Del)", false},
			{"4/Ent", "Execute highlighted capture action", true},
			{"Esc/8", "Close Action Sheet back to list", true},
			{"H", "Show or hide this Help window", false},
		},
	}
}

func helpForSavedReplay() ScreenHelp {
	return ScreenHelp{
		ScreenTitle: "SAVED REPLAY VIEWER",
		Summary: [2]string{
			"Offline 128-pt FFT, 3-axis Wave & G-G plot",
			"for saved snapshots and Black-Box ring dumps.",
		},
		Keys: []HelpKeyHint{
			{"4/Tab", "Cycle view: FFT -> WAVE -> G-G", true},
			{"Z/C", "Previous / next Replay view", false},
			{"5 CSV", "Export this capture to CSV", true},
			{"6 MD", "Export diagnostic Markdown report", true},
			{"Esc/8", "Close Replay back to Saved list", true},
		},
	}
}

func helpForSettings(expert bool) ScreenHelp {
	title := "SETTINGS (SIMPLE)"
	if expert {
		title = "SETTINGS (EXPERT)"
	}
	return ScreenHelp{
		ScreenTitle: title,
		Summary: [2]string{
			"Configure Mode, mount, rate, audio, tamper,",
			"Black-Box RAM, Moonraker & opt-in --mcp.",
		},
		Keys: []HelpKeyHint{
			{"F/X", "Select setting row (11 options)", false},
			{"4/Ent", "Toggle or increment selected value", true},
			{"Z/C", "Decrement / increment selected row", false},
			{"5 DFLT", "Reset all settings to safe defaults", true},
			{"6 RSTC", "Reset mag & gyro calibration", true},
			{"7 BIAS", "Run stationary gyro bias cal", true},
			{"Esc/8", "Return to Home Menu", true},
		},
	}
}
