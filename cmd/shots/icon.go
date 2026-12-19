package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func writeIcon(path string) error {
	const sz = 256
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	bg := color.RGBA{11, 17, 23, 255}
	surface := color.RGBA{18, 26, 35, 255}
	bdr := color.RGBA{30, 41, 59, 255}
	cyan := color.RGBA{0, 217, 255, 255}
	emerald := color.RGBA{16, 225, 145, 255}
	amber := color.RGBA{245, 158, 11, 255}
	magenta := color.RGBA{232, 121, 249, 255}

	for y := range sz {
		for x := range sz {
			if x >= 16 && x < sz-16 && y >= 16 && y < sz-16 {
				img.SetRGBA(x, y, surface)
			} else {
				img.SetRGBA(x, y, bg)
			}
		}
	}
	for i := 12; i < sz-12; i++ {
		for t := range 4 {
			img.SetRGBA(i, 12+t, bdr)
			img.SetRGBA(i, sz-13-t, bdr)
			img.SetRGBA(12+t, i, bdr)
			img.SetRGBA(sz-13-t, i, bdr)
		}
	}
	drawRingEllipse(img, 128, 104, 70, 70, 0, 7, cyan)
	drawRingEllipse(img, 128, 104, 68, 28, 0.55, 6, emerald)
	drawRingEllipse(img, 128, 104, 68, 28, -0.55, 6, magenta)
	drawDisc(img, 128, 104, 15, cyan)
	drawDisc(img, 128, 104, 7, bg)
	drawIconPulse(img, 30, 226, 210, amber, emerald)

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func drawRingEllipse(img *image.RGBA, cx, cy, rx, ry, tilt, thick float64, col color.RGBA) {
	cosT, sinT := math.Cos(tilt), math.Sin(tilt)
	rHalf := int(math.Ceil(thick / 2.0))
	for i := range 720 {
		a := 2.0 * math.Pi * float64(i) / 720.0
		ex, ey := rx*math.Cos(a), ry*math.Sin(a)
		drawDisc(img, int(math.Round(cx+ex*cosT-ey*sinT)), int(math.Round(cy+ex*sinT+ey*cosT)), rHalf, col)
	}
}

func drawDisc(img *image.RGBA, cx, cy, r int, col color.RGBA) {
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				if x, y := cx+dx, cy+dy; x >= 16 && x < 240 && y >= 16 && y < 240 {
					img.SetRGBA(x, y, col)
				}
			}
		}
	}
}

func drawIconPulse(img *image.RGBA, x0, x1, baseY int, colA, colB color.RGBA) {
	prevX, prevY := x0, baseY
	for x := x0; x <= x1; x++ {
		u := float64(x-x0) / float64(x1-x0)
		y := baseY - int(math.Round(22.0*math.Exp(-math.Pow((u-0.5)/0.22, 2))*math.Sin(2.0*math.Pi*6.0*u)))
		col := colA
		if math.Abs(u-0.5) < 0.16 {
			col = colB
		}
		steps := max(1, max(int(math.Abs(float64(x-prevX))), int(math.Abs(float64(y-prevY)))))
		for s := 0; s <= steps; s++ {
			drawDisc(img, prevX+(x-prevX)*s/steps, prevY+(y-prevY)*s/steps, 3, col)
		}
		prevX, prevY = x, y
	}
}
