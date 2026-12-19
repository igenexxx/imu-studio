package imudrv

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"imu-studio/internal/config"
	"imu-studio/internal/imudsp"
)

func writeFakeIIOFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxIIOTransportDiscoveryScaleAndDecimation(t *testing.T) {
	root := t.TempDir()
	dev0 := filepath.Join(root, "iio:device0")
	dev1 := filepath.Join(root, "iio:device1")
	dev2 := filepath.Join(root, "iio:device2")

	// BMI270 fake sysfs node.
	writeFakeIIOFile(t, dev0, "name", "bmi270\n")
	writeFakeIIOFile(t, dev0, "in_accel_scale", "0.00059855\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_scale", "0.00106526\n")
	writeFakeIIOFile(t, dev0, "in_accel_sampling_frequency", "100\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_sampling_frequency", "100\n")
	writeFakeIIOFile(t, dev0, "in_accel_x_raw", "-16384\n")
	writeFakeIIOFile(t, dev0, "in_accel_y_raw", "0\n")
	writeFakeIIOFile(t, dev0, "in_accel_z_raw", "0\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_x_raw", "100\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_y_raw", "-50\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_z_raw", "25\n")
	writeFakeIIOFile(t, dev0, "in_temp_scale", "0.001953125\n")
	writeFakeIIOFile(t, dev0, "in_temp_offset", "11776\n")
	writeFakeIIOFile(t, dev0, "in_temp_raw", "5120\n") // (5120+11776)*0.001953125 = 33.0 C

	// BMM150 fake sysfs node (scale in Gauss -> *100 for µT).
	writeFakeIIOFile(t, dev1, "name", "bmm150\n")
	writeFakeIIOFile(t, dev1, "in_magn_scale", "0.000625\n") // 0.0625 µT/LSB
	writeFakeIIOFile(t, dev1, "in_magn_sampling_frequency", "10\n")
	writeFakeIIOFile(t, dev1, "in_magn_x_raw", "400\n")  // 25.0 µT
	writeFakeIIOFile(t, dev1, "in_magn_y_raw", "-160\n") // -10.0 µT
	writeFakeIIOFile(t, dev1, "in_magn_z_raw", "640\n")  // 40.0 µT

	// M5IOE1 aux board temp & rail voltage node.
	writeFakeIIOFile(t, dev2, "name", "m5ioe1\n")
	writeFakeIIOFile(t, dev2, "in_temp_scale", "0.01\n")
	writeFakeIIOFile(t, dev2, "in_temp_offset", "0\n")
	writeFakeIIOFile(t, dev2, "in_temp_raw", "3650\n") // 36.5 C
	writeFakeIIOFile(t, dev2, "in_voltage0_scale", "1.0\n")
	writeFakeIIOFile(t, dev2, "in_voltage0_raw", "5012\n") // 5012 mV

	tr, err := NewLinuxIIOTransportWithRoot(root)
	if err != nil {
		t.Fatalf("NewLinuxIIOTransportWithRoot error: %v", err)
	}
	defer func() { _ = tr.Close() }()

	if tr.IsSim() {
		t.Fatal("LinuxIIOTransport.IsSim must be false")
	}
	ctx := context.Background()
	info, err := tr.SensorInfo(ctx)
	if err != nil {
		t.Fatalf("SensorInfo error: %v", err)
	}
	if info.AccelDev != "iio:device0" || info.MagDev != "iio:device1" || info.AuxDev != "iio:device2" {
		t.Fatalf("unexpected devices: %+v", info)
	}
	if math.Abs(float64(info.MagScaleUT-0.0625)) > 1e-6 {
		t.Fatalf("MagScaleUT = %v, want 0.0625", info.MagScaleUT)
	}

	// Tick 0: mag fresh (0 % 10 == 0) and aux fresh (0 % 50 == 0).
	s0, err := tr.ReadSample(ctx)
	if err != nil {
		t.Fatalf("ReadSample tick 0 error: %v", err)
	}
	if !s0.MagFresh {
		t.Fatal("expected MagFresh=true on tick 0")
	}
	if math.Abs(float64(s0.AccelMS2[0]+GravityMS2)) > 0.02 {
		t.Errorf("AccelMS2[0] = %v, want ~-%v", s0.AccelMS2[0], GravityMS2)
	}
	if math.Abs(float64(s0.MagUT[0]-25.0)) > 0.01 || math.Abs(float64(s0.MagUT[1]+10.0)) > 0.01 {
		t.Errorf("MagUT = %v, want [25 -10 40]", s0.MagUT)
	}
	if math.Abs(float64(s0.IMUTempC-33.0)) > 0.1 || math.Abs(float64(s0.BoardTempC-36.5)) > 0.1 || s0.RailMV != 5012 {
		t.Errorf("aux temps/rail = (%v, %v, %v)", s0.IMUTempC, s0.BoardTempC, s0.RailMV)
	}

	// Tick 1..9: MagFresh must be false while cached MagUT persists.
	s1, err := tr.ReadSample(ctx)
	if err != nil {
		t.Fatalf("ReadSample tick 1 error: %v", err)
	}
	if s1.MagFresh || s1.MagUT != s0.MagUT {
		t.Fatalf("tick 1 MagFresh=%v MagUT=%v, want false and cached", s1.MagFresh, s1.MagUT)
	}

	// Advance to tick 10: MagFresh must become true again.
	for range 8 {
		if _, err := tr.ReadSample(ctx); err != nil {
			t.Fatal(err)
		}
	}
	s10, err := tr.ReadSample(ctx)
	if err != nil || !s10.MagFresh {
		t.Fatalf("tick 10 expected MagFresh=true, got err=%v fresh=%v", err, s10.MagFresh)
	}

	// Context cancellation & close error paths.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := tr.ReadSample(cctx); err == nil {
		t.Fatal("expected context error on canceled ReadSample")
	}
	if _, err := tr.SensorInfo(cctx); err == nil {
		t.Fatal("expected context error on canceled SensorInfo")
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	if err := tr.Close(); err != nil {
		t.Fatalf("idempotent Close error: %v", err)
	}
	if _, err := tr.ReadSample(ctx); err == nil {
		t.Fatal("expected error reading closed transport")
	}
}

func TestLinuxIIOTransportMissingDeviceAndParserEdgeCases(t *testing.T) {
	if _, err := NewLinuxIIOTransportWithRoot(t.TempDir()); err == nil {
		t.Fatal("expected error when bmi270 is absent")
	}
	if _, err := NewLinuxIIOTransportWithRoot(filepath.Join(t.TempDir(), "nonexistent")); err == nil {
		t.Fatal("expected error for missing sysfs root")
	}

	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"-16384\n", -16384, true},
		{"  +42 \r\n", 42, true},
		{"0", 0, true},
		{"   ", 0, false},
		{"abc", 0, false},
		{"-", 0, false},
	}
	for _, tc := range cases {
		got, ok := parseIntBytes([]byte(tc.in))
		if ok != tc.ok || got != tc.want {
			t.Errorf("parseIntBytes(%q) = (%d,%v), want (%d,%v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestSimTransportAllScenesPhysics(t *testing.T) {
	ctx := context.Background()
	sim := NewSimTransport(SceneQuietDesk)
	if !sim.IsSim() {
		t.Fatal("SimTransport.IsSim must be true")
	}
	info, err := sim.SensorInfo(ctx)
	if err != nil || !info.IsSim || info.AccelHz != 100 {
		t.Fatalf("unexpected sim SensorInfo: %+v, err=%v", info, err)
	}

	// Verify SceneName, SceneCount, ParseSimScene, and AllSimScenes.
	scenes := AllSimScenes()
	if len(scenes) != 9 || int(SceneCount) != 9 {
		t.Fatalf("len(AllSimScenes) = %d (SceneCount=%d), want 9", len(scenes), SceneCount)
	}
	for _, sc := range scenes {
		if SceneName(sc) == "" {
			t.Errorf("empty SceneName for %d", sc)
		}
	}
	if SceneName(SimScene(99)) != "Quiet Desk" {
		t.Error("invalid scene fallback mismatch")
	}
	parseCases := []struct {
		raw  string
		want SimScene
		ok   bool
	}{
		{"quiet", SceneQuietDesk, true},
		{"fan", SceneFanImbalance, true},
		{"k1c", ScenePrinterResonance, true},
		{"magnet", SceneHiddenMagnet, true},
		{"tamper", SceneTamperPickup, true},
		{"slalom", SceneCarGForce, true},
		{"tap_hollow_wall", SceneTapHollowWall, true},
		{"bio_chest_pulse", SceneBioChestPulse, true},
		{"gesture_circle", SceneGestureCircle, true},
		{"nonexistent", SceneQuietDesk, false},
	}
	for _, tc := range parseCases {
		got, ok := ParseSimScene(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseSimScene(%q) = (%v,%v), want (%v,%v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}

	// Fan Imbalance must produce a clear 25 Hz FFT peak.
	sim.SetScene(SceneFanImbalance)
	if sim.Scene() != SceneFanImbalance {
		t.Fatal("SetScene/Scene mismatch")
	}
	var buf [imudsp.FFTSize]float32
	for i := range imudsp.FFTSize {
		s, err := sim.ReadSample(ctx)
		if err != nil {
			t.Fatal(err)
		}
		body := imudsp.RemapMountAxes(s.AccelMS2, config.MountLandscape)
		buf[i] = body[1] / GravityMS2
	}
	plan := imudsp.NewFFTPlan()
	var mag [imudsp.FFTBins]float32
	plan.ComputeMagnitude(&buf, &mag)
	vm := imudsp.ComputeVibMetrics(&mag, imudsp.NominalSampleRateHz)
	if math.Abs(float64(vm.PeakFreqHz-25.0)) > 1.5 {
		t.Errorf("SceneFanImbalance PeakFreqHz = %v, want ~25 Hz", vm.PeakFreqHz)
	}

	// Hidden Magnet must produce a strong magnetic norm surge > 150 µT.
	sim.SetScene(SceneHiddenMagnet)
	var maxMag float32
	for range 420 {
		s, err := sim.ReadSample(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if s.MagFresh {
			n := float32(math.Sqrt(float64(s.MagUT[0]*s.MagUT[0] + s.MagUT[1]*s.MagUT[1] + s.MagUT[2]*s.MagUT[2])))
			if n > maxMag {
				maxMag = n
			}
		}
	}
	if maxMag < 150 {
		t.Errorf("SceneHiddenMagnet peak norm = %v µT, want > 150 µT", maxMag)
	}

	// Exercise remaining scenes + Close.
	for _, sc := range []SimScene{SceneQuietDesk, ScenePrinterResonance, SceneTamperPickup, SceneCarGForce} {
		sim.SetScene(sc)
		for range 50 {
			if _, err := sim.ReadSample(ctx); err != nil {
				t.Fatalf("scene %v ReadSample error: %v", sc, err)
			}
		}
	}
	if err := sim.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := sim.ReadSample(ctx); err == nil {
		t.Fatal("expected error reading closed SimTransport")
	}

	// Out-of-range scene clamping and canceled context on SimTransport.
	simClamp := NewSimTransport(SimScene(-5))
	if simClamp.Scene() != SceneQuietDesk {
		t.Fatalf("clamped scene = %v, want SceneQuietDesk", simClamp.Scene())
	}
	simClamp.SetScene(SimScene(999))
	if simClamp.Scene() != SceneQuietDesk {
		t.Fatalf("SetScene out-of-range = %v, want SceneQuietDesk", simClamp.Scene())
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := simClamp.SensorInfo(cctx); err == nil {
		t.Fatal("expected canceled SensorInfo error")
	}
	if _, err := simClamp.ReadSample(cctx); err == nil {
		t.Fatal("expected canceled ReadSample error")
	}
}

func TestLinuxIIOTransportErrorPaths(t *testing.T) {
	// Missing gyro raw file must fail cleanly and close opened accel FDs.
	root := t.TempDir()
	dev0 := filepath.Join(root, "iio:device0")
	writeFakeIIOFile(t, dev0, "name", "bmi270\n")
	writeFakeIIOFile(t, dev0, "in_accel_x_raw", "0\n")
	writeFakeIIOFile(t, dev0, "in_accel_y_raw", "0\n")
	writeFakeIIOFile(t, dev0, "in_accel_z_raw", "0\n")
	if _, err := NewLinuxIIOTransportWithRoot(root); err == nil {
		t.Fatal("expected error when gyro raw files are missing")
	}

	// Corrupt integer in raw file must return parse error on ReadSample.
	writeFakeIIOFile(t, dev0, "in_anglvel_x_raw", "not_a_num\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_y_raw", "0\n")
	writeFakeIIOFile(t, dev0, "in_anglvel_z_raw", "0\n")
	writeFakeIIOFile(t, dev0, "in_accel_scale", "bad_float\n")
	tr, err := NewLinuxIIOTransportWithRoot(root)
	if err != nil {
		t.Fatalf("unexpected open error: %v", err)
	}
	defer func() { _ = tr.Close() }()
	if _, err := tr.ReadSample(context.Background()); err == nil {
		t.Fatal("expected parse error for corrupt gyro raw integer")
	}
	if _, err := readRawInt(nil, new([32]byte)); err == nil {
		t.Fatal("expected error for nil file descriptor")
	}
}

func FuzzParseIntBytes(f *testing.F) {
	for _, seed := range []string{"0", "-16384\n", " +42 ", "", "-", "999999999"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = parseIntBytes(data)
	})
}

func TestSimTransportV03EDCScenesPhysics(t *testing.T) {
	ctx := context.Background()

	// 1. SceneTapHollowWall: 28 Hz hollow tap impulse + ~+22 uT ferrous nail surge.
	tapSim := NewSimTransport(SceneTapHollowWall)
	tapBuf := imudsp.NewTapCaptureBuffer()
	var captured bool
	var maxMagNorm float32
	for range 200 {
		s, err := tapSim.ReadSample(ctx)
		if err != nil {
			t.Fatal(err)
		}
		body := imudsp.RemapMountAxes(s.AccelMS2, config.MountLandscape)
		dynG := [3]float32{body[0] / GravityMS2, body[1] / GravityMS2, body[2]/GravityMS2 - 1.0}
		if tapBuf.Push(dynG) {
			captured = true
		}
		if s.MagFresh {
			n := float32(math.Sqrt(float64(s.MagUT[0]*s.MagUT[0] + s.MagUT[1]*s.MagUT[1] + s.MagUT[2]*s.MagUT[2])))
			maxMagNorm = max(maxMagNorm, n)
		}
	}
	if !captured {
		t.Fatal("SceneTapHollowWall did not trigger TapCaptureBuffer")
	}
	var tapTensor [4 * imudsp.TapWindowLen]float32
	tm := tapBuf.ExtractTensor(&tapTensor)
	if tm.PeakG < 0.8 || tm.DecayMs < 140 || tm.DrumHz < 18 || tm.DrumHz > 38 {
		t.Errorf("SceneTapHollowWall TapMetrics = %+v, want PeakG>=0.8 DecayMs>=140 DrumHz~28", tm)
	}
	if maxMagNorm < 65.0 { // 48 uT Earth + ~22 uT nail = ~70 uT
		t.Errorf("SceneTapHollowWall peak MagNorm = %.1f uT, want >= 65 uT (+22 uT nail)", maxMagNorm)
	}

	// 2. SceneBioChestPulse: 68 BPM BCG + 14 BR/m breathing + quiet hand (Grade A).
	bioSim := NewSimTransport(SceneBioChestPulse)
	ahrs := imudsp.NewMadgwickAHRS(imudsp.DefaultMadgwickBeta)
	bio := imudsp.NewBioFilterBank()
	for range 800 {
		s, err := bioSim.ReadSample(ctx)
		if err != nil {
			t.Fatal(err)
		}
		acc := imudsp.RemapMountAxes(s.AccelMS2, config.MountLandscape)
		gyr := imudsp.RemapMountAxes(s.GyroRadS, config.MountLandscape)
		accG := [3]float32{acc[0] / GravityMS2, acc[1] / GravityMS2, acc[2] / GravityMS2}
		ahrs.Update6DoF(gyr[0], gyr[1], gyr[2], accG[0], accG[1], accG[2], 0.01)
		grav := ahrs.GravityVectorG()
		dynG := [3]float32{accG[0] - grav[0], accG[1] - grav[1], accG[2] - grav[2]}
		bio.Push100Hz(dynG, gyr, ahrs.Euler().PitchDeg)
	}
	var bioTensor [4 * imudsp.BioWindowLen]float32
	bm := bio.ExtractTensor(&bioTensor)
	if !bm.MotionValid {
		t.Fatalf("SceneBioChestPulse MotionValid=false: %+v", bm)
	}
	if math.Abs(float64(bm.HeartRateBPM-68.0)) > 5.0 {
		t.Errorf("SceneBioChestPulse HeartRateBPM = %.2f, want ~68", bm.HeartRateBPM)
	}
	if math.Abs(float64(bm.BreathRPM-14.0)) > 3.0 {
		t.Errorf("SceneBioChestPulse BreathRPM = %.2f, want ~14", bm.BreathRPM)
	}
	if bm.SteadinessGrade != "A" {
		t.Errorf("SceneBioChestPulse SteadinessGrade = %q (RMS=%.2f mg), want A", bm.SteadinessGrade, bm.TremorRMSMg)
	}

	// 3. SceneGestureCircle: smooth cyclic Circle_CW 3D hand stroke.
	gestSim := NewSimTransport(SceneGestureCircle)
	rec := imudsp.NewStrokeRecorder()
	rec.Start()
	for range 120 {
		s, err := gestSim.ReadSample(ctx)
		if err != nil {
			t.Fatal(err)
		}
		acc := imudsp.RemapMountAxes(s.AccelMS2, config.MountLandscape)
		gyr := imudsp.RemapMountAxes(s.GyroRadS, config.MountLandscape)
		rec.Push(imudsp.StrokeSample{
			DynG:     [3]float32{acc[0] / GravityMS2, acc[1] / GravityMS2, acc[2]/GravityMS2 - 1.0},
			GyroRadS: gyr,
		})
	}
	rec.Stop()
	var gestTensor [6 * imudsp.GestureResampleLen]float32
	var ribbon [imudsp.GestureResampleLen][2]float32
	if !rec.ExtractTensorAndRibbon(&gestTensor, &ribbon) {
		t.Fatal("SceneGestureCircle ExtractTensorAndRibbon failed")
	}
	var minX, maxX, minY, maxY float32 = 1, -1, 1, -1
	for _, pt := range ribbon {
		minX, maxX = min(minX, pt[0]), max(maxX, pt[0])
		minY, maxY = min(minY, pt[1]), max(maxY, pt[1])
	}
	if maxX-minX < 1.3 || maxY-minY < 1.3 {
		t.Errorf("SceneGestureCircle ribbon span too small: X=[%.2f,%.2f] Y=[%.2f,%.2f]", minX, maxX, minY, maxY)
	}
}
