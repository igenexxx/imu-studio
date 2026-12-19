package imudrv

import "math"

type simFrame struct {
	ax, ay, az float64
	gx, gy, gz float64
	mx, my, mz float64
}

func synthV03Scene(scene SimScene, t float64, rng *uint64, f *simFrame) {
	switch scene {
	case SceneTapHollowWall:
		synthTapHollowWall(t, rng, f)
	case SceneBioChestPulse:
		synthBioChestPulse(t, rng, f)
	case SceneGestureCircle:
		synthGestureCircle(t, rng, f)
	}
}

// synthTapHollowWall synthesizes periodic crisp hollow-drywall tap impulses every 1.2 s
// with a 28 Hz slow-decay ring-down and a +22 µT ferrous nail/stud magnetic pulse.
func synthTapHollowWall(t float64, rng *uint64, f *simFrame) {
	phase := math.Mod(t, 1.2)
	if u := phase - 0.25; u >= 0 && u < 0.55 {
		env := math.Exp(-u / 0.16)
		ring := 1.15 * env * math.Cos(twoPi*28.0*u)
		sub := 0.18 * math.Exp(-u/0.11) * math.Sin(twoPi*14.0*u)
		impact := ring + sub
		f.ax -= float64(GravityMS2) * impact
		f.az += float64(GravityMS2) * (0.28 * impact)
		f.ay += float64(GravityMS2) * (0.14 * impact)
		f.gy += 0.22 * env * math.Sin(twoPi*28.0*u)
	}
	f.ax += simNoise(rng, 0.015)
	f.ay += simNoise(rng, 0.015)
	f.az += simNoise(rng, 0.015)
	f.gx += simNoise(rng, 0.002)
	f.gy += simNoise(rng, 0.002)
	f.gz += simNoise(rng, 0.002)

	// Localized +22 µT ferrous drywall nail anomaly aligned with Earth field direction.
	earthNorm := math.Hypot(earthRawX, earthRawZ)
	nail := 22.0 * math.Exp(-((phase-0.45)*(phase-0.45))/0.12)
	f.mx += nail*(earthRawX/earthNorm) + simNoise(rng, 0.25)
	f.my += simNoise(rng, 0.25)
	f.mz += nail*(earthRawZ/earthNorm) + simNoise(rng, 0.25)
}

// synthBioChestPulse synthesizes a resting 68 BPM BCG cardiac J-K recoil (~8 mg),
// a 14 BR/m chest breathing pitch wave (~1.1 deg), and quiet-hand micro-tremor.
func synthBioChestPulse(t float64, rng *uint64, f *simFrame) {
	const (
		hrFreqHz     = 68.0 / 60.0
		hrPeriodSec  = 60.0 / 68.0
		breathFreqHz = 14.0 / 60.0
		breathAmpRad = 1.1 * math.Pi / 180.0
	)
	u := math.Mod(t, hrPeriodSec) / hrPeriodSec
	bcgG := -0.0025*gaussPulse(u, 0.12, 0.035) +
		0.0085*gaussPulse(u, 0.20, 0.040) -
		0.0065*gaussPulse(u, 0.30, 0.045) +
		0.0022*gaussPulse(u, 0.42, 0.050) +
		0.0020*math.Sin(twoPi*hrFreqHz*t)

	pitchRad := breathAmpRad * math.Sin(twoPi*breathFreqHz*t)
	pitchRate := breathAmpRad * twoPi * breathFreqHz * math.Cos(twoPi*breathFreqHz*t)

	// Landscape RemapMountAxes maps raw(x,y,z) -> body(z,y,-x), so body(-sin p, 0, cos p + bcg).
	f.ax = -float64(GravityMS2)*(math.Cos(pitchRad)+bcgG) + simNoise(rng, 0.004)
	f.ay = simNoise(rng, 0.004)
	f.az = -float64(GravityMS2)*math.Sin(pitchRad) + simNoise(rng, 0.004)
	f.gx = simNoise(rng, 0.0015)
	f.gy = pitchRate + simNoise(rng, 0.0015)
	f.gz = simNoise(rng, 0.0015)
	f.mx += simNoise(rng, 0.20)
	f.my += simNoise(rng, 0.20)
	f.mz += simNoise(rng, 0.20)
}

// synthGestureCircle synthesizes a smooth cyclic 1.2 s Circle_CW 3D hand-stroke motion
// in the vertical YZ body plane for air-writing tests and UI screenshots.
func synthGestureCircle(t float64, rng *uint64, f *simFrame) {
	w := twoPi * (1.0 / 1.2) * t
	dynBodyY := -0.65 * math.Sin(w)
	dynBodyZ := -0.65 * math.Cos(w)
	dynBodyX := 0.12 * math.Sin(2.0*w)

	gyroBodyX := 0.35 * math.Cos(w)
	gyroBodyY := -1.60 * math.Sin(w)
	gyroBodyZ := -1.60 * math.Cos(w)

	// Inverse of Landscape remap raw(x,y,z) -> body(z,y,-x): rawX=-bodyZ, rawY=bodyY, rawZ=bodyX.
	f.ax = -float64(GravityMS2)*(1.0+dynBodyZ) + simNoise(rng, 0.02)
	f.ay = float64(GravityMS2)*dynBodyY + simNoise(rng, 0.02)
	f.az = float64(GravityMS2)*dynBodyX + simNoise(rng, 0.02)
	f.gx = -gyroBodyZ + simNoise(rng, 0.01)
	f.gy = gyroBodyY + simNoise(rng, 0.01)
	f.gz = gyroBodyX + simNoise(rng, 0.01)
	f.mx += simNoise(rng, 0.30)
	f.my += simNoise(rng, 0.30)
	f.mz += simNoise(rng, 0.30)
}

func gaussPulse(u, center, width float64) float64 {
	d := (u - center) / width
	return math.Exp(-d * d)
}
