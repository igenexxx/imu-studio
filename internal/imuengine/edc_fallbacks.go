package imuengine

import (
	"math"

	"imu-studio/internal/imudsp"
	"imu-studio/internal/imuml"
	"imu-studio/internal/imustore"
)

func copyTapWaveform(tensor *[4 * imudsp.TapWindowLen]float32, out *[imudsp.TapWindowLen]float32) {
	bestCh := 2
	var bestPeak float32
	for ch := range 3 {
		off := ch * imudsp.TapWindowLen
		for i := range imudsp.TapWindowLen {
			if a := absF32(tensor[off+i]); a > bestPeak {
				bestPeak = a
				bestCh = ch
			}
		}
	}
	// Prefer vertical Z ring-down (ch2) whenever it carries significant signal.
	var zPeak float32
	zOff := 2 * imudsp.TapWindowLen
	for i := range imudsp.TapWindowLen {
		zPeak = max(zPeak, absF32(tensor[zOff+i]))
	}
	if zPeak >= 0.25*bestPeak && zPeak > 0.05 {
		bestCh = 2
	} else if bestPeak < 0.05 {
		bestCh = 3 // envelope fallback
	}
	off := bestCh * imudsp.TapWindowLen
	copy(out[:], tensor[off:off+imudsp.TapWindowLen])
}

func matchBestSurface(emb [imuml.TapEmbedDim]float32, surfaces []imustore.SurfaceProfile) (string, float32) {
	if len(surfaces) == 0 {
		return "", 0
	}
	bestName := ""
	bestCos := float32(-2.0)
	for _, s := range surfaces {
		if c := imuml.CosineSimilarity16(emb, s.Embedding); c > bestCos {
			bestCos = c
			bestName = s.Name
		}
	}
	if bestCos < -1.0 {
		return "", 0
	}
	return bestName, bestCos
}

func matchBestGesture(emb [imuml.GestureEmbedDim]float32, gestures []imustore.CustomGesture) (string, float32) {
	if len(gestures) == 0 {
		return "", 0
	}
	bestName := ""
	bestCos := float32(-2.0)
	for _, g := range gestures {
		if c := imuml.CosineSimilarity16(emb, g.Embedding); c > bestCos {
			bestCos = c
			bestName = g.Name
		}
	}
	if bestCos < -1.0 {
		return "", 0
	}
	return bestName, bestCos
}

// fallbackTapInfer provides deterministic physics classification, hollowness score,
// and a 16D acoustic tap fingerprint when IMUTapNet-1D .czml weights are not loaded.
func fallbackTapInfer(m imudsp.TapMetrics, tensor *[4 * imudsp.TapWindowLen]float32) imuml.TapResult {
	var emb [imuml.TapEmbedDim]float32
	envOff := 3 * imudsp.TapWindowLen
	for b := range 12 {
		base := envOff + imudsp.TapPreTicks + b*4
		emb[b] = 0.25 * (tensor[base] + tensor[base+1] + tensor[base+2] + tensor[base+3])
	}
	emb[12] = clamp01(m.DecayMs / 350.0)
	emb[13] = clamp01(m.DrumHz / 50.0)
	emb[14] = clamp01(m.PeakG / 2.0)
	emb[15] = clamp01(float32(m.ReboundCount) / 4.0)
	normalize16(&emb)

	decayScore := clamp01((m.DecayMs - 40.0) / 200.0)
	drumBonus := float32(0)
	if m.DrumHz >= 14.0 && m.DrumHz <= 38.0 {
		drumBonus = 0.25
	}
	hollow := clamp01(0.75*decayScore + drumBonus)

	clsIdx, label, conf := 0, "Solid_Wood", float32(0.75)
	switch {
	case m.DecayMs >= 130.0 && m.DrumHz >= 14.0 && m.DrumHz <= 36.0:
		clsIdx, label, conf = 1, "Hollow_Drywall", 0.86
	case m.DecayMs >= 160.0 && m.DrumHz > 36.0:
		clsIdx, label, conf = 2, "Metal_Hollow", 0.82
	case m.DecayMs < 55.0 && m.PeakG >= 0.9 && m.DrumHz >= 32.0:
		clsIdx, label, conf = 5, "Concrete_Brick", 0.80
	case m.DecayMs < 70.0 && m.DrumHz >= 38.0:
		clsIdx, label, conf = 4, "Glass_Ceramic", 0.78
	case m.DecayMs < 85.0 && m.DrumHz < 18.0:
		clsIdx, label, conf = 7, "Composite_Foam", 0.74
	case m.DecayMs >= 85.0 && m.DecayMs < 130.0 && m.DrumHz >= 28.0:
		clsIdx, label, conf = 6, "Plastic_Acrylic", 0.74
	case m.DecayMs < 90.0 && m.PeakG >= 0.7:
		clsIdx, label, conf = 3, "Metal_Solid", 0.76
	}
	return imuml.TapResult{
		ClassIdx:   clsIdx,
		Label:      label,
		Confidence: conf,
		Hollowness: hollow,
		Embedding:  emb,
		Valid:      true,
	}
}

// fallbackBioInfer provides deterministic BCG/breathing/tremor classification when IMUBioNet-1D is nil.
func fallbackBioInfer(m imudsp.BioMetrics) imuml.BioResult {
	clsIdx, label, conf, qual := 5, "No_Contact", float32(0.75), float32(0.20)
	switch {
	case !m.MotionValid:
		clsIdx, label, conf, qual = 4, "Motion_Artifact", 0.85, 0.15
	case m.HeartRateBPM >= 95.0:
		clsIdx, label, conf, qual = 3, "Heart_Elevated", 0.82, 0.82
	case m.HeartRateBPM >= 45.0:
		clsIdx, label, conf, qual = 0, "Resting_Pulse", 0.86, 0.88
	case m.BreathRPM >= 6.0 && m.BreathRPM <= 12.0:
		clsIdx, label, conf, qual = 1, "Deep_Breath", 0.78, 0.75
	case m.BreathRPM > 12.0:
		clsIdx, label, conf, qual = 2, "Shallow_Breath", 0.74, 0.70
	}
	return imuml.BioResult{
		ClassIdx:   clsIdx,
		Label:      label,
		Confidence: conf,
		Quality:    qual,
		Valid:      true,
	}
}

// fallbackGestureInfer provides deterministic 3D stroke classification and a 16D prototype
// embedding when IMUGestureNet-1D .czml weights are not loaded.
func fallbackGestureInfer(
	tensor *[6 * imudsp.GestureResampleLen]float32,
	ribbon *[imudsp.GestureResampleLen][2]float32,
) imuml.GestureResult {
	const n = imudsp.GestureResampleLen
	var pathLen, signedArea float32
	for i := range n - 1 {
		x0, y0 := ribbon[i][0], ribbon[i][1]
		x1, y1 := ribbon[i+1][0], ribbon[i+1][1]
		pathLen += float32(math.Hypot(float64(x1-x0), float64(y1-y0)))
		signedArea += 0.5 * (x0*y1 - x1*y0)
	}
	dx := ribbon[n-1][0] - ribbon[0][0]
	dy := ribbon[n-1][1] - ribbon[0][1]
	endDist := float32(math.Hypot(float64(dx), float64(dy)))
	closure := clamp01(1.0 - endDist/max(pathLen, float32(1e-4)))

	var emb [imuml.GestureEmbedDim]float32
	for q := range 4 {
		var sx, sy float32
		for j := range 8 {
			sx += ribbon[q*8+j][0]
			sy += ribbon[q*8+j][1]
		}
		emb[q*2] = sx * 0.125
		emb[q*2+1] = sy * 0.125
	}
	var energy, twistX float32
	for c := range 6 {
		off := c * n
		var halfDiff float32
		for i := range n {
			v := tensor[off+i]
			energy += v * v
			if i < n/2 {
				halfDiff -= v
			} else {
				halfDiff += v
			}
			if c == 3 {
				twistX += v
			}
		}
		emb[8+c] = halfDiff / float32(n)
	}
	energy /= float32(6 * n)
	twistX /= float32(n)
	emb[14] = max(float32(-1), min(float32(1), signedArea/3.14))
	emb[15] = closure
	normalize16(&emb)

	reversals := countRibbonReversals(ribbon)
	clsIdx, label, conf := classifyGestureShape(energy, pathLen, endDist, signedArea, dx, dy, twistX, reversals)
	return imuml.GestureResult{
		ClassIdx:   clsIdx,
		Label:      label,
		Confidence: conf,
		Embedding:  emb,
		Valid:      true,
	}
}

func countRibbonReversals(ribbon *[imudsp.GestureResampleLen][2]float32) int {
	reversals, prevSign := 0, 0
	for i := 1; i < imudsp.GestureResampleLen; i++ {
		d := ribbon[i][0] - ribbon[i-1][0]
		if absF32(d) < 0.08 {
			continue
		}
		s := 1
		if d < 0 {
			s = -1
		}
		if prevSign != 0 && s != prevSign {
			reversals++
		}
		prevSign = s
	}
	return reversals
}

func classifyGestureShape(
	energy, pathLen, endDist, signedArea, dx, dy, twistX float32,
	reversals int,
) (int, string, float32) {
	switch {
	case energy < 0.025:
		return 0, "Idle_Still", 0.85
	case absF32(signedArea) >= 0.55 && pathLen >= 2.0 && endDist <= 0.55*pathLen:
		return 7, "Circle_CW", 0.88
	case absF32(twistX) >= 0.42:
		if twistX > 0 {
			return 5, "Twist_CW", 0.80
		}
		return 6, "Twist_CCW", 0.80
	case reversals >= 3:
		return 8, "Shake_Double", 0.78
	case absF32(dx) >= absF32(dy):
		if dx >= 0 {
			return 2, "Flick_Right", 0.80
		}
		return 1, "Flick_Left", 0.80
	default:
		if dy >= 0 {
			return 3, "Flick_Up", 0.80
		}
		return 4, "Flick_Down", 0.80
	}
}

func normalize16(v *[16]float32) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if n := math.Sqrt(sum); n > 1e-8 {
		inv := float32(1.0 / n)
		for i := range v {
			v[i] *= inv
		}
	}
}
