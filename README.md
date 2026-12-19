# IMU Studio (`imu-studio` v0.3.1) — 9-DoF Inertial Engineering, Vibration FFT, Magnetics, Tap X-Ray, Bio/BCG & 3D Magic Wand Lab for CardputerZero

A pure-Go (`CGO_ENABLED=0`) **non-root 9-DoF inertial engineering, mechanical vibration FFT, magnetic anomaly / metal finder, 3D tilt-compensated compass, seismograph tamper guard, and Everyday-Carry (EDC) physics lab** built for **M5Stack CardputerZero** (`320×170` RGB565 LCD, non-root Linux IIO sysfs `Pread` adapters for onboard **`BMI270`** 6-axis accelerometer/gyroscope and **`BMM150`** 3-axis magnetometer, with deterministic `--sim` fallback).

Combines **Smart Boot `AutoBaselineWarmup`**, **8 Guided 3-Step Quick Missions** (including **#7 `Wall / Tank Tap X-Ray`** and **#8 `3D Air Magic Wand`**), a gimbal-lock-free **3D Artificial Horizon, 2D Bubble Level & 3D Quaternion Wireframe Cube (`MadgwickAHRS`)**, **Magnetic Metal / Stud / Tracker Finder** with Hard/Soft-Iron **`MagCalibration`**, **`100 Hz` Hann-windowed Radix-2 Vibration FFT & `ISO10816Grade (A–F)`**, **Tilt-Compensated 3D Compass**, **Dual-Axis Klipper/K1C Input Shaper (`DualShaperBundle` X+Y `printer.cfg` + read-only Moonraker status)**, **`STALTADetector` Seismograph & Silent Tamper Guard**, **5 s-pre / 10 s-post RAM Black-Box `PreTriggerRing` & In-App Replay Viewer**, **Software Gait Pedometer (`StepCounter`)**, **G-Force Traction Circle & Drop Shock Logger**, **`MachineProfile` Baseline Drift Monitor**, **Secret `KnockMatcher`**, **Dual-Modal Wall/Material Tap X-Ray (`TapCaptureBuffer` + `IMUTapNet-1D` + `BMM150` stud fusion)**, **Contactless Ballistocardiography (BCG) Pulse/Breathing + Soldering Hand-Steadiness + Desk `KeystrokeSideChannel` Demo (`IMUBioNet-1D`, non-medical educational lab)**, **3D Air-Writing Magic Wand (`StrokeRecorder` + `IMUGestureNet-1D` + Custom 16D SupCon Spells)**, an embedded **6-model Pure-Go INT8 `.czml` Neural Suite (Domains `17–22`, ~48 KB)**, **`StudioEventBus`** (`radio-bridge` `StudioIMU` automation with `imu_gesture` matching), and an **opt-in 30-tool MCP server**.

See the interactive step-by-step hardware guide, MEMS/Madgwick/FFT/Input-Shaper/STA-LTA/Tap/BCG/Wand theory, 6-model Neural Suite deep dive, and live 4-tab browser **IMU Sensor Lab** in **[../learning-portal/](../learning-portal/)**.

---

## On-Device 6-Model INT8 `.czml` Neural Suite (Domains `17–22`, ~48 KB, `0 allocs/op`)

All six neural models are trained offline with PyTorch Quantization-Aware Training (QAT, `DynActQ`), compiled in via `//go:embed`, SHA-256 verified on load, parity-checked against the Python INT8 reference (`<= 1e-4`), and execute at **`0 B/op, 0 allocs/op`** using pre-allocated Go workspaces on CardputerZero's ARM Cortex-A53:

| Model | `.czml` Domain | Architecture & Input | Purpose |
| --- | --- | --- | --- |
| **`IMUVibNet-1D`** | Domain `17` | Depthwise-Separable 1D-CNN (`[4×64]`) over `100 Hz` triaxial FFT + envelope | Classifies rotating machinery & 3D-printer vibration health (`Quiet_Desk`, `Fan_Balanced`, `Fan_Imbalance`, `Motor_Bearing_Wear`, `3DPrinter_Resonance`, etc.) + **16D SupCon embedding** for `MachineProfile` wear drift tracking. |
| **`IMUTamperNet-1D`** | Domain `18` | Dilated 1D-TCN (`[6×32]`, `d = 1, 2, 4`) over rolling 6-axis linear-accel + gyro | Distinguishes physical security & handling events (`Still_Guarded`, `Footstep_Floor`, `Door_Vibration`, `Knock_Tap`, `Pickup_Theft`, `Drop_Shock`) to eliminate false alarms on Desk Tamper Guard. |
| **`IMUMagAnomalyAE`** | Domain `19` | Unsupervised Symmetric INT8 Autoencoder (`24→36→18→8→18→36→24`) | Computes calibrated reconstruction error **`AnomalyZ >= 3.2σ`** from `|B|`, magnetic inclination dip, spatial gradient, and `50/60 Hz` AC ripple to flag hidden magnets, trackers, studs, or live wiring (`MAG_ANOMALY`). |
| **`IMUTapNet-1D`** | Domain `20` | Depthwise-Separable 1D-CNN (`[4×64]`) fusing `TapCaptureBuffer` ring-down + `BMM150` `ΔµT` | Classifies structural tap impulses (`Solid_Concrete`, `Hollow_Drywall`, `Wood_Stud`, `Metal_Stud_Pipe`, `Empty_Tank_Drum`, `Loose_Joint`), estimates **`Hollowness%`** & decay **`τ`**, and emits a **16D SupCon** surface embedding (`TAP_MATERIAL`). |
| **`IMUBioNet-1D`** | Domain `21` | Dilated 1D-TCN (`[4×64]`, `d = 1, 2, 4`) over bandpass micro-accel + gyro tremor | Scores contactless **BCG** cardiac/respiratory signal quality (`0.7–3.0 Hz` / `0.15–0.5 Hz`), **`4–12 Hz` physiological hand tremor** steadiness, and **desk keystroke vibration** bursts (**non-medical educational lab**). |
| **`IMUGestureNet-1D`** | Domain `22` | Depthwise-Separable 1D-CNN (`[6×32]`) over arc-length-resampled 3D `StrokeRecorder` trajectories | Classifies speed-invariant 3D air-writing spells (`Circle_CW`, `Circle_CCW`, `Figure_8`, `Z_Slash`, `Checkmark`, `Triangle`, `Up_Flick`, `Down_Flick`) + **16D SupCon embedding** for custom user spells (`GESTURE_MATCH`). |

- **Hot-Swap Model Overrides**: Drop custom SHA-256-verified `.czml` files into `~/.config/imu-studio/models/` (`imu_vib_v1.czml`, `imu_tamper_v1.czml`, `imu_mag_ae_v1.czml`, `imu_tap_v1.czml`, `imu_bio_v1.czml`, `imu_gesture_v1.czml`) to override embedded weights without recompiling (safe automatic fallback on mismatch). Inspect all 6 models and digests via **`imu_neural_suite`**.

---

## Features

### Simple Mode (7 Everyday Screens + Smart Auto-Baseline + 8 Guided 3-Step Quick Missions)
1. **Smart Boot `AutoBaselineWarmup`**: On startup, if CardputerZero rests still (`|gyro| < 1.5 °/s`), automatically trims `BMI270` zero-rate gyro bias and ambient floor before displaying `CAL OK` (safely deferring if moving during boot).
2. **Quick Missions (8 Guided 3-Step Physical Wizards)**:
   - **#1 Level a Shelf / Frame (`MadgwickAHRS`)**: Tares a reference plane, locks the 2D bubble level + precision pitch/roll readout (`±0.1°`), and turns emerald when dead-level.
   - **#2 Find Wall Studs, Metal & Hidden Magnets**: Tares ambient Earth magnetic field (`~45–55 µT`), sweeps calibrated `ΔµT` + **`IMUMagAnomalyAE`** Z-score to locate nails, steel studs, hidden trackers/magnets, or `50/60 Hz` energized wiring.
   - **#3 Check Fan / Motor / Bearing Health**: Captures a **3-second averaged `100 Hz` vibration FFT**, integrates `10–50 Hz` velocity RMS (`mm/s`), scores **`ISO10816Grade (A–F)`**, and runs **`IMUVibNet-1D`** fault classification.
   - **#4 Arm Silent Desk / Laptop Tamper Guard**: Runs a **4-second physical settle countdown**, calibrates floor tremor baseline, arms **`STALTADetector`** + **`IMUTamperNet-1D`** + **Black-Box `PreTriggerRing`** in **silent stealth mode** (audio alarms `OFF` by default), and logs `TAMPER_ALERT` / `DROP_SHOCK` / `BLACKBOX_SAVED` events.
   - **#5 Calibrate Compass & Gyro Bias (8-Wedge Wheel)**: Step 1 captures stationary `BMI270` gyroscope zero-rate bias; Step 2 guides a 3D figure-8 sweep around a live **8-Wedge Compass Calibration Wheel** to fit `BMM150` Hard-Iron / Soft-Iron **`MagCalibration`**.
   - **#6 Learn Machine Vibration Baseline (3 s FFT + QWERTY Naming)**: Captures a **3-second averaged FFT**, opens the built-in **QWERTY keyboard namer**, and saves a healthy **`MachineProfile`** (`~/.config/imu-studio/machines.json`, `0600`) so future inspections flag mechanical wear drift (`VIB_FAULT`).
   - **#7 Wall / Tank Tap X-Ray (`TapCaptureBuffer` + `IMUTapNet-1D`)**: Press CardputerZero flat against drywall, concrete, a metal tank, or a wooden beam, knock beside the chassis, and fuse the `0.64 s` structural ring-down decay **`τ`**, drum mode `f₀`, and `BMM150` magnetic stud delta into a live **`Hollowness%`** and material verdict (`TAP_MATERIAL`) — with custom material enrollment!
   - **#8 3D Air Magic Wand (`StrokeRecorder` + `IMUGestureNet-1D`)**: Hold the capture key, draw a 3D spell in mid-air (`Circle_CW`, `Figure_8`, `Z_Slash`, `Checkmark`, or your own custom 16D SupCon spell), and fire **`GESTURE_MATCH`** events (`imu_gesture`) over `StudioEventBus` to trigger `radio-bridge` IR/Wi-Fi/IMU automations!
3. **3D Artificial Horizon, 2D Bubble Level & 3D Wireframe Cube**: Aviation-style pitch/roll horizon fused by quaternion **`MadgwickAHRS`** (zero gimbal lock), 2D spirit-level bullseye, split precision readout, and a real-time **3D Quaternion Wireframe Cube** (`Tab` 4th view, rotated via `q·v·q⁻¹`), plus one-key `TARE` and mount-axis orientation selector.
4. **Magnetic Metal, Stud & Tracker Finder**: Live `|B|` (`µT`), Earth-field delta `ΔµT`, magnetic inclination dip angle, `50/60 Hz` AC hum indicator, **`IMUMagAnomalyAE`** `AnomalyZ` meter, and optional audio Geiger ticks (`OFF` by default).
5. **100 Hz Vibration FFT & ISO 10816 Health**: Live `0–50 Hz` Hann-windowed Radix-2 FFT spectrum, peak frequency (`Hz` & `RPM`), acceleration RMS (`g`), integrated velocity RMS (`mm/s`), crest factor, **`ISO10816Grade (A–F)`** pill, and **`IMUVibNet-1D`** diagnosis.
6. **Tilt-Compensated 3D Compass**: Hard/Soft-Iron calibrated heading (`0–360°`) tilt-compensated by `MadgwickAHRS` roll/pitch, cardinal rose, magnetic dip angle, declination offset, and `CAL` status badge (`8-wedge` visual calibrator).
7. **Saved Captures, Black-Box `PreTriggerRing` & In-App Replay Viewer**: Sandboxed management of `5 s pre + 10 s post` RAM Black-Box dumps and timestamped 9-DoF / FFT / event CSV captures strictly inside `~/imu-studio/exports/` (`0600`), with an **In-App Replay Viewer** (`TabSaved` Smart Action Sheet) to scrub waveforms and inspect peak events directly on the `320×170` LCD.
8. **Settings**: Simple/Expert Mode toggle, mount preset (`Flat`, `Vertical`, `Printer-X`, `Printer-Y`), magnetic declination, tamper sensitivity, Black-Box `PreTriggerRing` auto-arm toggle, silent/stealth Geiger toggle (`OFF` by default), calibration reset, and **MCP Server (`--mcp`, disabled by default)**.

### Expert Mode (+9 Engineering & Unconventional EDC Labs)
9. **Seismograph & Tamper Guard (`STALTADetector`)**: Multi-axis scrolling seismic trace plotting short-term vs. long-term energy ratios (`STA/LTA`), **`IMUTamperNet-1D`** live class probabilities, Black-Box `PreTriggerRing` status, arm/disarm state, and event timestamp log.
10. **Dual-Axis 3D-Printer Input Shaper Lab (`DualShaperBundle` — Klipper / K1C)**: High-contrast `0–50 Hz` resonance sweep analyzer for **paired X + Y axes** producing a ready-to-paste Klipper `printer.cfg` `[input_shaper]` bundle (`shaper_type_x/y`, `shaper_freq_x/y`, global `[printer] max_accel = min(X, Y)`, predicted residual ringing %), plus an opt-in **read-only Moonraker status probe** (`confirm_net: true` in MCP).
11. **G-Force Traction Circle, Drop Shock Logger & Software Pedometer (`StepCounter`)**: Real-time 2D lateral/longitudinal G-G friction circle (`±2g` / `±4g` / `±8g` scale), peak-hold cornering/braking vectors, automatic high-G `DROP_SHOCK` impulse capture, and a zero-alloc **`0.8–3.2 Hz` bandpass gait pedometer** tracking step count, cadence (`spm`), and alternating stride symmetry (`%`).
12. **Machine Baseline & Wear Drift (`MachineProfile`)**: Side-by-side comparison of live machinery vibration against saved healthy baselines using velocity RMS ratio, dominant frequency shift, and **`IMUVibNet-1D`** 16D SupCon cosine drift.
13. **Raw 9-DoF IIO Telemetry Inspector**: Direct engineering readout of calibrated & raw `BMI270` (`ax, ay, az` in `g`/`m/s²`, `gx, gy, gz` in `°/s`, die temp) and `BMM150` (`mx, my, mz` in `µT`), sample rate (`Hz`), and IIO sysfs health.
14. **Secret Knock Rhythm Matcher (`KnockMatcher`)**: High-pass jerk (`da/dt`) tap detector that enrolls a custom 3–8 knock rhythm and emits **`KNOCK_MATCH`** events (usable with `radio-bridge` to unlock actions, dump Black-Box telemetry, or arm tamper watch without touching the keyboard).
15. **Wall / Material Tap X-Ray Lab (`TapCaptureBuffer` + `IMUTapNet-1D`)**: Dual-modal structural impact inspection fusing `100 Hz` accelerometer ring-down decay **`τ`** and dominant flexural drum frequency `f₀` with calibrated `BMM150` magnetic `ΔµT` to separate hollow drywall, solid concrete, wood studs, metal studs/pipes, empty tanks, and loose joints — plus 16D SupCon custom material enrollment & comparison.
16. **Contactless BCG Pulse/Breathing, Soldering Hand-Steadiness & Desk Keystroke Side-Channel Lab (`IMUBioNet-1D`)**:
    - **BCG Mode**: Measures micro-scale (`3–15 mg`) sternum/wrist aortic recoil (`0.7–3.0 Hz` pulse BPM + `0.15–0.5 Hz` respiratory rate).
    - **Soldering Hand-Steadiness Mode**: Measures `4–12 Hz` physiological hand tremor RMS (`mg` / `°/s`) and steadiness grade (`0–100`) before fine-pitch SMD rework.
    - **Keystroke Side-Channel Demo (`KeystrokeSideChannel`)**: Local-only security awareness demo displaying desk flexural typing bursts and inter-keystroke interval (`IKI`) Shannon timing entropy without ever decoding, logging, or transmitting typed characters.
    - **Non-Medical Disclaimer**: Strictly experimental and educational — **NOT** a medical device and never intended for clinical diagnosis or patient monitoring.
17. **3D Air-Writing Magic Wand & Custom Spells (`StrokeRecorder` + `IMUGestureNet-1D`)**: Captures quaternion-stabilized 3D hand trajectories resampled to `32` equidistant arc-length points (invariant to draw speed), matches built-in spells (`Circle_CW`, `Circle_CCW`, `Figure_8`, `Z_Slash`, `Checkmark`, `Triangle`, `Up_Flick`, `Down_Flick`) or user-enrolled 16D SupCon custom spells, and emits **`GESTURE_MATCH`** (`imu_gesture`) on `StudioEventBus`.

---

## Controls (`320×170` CardputerZero)

| Key | Action |
| --- | --- |
| `F` / `X` | Move up / down (Home, Missions, Machine Profiles, Exports/Replay, Settings, or adjust scale/sensitivity) |
| `Z` / `C` | Adjust declination, axis selection, FFT cursor, Replay scrub cursor, or step through Mission wizards |
| `Tab` | Switch sub-views (e.g., `Horizon / Bubble / Split / 3D Cube`, `FFT / Velocity`, `Single / Dual X+Y Shaper`, `Traction / Drop Log / Pedometer`, `BCG / Tremor / Side-Channel`) |
| `Enter` | Open screen / start Quick Mission / capture Tap X-Ray or 3D Wand stroke / open Saved Replay Smart Action Sheet / confirm action |
| `Esc` | Back (exits active screen/mission/replay cleanly; on Home exits app) |
| `4`..`8` | Bottom softkeys aligned above physical keys `4`–`8` (context-sensitive: `TARE`, `ARM`, `CAL`, `BBOX`, `ENROLL`, `EXPORT`, `EXPERT`, etc.) |
| `H` / `Q` / `R` | **Context-Aware Help** modal (adapts to active tab/sub-state with cyan softkey & amber hotkey badges; `Z`/`C` pages) / Quit immediately / Cycle `--sim` demo scenario |

---

## Opt-In MCP Server (`--mcp` over SSH) & `radio-bridge`

Disabled by default (`mcp_enabled: false` in `~/.config/imu-studio/config.json`). Enable **MCP Server (`--mcp`)** inside **Settings**, then connect an AI agent over SSH:

```bash
ssh zhenya@cardputerzero /usr/share/APPLaunch/bin/imu-studio --mcp
```

### Exposed MCP Tools (30)

| Group | Tool Name | Key Parameters & Safety Gates | Description |
| --- | --- | --- | --- |
| **Sensing & Attitude (6)** | `imu_status` | *(none)* | Hardware/IIO/SIM state, `AutoBaselineWarmup`, sample rate, mount preset, calibration flags, loaded `.czml` models & SHA-256 digests |
| | `imu_read_9dof` | *(none)* | Instantaneous calibrated `BMI270` accel (`g`), gyro (`°/s`), die temp, and `BMM150` mag (`µT`) sample |
| | `imu_attitude_snapshot` | *(none)* | Quaternion `MadgwickAHRS` orientation (`qw..qz`), Euler pitch/roll/yaw (`°`), tare status, level error |
| | `imu_compass_read` | *(none)* | Tilt-compensated heading (`0–360°`), cardinal bearing, magnetic dip angle, declination, calibration quality |
| | `imu_tare_attitude` | *(none)* | Zeroes the current physical orientation as the reference plane (`q_tare`) for Horizon, Bubble Level & 3D Cube |
| | `imu_mount_set` | `preset` | Selects physical mounting rotation (`flat`, `vertical`, `printer_x`, `printer_y`) applied to all axes |
| **Vibration & Engineering (5)** | `imu_vib_snapshot` | *(none)* | Live `100 Hz` FFT peak `Hz`/`RPM`, accel RMS, velocity RMS (`mm/s`), crest factor, `ISO10816Grade`, `IMUVibNet-1D` class & 16D embedding |
| | `imu_shaper_analyze` | *(none)* | Computes single-axis Klipper `InputShaperRecommendation` (`ZV`/`MZV`/`EI`, `shaper_freq`, residual %, max accel) |
| | `imu_shaper_dual` | `action` (`status\|record_x\|record_y\|export_cfg\|moonraker_status\|clear`), `name`, `moonraker_url`, **`confirm_net: true`** (for `moonraker_status`) | Paired X+Y Klipper/K1C Input Shaper workflow (`DualShaperBundle` `printer.cfg` export) & read-only Moonraker status probe |
| | `imu_machines_compare` | `name` *(optional)* | Compares live vibration metrics & 16D SupCon embedding against saved `MachineProfile` baselines |
| | `imu_machines_manage` | `action` (`status\|learn\|delete\|clear`), `name`, **`confirm: true`** (for `delete`/`clear`) | Manages saved machine vibration baselines in `~/.config/imu-studio/machines.json` (`0600`) |
| **Magnetics, Security, Gait & Events (8)** | `imu_mag_scan` | *(none)* | Calibrated `|B|`, Earth-field `ΔµT`, inclination dip, `50/60 Hz` AC ripple, and `IMUMagAnomalyAE` `AnomalyZ` |
| | `imu_mag_tare` | *(none)* | Captures ambient background magnetic vector as the zero reference for Metal/Stud/Tracker sweeps |
| | `imu_tamper_status` | *(none)* | `STALTADetector` ratio, armed state, silent mode status, `IMUTamperNet-1D` probabilities, recent alert log |
| | `imu_tamper_arm` | `armed` (bool), `sensitivity` (`low\|medium\|high`) | Arms or disarms Desk Tamper Guard with specified `STA/LTA` sensitivity (always silent stealth by default) |
| | `imu_gforce_status` | `action` (`status\|reset`) | Returns live & peak lateral/longitudinal G-Force traction metrics and `DROP_SHOCK` impact log (or resets peaks) |
| | `imu_knock_status` | `action` (`status\|enroll\|clear`) | Inspects `KnockMatcher` state/matches, starts rhythm enrollment, or clears enrolled knock pattern |
| | `imu_pedometer_status` | `action` (`status\|reset`) | Software gait `StepCounter` total steps, rolling cadence (`spm`), and alternating stride symmetry `%` |
| | `imu_events_poll` | `since_id`, `limit` | Cursor-based `StudioEventBus` feed (`TAMPER_ALERT`, `DROP_SHOCK`, `MAG_ANOMALY`, `VIB_FAULT`, `KNOCK_MATCH`, `BLACKBOX_SAVED`, `TAP_MATERIAL`, `GESTURE_MATCH`) |
| **Unconventional EDC & Neural Suite (4)** | `imu_tap_inspect` | `action` (`status\|enroll\|compare\|clear`), `label` | Dual-modal Wall/Material Tap X-Ray (`TapCaptureBuffer` + `IMUTapNet-1D` + `BMM150` stud fusion: `Hollowness%`, `τ`, material class, custom surface library) |
| | `imu_bio_assess` | `mode` (`bcg\|tremor\|sidechannel`) | Non-medical `IMUBioNet-1D` micro-motion assessment: contactless BCG pulse/breath, `4–12 Hz` soldering hand-steadiness, or local desk `KeystrokeSideChannel` timing entropy |
| | `imu_gesture_assess` | `action` (`status\|capture\|enroll\|clear`), `name` | 3D Air-Writing Magic Wand (`StrokeRecorder` + `IMUGestureNet-1D`): capture/classify spells, enroll custom 16D SupCon spells, or clear custom spell library |
| | `imu_neural_suite` | *(none)* | Inspects all 6 embedded `.czml` models (Domains `17–22`), versions, byte sizes, SHA-256 digests, class labels, and hot-swap override status |
| **Calibration, Black-Box & Storage (7)** | `imu_calibration_status` | *(none)* | Reports gyro zero-rate bias, Hard-Iron offset (`b_hard`), Soft-Iron scale (`S_soft`), and calibration timestamps |
| | `imu_calibration_gyro_bias` | *(none)* | Samples stationary `BMI270` readings to compute and persist fresh 3-axis gyroscope bias offsets |
| | `imu_calibration_reset` | **`confirm: true`** | Resets stored gyro and Hard/Soft-Iron magnetometer calibration back to factory defaults |
| | `imu_blackbox_control` | `action` (`status\|arm\|disarm\|dump_now`), `reason` | Controls `5 s pre + 10 s post` RAM `PreTriggerRing` Black-Box auto-recorder and triggers immediate incident CSV dumps |
| | `imu_export_csv` | `name` | Exports sandboxed 9-DoF / FFT / event telemetry CSV into `~/imu-studio/exports/` (`0600`) |
| | `imu_captures_list` | *(none)* | Lists saved CSV and Black-Box capture files inside `~/imu-studio/exports/` |
| | `imu_captures_delete` | `name`, **`confirm: true`** | Sandboxed deletion strictly inside `~/imu-studio/exports/` (rejects path traversal) |

### `radio-bridge` Integration (`StudioIMU`)

`imu-studio` is registered as `StudioIMU ("imu-studio")` in `radio-bridge`:
- **Match fields**: `imu_event` (`TAMPER_ALERT`, `DROP_SHOCK`, `MAG_ANOMALY`, `VIB_FAULT`, `KNOCK_MATCH`, `BLACKBOX_SAVED`, `TAP_MATERIAL`, `GESTURE_MATCH`), `imu_machine`, and **`imu_gesture`** (case-insensitive exact match for built-in spells like `"Circle_CW"`, `"Z_Slash"`, `"Figure_8"` or user-enrolled custom spell names!).
- **Allowlisted actions**: `imu_vib_snapshot` (non-TX), `imu_export_csv` (non-TX), `imu_tamper_arm` (non-TX), and `imu_blackbox_control` (non-TX — e.g., cross-studio `wifi-studio` `MOTION_DETECTED` or `imu-studio` `GESTURE_MATCH` / `TAMPER_ALERT` triggering `dump_now`, or waving `Circle_CW` / `Z_Slash` to trigger `ir-studio` `ir_transmit_button` or `wifi-studio` `wifi_wol_send` with `confirm_tx: true`).

---

## Build & Deploy

```bash
cd imu-studio
go test -race -cover ./...
bash scripts/build_deb.sh
# Install on CardputerZero (non-root execution via APPLaunch):
scp dist/imu-studio_0.3.1-1_arm64.deb zhenya@cardputerzero:/tmp/
ssh zhenya@cardputerzero "sudo dpkg -i /tmp/imu-studio_0.3.1-1_arm64.deb"
```
