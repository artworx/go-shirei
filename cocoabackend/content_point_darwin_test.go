//go:build darwin && !ios

package cocoabackend

import (
	"go.hasen.dev/shirei"
	"testing"
)

func TestContentPoint(t *testing.T) {
	r := nsRect{Origin: nsPoint{X: -300, Y: 100}, Size: nsSize{Width: 240, Height: 160}}
	for _, c := range []struct {
		x, y  float64
		local shirei.Vec2
		ok    bool
	}{
		{-300, 260, shirei.Vec2{0, 0}, true}, {-200, 230, shirei.Vec2{100, 30}, true},
		{-200, 275, shirei.Vec2{100, -15}, false}, {-60, 100, shirei.Vec2{240, 160}, false},
	} {
		p, ok := contentPoint(r, nsPoint{X: c.x, Y: c.y})
		if p != c.local || ok != c.ok {
			t.Errorf("contentPoint(%v,%v) = %v,%v", c.x, c.y, p, ok)
		}
	}
}
