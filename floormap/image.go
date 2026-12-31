package floormap

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
)

var (
	colorFloor     = color.NRGBA{0xc9, 0xd3, 0xdc, 0xff}
	colorObstacle  = color.NRGBA{0x3d, 0x46, 0x50, 0xff}
	colorPath      = color.NRGBA{0xff, 0xff, 0xff, 0xff}
	colorWall      = color.NRGBA{0xd6, 0x2f, 0x2f, 0xff}
	colorNoGo      = color.NRGBA{0xd6, 0x2f, 0x2f, 0x60}
	colorNoMop     = color.NRGBA{0x7a, 0x3f, 0xc9, 0x60}
	colorDock      = color.NRGBA{0x1f, 0x9d, 0x55, 0xff}
	colorRobot     = color.NRGBA{0x1d, 0x4e, 0xd8, 0xff}
	colorHighlight = color.NRGBA{0xff, 0xff, 0xff, 0xff}

	// Rooms take these colours in order of their ID.
	colorRooms = []color.NRGBA{
		{0x8f, 0xc1, 0xe8, 0xff}, {0xf6, 0xc3, 0x8b, 0xff}, {0xa3, 0xd9, 0xb1, 0xff}, {0xe9, 0xa8, 0xb8, 0xff},
		{0xc5, 0xb3, 0xe6, 0xff}, {0xf2, 0xdd, 0x86, 0xff}, {0x8f, 0xd6, 0xd2, 0xff}, {0xd9, 0xb8, 0x9c, 0xff},
		{0xb9, 0xcf, 0x7f, 0xff}, {0xe0, 0xa3, 0xd8, 0xff}, {0x9f, 0xb0, 0xe0, 0xff}, {0xee, 0xa5, 0x8c, 0xff},
	}
)

const (
	defaultScale = 4
	maxScale     = 16
	margin       = 4 // cells left around the floor
)

// ImageOptions configures how a [Map] is rendered. A nil *ImageOptions is the
// same as the zero value.
type ImageOptions struct {
	// Scale is the size of a cell in pixels, up to 16. The default is 4.
	Scale int
}

// EncodePNG writes the map to w as a PNG image.
func (m *Map) EncodePNG(w io.Writer, opts *ImageOptions) error {
	return png.Encode(w, m.Image(opts))
}

// Image renders the part of the map that has been explored, on a transparent
// background. The dock is drawn in green and the vacuum in blue.
func (m *Map) Image(opts *ImageOptions) *image.NRGBA {
	scale := defaultScale
	if opts != nil && opts.Scale > 0 {
		scale = min(opts.Scale, maxScale)
	}
	area := m.explored()
	c := canvas{
		img:   image.NewNRGBA(image.Rect(0, 0, area.Dx()*scale, area.Dy()*scale)),
		scale: float64(scale),
		left:  float64(m.Grid.Origin.X + area.Min.X*CellSize),
		top:   float64(m.Grid.Origin.Y + area.Max.Y*CellSize),
	}

	roomColors := make(map[int]color.NRGBA, len(m.Rooms))
	for i, room := range m.Rooms {
		roomColors[room.ID] = colorRooms[i%len(colorRooms)]
	}
	for row := area.Min.Y; row < area.Max.Y; row++ {
		for col := area.Min.X; col < area.Max.X; col++ {
			var fill color.NRGBA
			switch cell := m.Grid.At(col, row); cell.Kind() {
			case Unknown:
				continue
			case Obstacle:
				fill = colorObstacle
			case Floor:
				var ok bool
				if fill, ok = roomColors[cell.Room()]; !ok {
					fill = colorFloor
				}
			}
			x, y := (col-area.Min.X)*scale, (area.Max.Y-1-row)*scale // images start at the top
			draw.Draw(c.img, image.Rect(x, y, x+scale, y+scale), image.NewUniform(fill), image.Point{}, draw.Src)
		}
	}

	for _, zone := range m.NoMopZones {
		c.polygon(zone[:], colorNoMop)
	}
	for _, zone := range m.NoGoZones {
		c.polygon(zone[:], colorNoGo)
	}
	for i := 1; i < len(m.Path); i++ {
		c.line(m.Path[i-1], m.Path[i], c.scale/4, colorPath)
	}
	for _, wall := range m.Walls {
		c.line(wall[0], wall[1], c.scale/2, colorWall)
	}
	if m.Dock != nil {
		c.marker(m.Dock.Point, colorDock)
	}
	if m.Robot != nil {
		c.marker(m.Robot.Point, colorRobot)
		sin, cos := math.Sincos(float64(m.Robot.Heading) * math.Pi / 180)
		front := Point{m.Robot.X + int(100*cos), m.Robot.Y + int(100*sin)}
		c.line(m.Robot.Point, front, c.scale/3, colorHighlight)
	}
	return c.img
}

// explored returns the bounds of the known cells, in cells, plus a margin.
func (m *Map) explored() image.Rectangle {
	var bounds image.Rectangle
	for i, cell := range m.Grid.Cells {
		if cell.Kind() != Unknown {
			col, row := i%m.Grid.Width, i/m.Grid.Width
			bounds = bounds.Union(image.Rect(col, row, col+1, row+1))
		}
	}
	return bounds.Inset(-margin)
}

// canvas draws shapes given in map coordinates.
type canvas struct {
	img       *image.NRGBA
	scale     float64 // pixels per cell
	left, top float64 // position of the image's corner on the map
}

func (c canvas) pixel(p Point) (x, y float64) {
	return (float64(p.X) - c.left) / CellSize * c.scale, (c.top - float64(p.Y)) / CellSize * c.scale
}

// fill colours the pixels within the given bounds for which inside is true.
func (c canvas) fill(x0, y0, x1, y1 float64, fill color.NRGBA, inside func(x, y float64) bool) {
	area := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))).Intersect(c.img.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if inside(float64(x)+0.5, float64(y)+0.5) {
				c.blend(x, y, fill)
			}
		}
	}
}

// blend draws a pixel over an existing one. Where there is none, the new pixel
// keeps its transparency.
func (c canvas) blend(x, y int, over color.NRGBA) {
	under := c.img.NRGBAAt(x, y)
	if over.A == 0xff || under.A == 0 {
		c.img.SetNRGBA(x, y, over)
		return
	}
	mix := func(o, u uint8) uint8 { return uint8((int(o)*int(over.A) + int(u)*(255-int(over.A))) / 255) }
	c.img.SetNRGBA(x, y, color.NRGBA{mix(over.R, under.R), mix(over.G, under.G), mix(over.B, under.B), under.A})
}

func (c canvas) line(from, to Point, radius float64, stroke color.NRGBA) {
	x0, y0 := c.pixel(from)
	x1, y1 := c.pixel(to)
	dx, dy := x1-x0, y1-y0
	length := dx*dx + dy*dy
	c.fill(min(x0, x1)-radius, min(y0, y1)-radius, max(x0, x1)+radius, max(y0, y1)+radius, stroke, func(x, y float64) bool {
		var t float64 // how far along the line the closest point is
		if length > 0 {
			t = max(0, min(1, ((x-x0)*dx+(y-y0)*dy)/length))
		}
		return math.Hypot(x-x0-t*dx, y-y0-t*dy) <= max(radius, 0.71) // at least a pixel wide
	})
}

func (c canvas) marker(at Point, fill color.NRGBA) {
	c.line(at, at, 3.5*c.scale, colorHighlight)
	c.line(at, at, 3*c.scale, fill)
}

func (c canvas) polygon(corners []Point, fill color.NRGBA) {
	xs, ys := make([]float64, len(corners)), make([]float64, len(corners))
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i, corner := range corners {
		xs[i], ys[i] = c.pixel(corner)
		x0, y0, x1, y1 = min(x0, xs[i]), min(y0, ys[i]), max(x1, xs[i]), max(y1, ys[i])
	}
	c.fill(x0, y0, x1, y1, fill, func(x, y float64) bool {
		inside := false
		for i, j := 0, len(xs)-1; i < len(xs); j, i = i, i+1 {
			if (ys[i] > y) != (ys[j] > y) && x < (xs[j]-xs[i])*(y-ys[i])/(ys[j]-ys[i])+xs[i] {
				inside = !inside
			}
		}
		return inside
	})
}
