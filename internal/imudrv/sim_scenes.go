package imudrv

import "math"

const (
	twoPi = 2.0 * math.Pi
	// Nominal Northern-Hemisphere Earth field (~48 µT, ~62° dip) in raw landscape frame:
	// Landscape RemapMountAxes maps raw (x, y, z) -> body (z, y, -x).
	// So body North (+X=22.5), East (Y=0), Down (-Z=-42.4) corresponds to raw (x=+42.4, y=0, z=+22.5).
	earthRawX = 42.4
	earthRawY = 0.0
	earthRawZ = 22.5
)

func synthesizeScene(scene SimScene, t float64, magFresh bool, lastMag *[3]float32, rng *uint64) RawSample {
	// Baseline CardputerZero landscape upright: gravity = -1g along raw X.
	ax, ay, az := float64(-GravityMS2), 0.0, 0.0
	gx, gy, gz := 0.0, 0.0, 0.0
	mx, my, mz := earthRawX, earthRawY, earthRawZ

	switch scene {
	case SceneQuietDesk:
		ax += simNoise(rng, 0.018)
		ay += simNoise(rng, 0.018)
		az += simNoise(rng, 0.018)
		gx += simNoise(rng, 0.002)
		gy += simNoise(rng, 0.002)
		gz += simNoise(rng, 0.002)
	case SceneFanImbalance:
		// Strong 25 Hz (1500 RPM) 1X radial imbalance + 2X harmonic (50 Hz near Nyquist -> 40 Hz).
		w1 := twoPi * 25.0 * t
		w2 := twoPi * 40.0 * t
		ay += float64(GravityMS2)*(0.095*math.Sin(w1)+0.022*math.Sin(w2)) + simNoise(rng, 0.03)
		az += float64(GravityMS2)*(0.085*math.Cos(w1)+0.018*math.Cos(w2)) + simNoise(rng, 0.03)
		ax += float64(GravityMS2)*0.025*math.Sin(w1) + simNoise(rng, 0.02)
		gx += 0.06*math.Sin(w1) + simNoise(rng, 0.005)
	case ScenePrinterResonance:
		// 38 Hz CoreXY high-Q ringing + periodic stepper move impulses every 1.2 s.
		phase := math.Mod(t, 1.2)
		env := 0.35 + 0.65*math.Exp(-phase*3.2)
		ring := float64(GravityMS2) * 0.14 * env * math.Sin(twoPi*38.0*t)
		stepKick := 0.0
		if phase < 0.06 {
			stepKick = float64(GravityMS2) * 0.32 * math.Sin(math.Pi*phase/0.06)
		}
		ay += ring + stepKick + simNoise(rng, 0.03)
		az += 0.7*ring + simNoise(rng, 0.03)
		ax += 0.2*ring + simNoise(rng, 0.02)
		gy += 0.08*math.Sin(twoPi*38.0*t)*env + simNoise(rng, 0.005)
	case SceneHiddenMagnet:
		// Gentle hand sweep passing a concealed neodymium speaker/camera magnet every 4 s.
		sweep := 0.25 * math.Sin(twoPi*0.25*t)
		ax = -float64(GravityMS2) * math.Cos(sweep*0.2)
		az = float64(GravityMS2) * math.Sin(sweep*0.2)
		gy = 0.25 * 0.2 * twoPi * 0.25 * math.Cos(twoPi*0.25*t)
		cycle := math.Mod(t, 4.0) - 2.0
		dipole := 175.0 * math.Exp(-(cycle*cycle)/0.28)
		mx += dipole*0.85 + simNoise(rng, 0.35)
		my += dipole*0.42 + simNoise(rng, 0.35)
		mz -= dipole*0.30 + simNoise(rng, 0.35)
	case SceneTamperPickup:
		// 3.0 s quiet desk followed by 2.5 s sudden pickup, shock jolt, and 35° tilt.
		cycle := math.Mod(t, 5.5)
		if cycle < 3.0 {
			ax += simNoise(rng, 0.015)
			ay += simNoise(rng, 0.015)
			az += simNoise(rng, 0.015)
		} else {
			u := cycle - 3.0
			tilt := 0.62 * math.Sin(math.Pi*min(1.0, u/2.5))
			ax = -float64(GravityMS2) * math.Cos(tilt)
			ay = float64(GravityMS2) * math.Sin(tilt) * 0.7
			az = float64(GravityMS2) * math.Sin(tilt) * 0.7
			if u < 0.14 {
				jolt := float64(GravityMS2) * 1.85 * math.Sin(math.Pi*u/0.14)
				ax -= jolt * 0.6
				ay += jolt * 0.8
			}
			gx = 1.45 * math.Cos(twoPi*0.7*u)
			gy = 1.85 * math.Sin(twoPi*0.5*u)
			gz = 0.95 * math.Sin(twoPi*0.9*u)
		}
	case SceneCarGForce:
		// Lateral slalom cornering (±0.45g) + longitudinal accel/brake (±0.35g) + road texture.
		latG := 0.45 * math.Sin(twoPi*0.25*t)
		lonG := 0.35 * math.Sin(twoPi*0.18*t+0.7)
		road := 0.04*math.Sin(twoPi*12.0*t) + 0.025*math.Sin(twoPi*28.0*t)
		ax += float64(GravityMS2)*road + simNoise(rng, 0.04)
		ay += float64(GravityMS2)*latG + simNoise(rng, 0.04)
		az += float64(GravityMS2)*lonG + simNoise(rng, 0.04)
		gx = -0.35 * math.Sin(twoPi*0.25*t) // Yaw rate in landscape frame
		heading := 0.8 * math.Sin(twoPi*0.25*t)
		mx = earthRawX + simNoise(rng, 0.4)
		my = -earthRawZ*math.Sin(heading) + simNoise(rng, 0.4)
		mz = earthRawZ*math.Cos(heading) + simNoise(rng, 0.4)
	case SceneTapHollowWall, SceneBioChestPulse, SceneGestureCircle:
		f := simFrame{ax: ax, ay: ay, az: az, gx: gx, gy: gy, gz: gz, mx: mx, my: my, mz: mz}
		synthV03Scene(scene, t, rng, &f)
		ax, ay, az = f.ax, f.ay, f.az
		gx, gy, gz = f.gx, f.gy, f.gz
		mx, my, mz = f.mx, f.my, f.mz
	}

	if magFresh {
		lastMag[0] = float32(mx)
		lastMag[1] = float32(my)
		lastMag[2] = float32(mz)
	}

	return RawSample{
		AccelMS2:   [3]float32{float32(ax), float32(ay), float32(az)},
		GyroRadS:   [3]float32{float32(gx), float32(gy), float32(gz)},
		MagUT:      *lastMag,
		IMUTempC:   34.5 + float32(0.2*math.Sin(0.1*t)),
		BoardTempC: 37.2 + float32(0.15*math.Cos(0.08*t)),
		RailMV:     5020.0 + float32(simNoise(rng, 4.0)),
		MagFresh:   magFresh,
	}
}

// simNoise returns deterministic zero-mean pseudo-Gaussian noise in [-amp, +amp].
func simNoise(state *uint64, amp float64) float64 {
	x := *state
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	*state = x
	u := float64(x&0xFFFFFF)/float64(0xFFFFFF)*2.0 - 1.0
	return u * amp
}
