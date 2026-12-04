//go:build linux || (darwin && x11darwin)

package x11backend

import (
	"go.hasen.dev/shirei"
	"testing"
)

func TestDragScreenAndContentCoordinates(t *testing.T) {
	origin, scale := primaryOrigin, mainWindow.windowScale
	defer func() { primaryOrigin, mainWindow.windowScale = origin, scale }()
	primaryOrigin, mainWindow.windowScale = shirei.Vec2{1920, 400}, 2
	if x, y := rootPixels(shirei.Vec2{-600, 40}); x != 720 || y != 480 {
		t.Fatal(x, y)
	}
	if p := screenLogicalPoint(720, 480); p != (shirei.Vec2{-600, 40}) {
		t.Fatalf("screen logical point = %v", p)
	}
	w := &windowState{curW: 320, curH: 200, windowScale: 2, popupID: 4}
	if id, p, ok := x11ContentPoint(w, 100, 80); id != 4 || p != (shirei.Vec2{50, 40}) || !ok {
		t.Fatal(id, p, ok)
	}
	if _, _, ok := x11ContentPoint(w, -1, 10); ok {
		t.Fatal("accepted window border")
	}
}
