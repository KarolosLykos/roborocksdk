package floormap

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/png"
	"slices"
	"testing"
)

func block(kind uint16, header []int32, body []byte) []byte {
	b := binary.LittleEndian.AppendUint16(nil, kind)
	b = binary.LittleEndian.AppendUint16(b, uint16(8+4*len(header)))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(body)))
	for _, v := range header {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	return append(b, body...)
}

func ints(values ...int32) []byte {
	var b []byte
	for _, v := range values {
		b = binary.LittleEndian.AppendUint32(b, uint32(v))
	}
	return b
}

func shorts(values ...uint16) []byte {
	var b []byte
	for _, v := range values {
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	return b
}

// sample is a map of 4 by 3 cells with rooms 16 and 17 in its middle row.
func sample() []byte {
	const wall, r16, r17 = 1, 16<<3 | 7, 17<<3 | 7
	return slices.Concat(
		append([]byte{'r', 'r', 20, 0}, make([]byte, 16)...),
		block(blockGrid, []int32{2, 500, 400, 3, 4}, []byte{
			wall, wall, wall, wall,
			r16, r16, r17, 0xff,
			0, 16<<3 | 1, cellScanned, 0,
		}),
		block(blockDock, nil, ints(20050, 25060)),
		block(blockRobot, nil, ints(20100, 25070, -90)),
		block(blockPath, []int32{2, 4, 0}, shorts(20050, 25060, 20100, 25070)),
		block(blockWalls, []int32{1}, shorts(20000, 25000, 20200, 25000)),
		block(blockNoGoZones, []int32{1}, shorts(1, 2, 3, 4, 5, 6, 7, 8)),
		block(blockNoMopZones, []int32{0}, nil),
		block(999, nil, []byte("unknown blocks are skipped")),
		block(blockDigest, nil, make([]byte, 20)),
	)
}

func TestParse(t *testing.T) {
	m, err := Parse(sample())
	if err != nil {
		t.Fatal(err)
	}
	if m.Grid.Origin != (Point{20000, 25000}) || m.Grid.Width != 4 || m.Grid.Height != 3 {
		t.Errorf("grid = %+v", m.Grid)
	}
	if *m.Dock != (Pose{Point: Point{20050, 25060}}) {
		t.Errorf("dock = %+v", *m.Dock)
	}
	if *m.Robot != (Pose{Point: Point{20100, 25070}, Heading: -90}) {
		t.Errorf("robot = %+v", *m.Robot)
	}
	if want := []Point{{20050, 25060}, {20100, 25070}}; !slices.Equal(m.Path, want) {
		t.Errorf("path = %v", m.Path)
	}
	if want := []Wall{{{20000, 25000}, {20200, 25000}}}; !slices.Equal(m.Walls, want) {
		t.Errorf("walls = %v", m.Walls)
	}
	if want := []Zone{{{1, 2}, {3, 4}, {5, 6}, {7, 8}}}; !slices.Equal(m.NoGoZones, want) {
		t.Errorf("no-go zones = %v", m.NoGoZones)
	}
	want := []Room{
		{ID: 16, Min: Point{20000, 25050}, Max: Point{20100, 25100}, Center: Point{20050, 25075}, Area: 0.005},
		{ID: 17, Min: Point{20100, 25050}, Max: Point{20150, 25100}, Center: Point{20125, 25075}, Area: 0.0025},
	}
	if !slices.Equal(m.Rooms, want) {
		t.Errorf("rooms = %+v, want %+v", m.Rooms, want)
	}
}

func TestCellKind(t *testing.T) {
	for cell, want := range map[Cell]Kind{
		0: Unknown, 1: Obstacle, 16 << 3: Obstacle, 16<<3 | 1: Obstacle,
		cellScanned: Floor, cellNoRoom: Floor, 16<<3 | 7: Floor,
	} {
		if got := cell.Kind(); got != want {
			t.Errorf("Cell(%#x).Kind() = %d, want %d", byte(cell), got, want)
		}
	}
}

func TestParseInvalid(t *testing.T) {
	valid := sample()
	for name, data := range map[string][]byte{
		"empty":     nil,
		"signature": []byte("not a map"),
		"no grid":   valid[:20],
		"truncated": valid[:50],
		"huge grid": slices.Concat(valid[:20], block(blockGrid, []int32{0, 0, 1 << 30, 1 << 30}, nil)),
	} {
		if _, err := Parse(data); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestEncodePNG(t *testing.T) {
	m, err := Parse(sample())
	if err != nil {
		t.Fatal(err)
	}
	m.Path, m.Walls, m.Robot, m.Dock, m.NoGoZones = nil, nil, nil, nil, nil
	var buf bytes.Buffer
	if err := m.EncodePNG(&buf, &ImageOptions{Scale: 2}); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if size := img.Bounds().Size(); size.X != (4+2*margin)*2 || size.Y != (3+2*margin)*2 {
		t.Errorf("size = %v", size)
	}
	// The bottom row of the map is at the bottom of the image.
	for row, want := range map[int]any{0: colorObstacle, 1: colorRooms[0]} {
		if got := img.At(margin*2, (margin+2-row)*2); got != want {
			t.Errorf("row %d: colour = %v, want %v", row, got, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add(sample())
	f.Fuzz(func(_ *testing.T, data []byte) {
		if m, err := Parse(data); err == nil && len(m.Grid.Cells) < 1000 {
			m.Image(&ImageOptions{Scale: 1})
		}
	})
}
