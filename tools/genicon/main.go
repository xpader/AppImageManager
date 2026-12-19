// genicon renders the AppImageManager app icon: a rounded-square tile with
// an indigo→teal diagonal gradient, a bold white ring (the AppImage
// connection motif) enclosing a 2x2 grid of rounded squares (managed apps),
// one highlighted in amber. Drawn at 3x and downsampled for anti-aliasing.
package main

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

const (
	size = 1024
	// supersample factor for anti-aliasing
	SS = 3
)

var (
	indigo = [3]float64{0x3B / 255., 0x4C / 255., 0xCA / 255.}
	teal   = [3]float64{0x0E / 255., 0x9F / 255., 0x8A / 255.}
	amber  = [3]float64{0xFF / 255., 0xB0 / 255., 0x20 / 255.}

	tileRadius = 185.0
	ringOuter  = 330.0
	ringInner  = 268.0
	sqSize     = 160.0
	sqGap      = 32.0
	sqRadius   = 38.0
)

// cover returns the anti-aliased coverage of a rounded rectangle via the
// signed distance function of a rounded box.
func roundedBoxDist(px, py, cx, cy, half, radius float64) float64 {
	dx := math.Abs(px-cx) - (half - radius)
	dy := math.Abs(py-cy) - (half - radius)
	ox := math.Max(dx, 0)
	oy := math.Max(dy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(dx, dy), 0) - radius
}

func inRoundedBox(px, py, cx, cy, half, radius float64) bool {
	return roundedBoxDist(px, py, cx, cy, half, radius) <= 0
}

func main() {
	S := size * SS
	up := image.NewNRGBA(image.Rect(0, 0, S, S))
	sqHalf := sqSize / 2
	// grid centers (2x2)
	off := (sqSize + sqGap) / 2
	centers := [4][2]float64{
		{512 - off, 512 - off}, // top-left
		{512 + off, 512 - off}, // top-right (amber)
		{512 - off, 512 + off}, // bottom-left
		{512 + off, 512 + off}, // bottom-right
	}
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			// coordinate in 1024-space (pixel center)
			px := (float64(x) + 0.5) / SS
			py := (float64(y) + 0.5) / SS

			// rounded-square tile mask
			if !inRoundedBox(px, py, 512, 512, 512, tileRadius) {
				continue // transparent outside the tile
			}

			// diagonal gradient indigo (top-left) → teal (bottom-right)
			t := (px + py) / (2 * size)
			r := indigo[0] + (teal[0]-indigo[0])*t
			g := indigo[1] + (teal[1]-indigo[1])*t
			b := indigo[2] + (teal[2]-indigo[2])*t

			fr, fg, fb, fa := r, g, b, 1.0

			// white ring (annulus)
			d := math.Hypot(px-512, py-512)
			if d >= ringInner && d <= ringOuter {
				fr, fg, fb = 1, 1, 1
			} else {
				// 2x2 grid of squares inside the ring
				for i, c := range centers {
					if inRoundedBox(px, py, c[0], c[1], sqHalf, sqRadius) {
						if i == 1 { // top-right amber highlight
							fr, fg, fb = amber[0], amber[1], amber[2]
						} else {
							fr, fg, fb = 1, 1, 1
						}
						break
					}
				}
			}

			up.SetNRGBA(x, y, color.NRGBA{
				uint8(fr * 255), uint8(fg * 255), uint8(fb * 255), uint8(fa * 255),
			})
		}
	}

	// box-downsample SS× for anti-aliased edges
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var sr, sg, sb, sa float64
			for dy := 0; dy < SS; dy++ {
				for dx := 0; dx < SS; dx++ {
					c := up.NRGBAAt(x*SS+dx, y*SS+dy)
					sr += float64(c.R)
					sg += float64(c.G)
					sb += float64(c.B)
					sa += float64(c.A)
				}
			}
			n := float64(SS * SS)
			out.SetNRGBA(x, y, color.NRGBA{
				uint8(sr/n + 0.5), uint8(sg/n + 0.5), uint8(sb/n + 0.5), uint8(sa/n + 0.5),
			})
		}
	}

	f, err := os.Create(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		panic(err)
	}
}
