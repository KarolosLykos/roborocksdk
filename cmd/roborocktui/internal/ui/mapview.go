package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/karoloslykos/roborocksdk/floormap"
)

var (
	roomColors = []color.Color{
		lipgloss.Color("#8FC1E9"), lipgloss.Color("#F6C28B"), lipgloss.Color("#A3D9B1"), lipgloss.Color("#C5B3E6"),
		lipgloss.Color("#E8A7B8"), lipgloss.Color("#F2DC85"), lipgloss.Color("#8ED6D0"), lipgloss.Color("#D9C3A5"),
	}
	floorColor = lipgloss.Color("#C9D1DA")
	wallColor  = lipgloss.Color("#55606E")
	pathColor  = lipgloss.Color("#FFFFFF")
	robotColor = lipgloss.Color("#1D4ED8")
	dockColor  = lipgloss.Color("#15803D")
)

func roomColor(id int) color.Color { return roomColors[id%len(roomColors)] }

// renderMap draws a map with at most the given size, using half blocks so that
// every character shows two square pixels.
func renderMap(m *floormap.Map, width, height int) string {
	left, right, bottom, top := m.Grid.Width, -1, m.Grid.Height, -1
	for row := range m.Grid.Height {
		for col := range m.Grid.Width {
			if m.Grid.At(col, row).Kind() != floormap.Unknown {
				left, right, bottom, top = min(left, col), max(right, col), min(bottom, row), max(top, row)
			}
		}
	}
	if right < 0 || width < 1 || height < 1 {
		return mutedStyle.Render("The map is empty.")
	}
	cols, rows := right-left+1, top-bottom+1
	size := max((cols+width-1)/width, (rows+2*height-1)/(2*height), 1) // cells per pixel
	w, h := (cols+size-1)/size, (rows+size-1)/size
	pixels := make([]color.Color, w*h)
	for y := range h {
		for x := range w {
			pixels[y*w+x] = pixelColor(m.Grid, left+x*size, top-(y+1)*size+1, size)
		}
	}
	plot := func(p floormap.Point, c color.Color, radius int) {
		x := (floorDiv(p.X-m.Grid.Origin.X, floormap.CellSize) - left) / size
		y := (top - floorDiv(p.Y-m.Grid.Origin.Y, floormap.CellSize)) / size
		for dy := -radius; dy <= radius; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				if x+dx >= 0 && x+dx < w && y+dy >= 0 && y+dy < h {
					pixels[(y+dy)*w+x+dx] = c
				}
			}
		}
	}
	if size <= 2 { // otherwise the path would cover everything
		for _, p := range m.Path {
			plot(p, pathColor, 0)
		}
	}
	if m.Dock != nil {
		plot(m.Dock.Point, dockColor, 1)
	}
	if m.Robot != nil {
		plot(m.Robot.Point, robotColor, 0)
	}

	var b strings.Builder
	for y := 0; y < h; y += 2 {
		if y > 0 {
			b.WriteByte('\n')
		}
		for x := range w {
			upper := pixels[y*w+x]
			var lower color.Color
			if y+1 < h {
				lower = pixels[(y+1)*w+x]
			}
			switch {
			case upper == nil && lower == nil:
				b.WriteByte(' ')
			case upper == nil:
				b.WriteString(lipgloss.NewStyle().Foreground(lower).Render("▄"))
			case lower == nil:
				b.WriteString(lipgloss.NewStyle().Foreground(upper).Render("▀"))
			default:
				b.WriteString(lipgloss.NewStyle().Foreground(upper).Background(lower).Render("▀"))
			}
		}
	}
	return b.String()
}

// pixelColor returns the color of a square of cells, or nil if there is
// nothing. Walls are thin, so they win from floor.
func pixelColor(grid floormap.Grid, left, bottom, size int) color.Color {
	obstacles, floor, room := 0, 0, 0
	for row := bottom; row < bottom+size; row++ {
		for col := left; col < left+size; col++ {
			switch cell := grid.At(col, row); cell.Kind() {
			case floormap.Obstacle:
				obstacles++
			case floormap.Floor:
				floor++
				if cell.Room() != 0 {
					room = cell.Room()
				}
			}
		}
	}
	switch {
	case obstacles > 0 && 3*obstacles >= size*size, obstacles > floor:
		return wallColor
	case floor == 0:
		return nil
	case room == 0:
		return floorColor
	default:
		return roomColor(room)
	}
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}
