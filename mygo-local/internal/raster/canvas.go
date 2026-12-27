package raster

import (
	"image"

	"github.com/egoist/mygo/internal/scene"
)

// drawCanvases draws into their pixels the canvases s draws anew or shows,
// those changed since, each before the canvases and the scene that show
// it.
func drawCanvases(s *scene.Scene) {
	s.EachCanvas(func(c *scene.Image) {
		if c.PixVersion == c.Version() && len(c.Pix) == 4*c.W*c.H {
			return
		}
		cs := c.Scene
		cs.Width, cs.Height = c.W, c.H
		if len(c.Pix) != 4*c.W*c.H {
			c.Pix = make([]byte, 4*c.W*c.H)
		}
		// draw clears the entire target, and EachCanvas draws dependencies
		// first. Reuse the canvas pixels and swap BGRA to RGBA in place.
		img := &Image{W: c.W, H: c.H, Stride: 4 * c.W, Pix: c.Pix}
		var r Renderer
		r.d.draw(img, cs, image.Rect(0, 0, c.W, c.H), r.opBounds(cs))
		for i := 0; i+3 < len(c.Pix); i += 4 {
			c.Pix[i], c.Pix[i+2] = c.Pix[i+2], c.Pix[i]
		}
		c.PixVersion = c.Version()
	})
}
