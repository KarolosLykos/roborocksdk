// Package floormap decodes the maps made by Roborock vacuums and renders them
// as images.
package floormap

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// CellSize is the width and height of a [Cell] in millimetres.
const CellSize = 50

// maxSide limits the map dimensions accepted, to 200 metres.
const maxSide = 4096

// ErrInvalid reports data that is not a valid map.
var ErrInvalid = errors.New("invalid map")

// Map is a floor as seen by a vacuum. Positions are in millimetres, with X
// increasing to the right and Y increasing upwards.
type Map struct {
	Grid Grid
	// Rooms is ordered by ID. It is empty if the vacuum hasn't divided the
	// floor into rooms.
	Rooms []Room
	// Robot and Dock are nil if their position isn't known.
	Robot *Pose
	Dock  *Pose
	// Path is the route driven during the current or last cleaning.
	Path []Point
	// Walls are the virtual walls that the vacuum won't cross.
	Walls []Wall
	// NoGoZones and NoMopZones are the restricted areas set by the user.
	NoGoZones  []Zone
	NoMopZones []Zone
}

// Point is a position on a map.
type Point struct{ X, Y int }

// Pose is the position and orientation of an object.
type Pose struct {
	Point
	// Heading is in degrees, counter-clockwise from the X axis.
	Heading int
}

// Wall is a line between two points.
type Wall [2]Point

// Zone is a four-cornered area. Its corners are in order around the edge.
type Zone [4]Point

// Room is an area recognised by the vacuum.
type Room struct {
	// ID identifies the room to the vacuum, for instance to clean it.
	ID int
	// Name is the name given by the user, if known. [Parse] doesn't set it, as
	// maps don't contain names.
	Name string
	// Min and Max are the corners of the room's bounding box.
	Min, Max Point
	// Center is the average position of the room's floor. It may lie outside of
	// rooms with an irregular shape.
	Center Point
	// Area is the size of the room's floor in square metres.
	Area float64
}

// Grid is the floor plan.
type Grid struct {
	// Origin is the position of the lower left corner.
	Origin Point
	// Width and Height are in cells.
	Width, Height int
	// Cells holds the rows from bottom to top.
	Cells []Cell
}

// At returns the cell in the given column and row, counted from the lower
// left. It returns the zero Cell, which is [Unknown], outside of the grid.
func (g Grid) At(col, row int) Cell {
	if col < 0 || row < 0 || col >= g.Width || row >= g.Height {
		return 0
	}
	return g.Cells[row*g.Width+col]
}

// Cell is a square of floor, in the vacuum's own encoding: the lower three
// bits hold the kind and the upper five the room.
type Cell byte

// Kind is what a [Cell] contains.
type Kind int

// The kinds of cells.
const (
	Unknown Kind = iota // not seen by the vacuum
	Floor
	Obstacle // a wall or another object
)

const (
	cellFloor     = 0b111
	cellWall      = 0b001
	cellScanned   = 0x07 // floor without a room
	cellNoRoom    = 0xff // floor on maps that aren't divided into rooms
	cellRoomShift = 3
)

// Kind returns what the cell contains.
func (c Cell) Kind() Kind {
	switch {
	case c == 0:
		return Unknown
	case c&cellFloor == 0 || c&cellFloor == cellWall:
		return Obstacle
	default:
		return Floor
	}
}

// Room returns the ID of the room whose floor the cell belongs to, or 0.
func (c Cell) Room() int {
	if c&cellFloor != cellFloor || c == cellScanned || c == cellNoRoom {
		return 0
	}
	return int(c >> cellRoomShift)
}

// Block types. Maps have more, which are ignored.
const (
	blockDock       = 1
	blockGrid       = 2
	blockPath       = 3
	blockRobot      = 8
	blockNoGoZones  = 9
	blockWalls      = 10
	blockNoMopZones = 12
	blockDigest     = 1024 // always the last one
)

// Parse decodes a map.
//
// A map is a header followed by blocks. Both start with their size, which
// varies by firmware, so fields are only read at offsets known to be stable.
// All integers are little-endian.
func Parse(data []byte) (*Map, error) {
	if len(data) < 4 || string(data[:2]) != "rr" {
		return nil, fmt.Errorf("%w: missing signature", ErrInvalid)
	}
	headerSize := int(binary.LittleEndian.Uint16(data[2:]))
	if headerSize < 4 || headerSize > len(data) {
		return nil, fmt.Errorf("%w: truncated header", ErrInvalid)
	}
	m := new(Map)
	for rest := data[headerSize:]; len(rest) > 0; {
		if len(rest) < 8 {
			return nil, fmt.Errorf("%w: truncated block header", ErrInvalid)
		}
		kind := binary.LittleEndian.Uint16(rest)
		if kind == blockDigest {
			break
		}
		headerSize := uint64(binary.LittleEndian.Uint16(rest[2:]))
		end := headerSize + uint64(binary.LittleEndian.Uint32(rest[4:]))
		if headerSize < 8 || end > uint64(len(rest)) {
			return nil, fmt.Errorf("%w: truncated block of type %d", ErrInvalid, kind)
		}
		if err := m.parseBlock(kind, rest[:headerSize], rest[headerSize:end]); err != nil {
			return nil, err
		}
		rest = rest[end:]
	}
	if m.Grid.Cells == nil {
		return nil, fmt.Errorf("%w: no floor plan", ErrInvalid)
	}
	m.Rooms = findRooms(m.Grid)
	return m, nil
}

func (m *Map) parseBlock(kind uint16, header, body []byte) error {
	switch kind {
	case blockGrid:
		return m.parseGrid(header, body)
	case blockDock:
		m.Dock = parsePose(body)
	case blockRobot:
		m.Robot = parsePose(body)
	case blockPath:
		m.Path = parsePoints(body)
	case blockWalls:
		points := parsePoints(body)
		for corners := range slices.Chunk(points[:len(points)/2*2], 2) {
			m.Walls = append(m.Walls, Wall(corners))
		}
	case blockNoGoZones:
		m.NoGoZones = parseZones(body)
	case blockNoMopZones:
		m.NoMopZones = parseZones(body)
	}
	return nil
}

func (m *Map) parseGrid(header, body []byte) error {
	if len(header) < 8+16 {
		return fmt.Errorf("%w: truncated floor plan header", ErrInvalid)
	}
	fields := header[len(header)-16:]
	bottom, left := int32At(fields, 0), int32At(fields, 4)
	height, width := int32At(fields, 8), int32At(fields, 12)
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide || width*height > len(body) {
		return fmt.Errorf("%w: floor plan of %d by %d cells has %d bytes", ErrInvalid, width, height, len(body))
	}
	cells := make([]Cell, width*height)
	for i := range cells {
		cells[i] = Cell(body[i])
	}
	m.Grid = Grid{
		Origin: Point{X: left * CellSize, Y: bottom * CellSize},
		Width:  width, Height: height, Cells: cells,
	}
	return nil
}

func int32At(b []byte, offset int) int {
	return int(int32(binary.LittleEndian.Uint32(b[offset:])))
}

func parsePose(body []byte) *Pose {
	if len(body) < 8 {
		return nil
	}
	p := &Pose{Point: Point{X: int32At(body, 0), Y: int32At(body, 4)}}
	if len(body) >= 12 { // older firmware omits the heading
		p.Heading = int32At(body, 8)
	}
	return p
}

func parsePoints(body []byte) []Point {
	points := make([]Point, len(body)/4)
	for i := range points {
		points[i].X = int(binary.LittleEndian.Uint16(body[4*i:]))
		points[i].Y = int(binary.LittleEndian.Uint16(body[4*i+2:]))
	}
	return points
}

func parseZones(body []byte) []Zone {
	points := parsePoints(body)
	var zones []Zone
	for corners := range slices.Chunk(points[:len(points)/4*4], 4) {
		zones = append(zones, Zone(corners))
	}
	return zones
}

func findRooms(g Grid) []Room {
	type extent struct{ minCol, minRow, maxCol, maxRow, sumCol, sumRow, cells int }
	var extents [32]extent // room IDs have five bits
	for i, cell := range g.Cells {
		id := cell.Room()
		if id == 0 {
			continue
		}
		col, row := i%g.Width, i/g.Width
		e := &extents[id]
		if e.cells == 0 {
			*e = extent{minCol: col, minRow: row, maxCol: col, maxRow: row}
		}
		e.minCol, e.maxCol = min(e.minCol, col), max(e.maxCol, col)
		e.minRow, e.maxRow = min(e.minRow, row), max(e.maxRow, row)
		e.sumCol += col
		e.sumRow += row
		e.cells++
	}
	var rooms []Room
	for id, e := range extents {
		if e.cells == 0 {
			continue
		}
		rooms = append(rooms, Room{
			ID:  id,
			Min: Point{g.Origin.X + e.minCol*CellSize, g.Origin.Y + e.minRow*CellSize},
			Max: Point{g.Origin.X + (e.maxCol+1)*CellSize, g.Origin.Y + (e.maxRow+1)*CellSize},
			Center: Point{
				g.Origin.X + (2*e.sumCol+e.cells)*CellSize/(2*e.cells),
				g.Origin.Y + (2*e.sumRow+e.cells)*CellSize/(2*e.cells),
			},
			Area: float64(e.cells) * CellSize * CellSize / 1e6,
		})
	}
	return rooms
}
