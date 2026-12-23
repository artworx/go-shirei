package shirei

import "testing"

func TestEmbedPlacementClipAndCover(t *testing.T) {
	ui.Host.WindowSize = Vec2{400, 300}
	frame := func(popup bool) FrameOutputData {
		return RunFrameFn(func() {
			Container(Attrs(FixSize(400, 100), Clip), func() {
				Container(Attrs(FixSize(200, 40)), func() {})
				Container(Attrs(FixSize(200, 120), Corners(6)), func() { Embed(7) })
			})
			Container(Attrs(FixSize(200, 40)), func() { Embed(8) })
			if popup {
				Popup(func() {
					Container(Attrs(Float(10, 50), FixSize(50, 50)), func() {})
				})
			}
		})
	}
	out := frame(false)
	out = frame(false)
	if len(out.Embeds) != 2 {
		t.Fatalf("embeds = %+v", out.Embeds)
	}
	first := out.Embeds[0]
	if first.Id != 7 || first.Rect != (Rect{Origin: Vec2{0, 40}, Size: Vec2{200, 120}}) {
		t.Fatalf("first = %+v", first)
	}
	if first.Visible != (Rect{Origin: Vec2{0, 40}, Size: Vec2{200, 60}}) {
		t.Fatalf("visible = %+v", first.Visible)
	}
	if first.Corners != (Vec4{6, 6, 6, 6}) || first.Covered || first.Zoom != 1 {
		t.Fatalf("first = %+v", first)
	}

	out = frame(true)
	if !out.Embeds[0].Covered || out.Embeds[1].Covered {
		t.Fatalf("cover = %+v", out.Embeds)
	}
	out = RunFrameFn(func() {})
	if len(out.Embeds) != 0 {
		t.Fatalf("stale embeds %+v", out.Embeds)
	}
}

func TestEmbedZoom(t *testing.T) {
	ui.Host.WindowSize = Vec2{400, 300}
	ui.Host.ViewZoom = 2
	defer func() { ui.Host.ViewZoom = 0 }()
	var out FrameOutputData
	for range 2 {
		out = RunFrameFn(func() {
			Container(Attrs(FixSize(50, 20)), func() {})
			Container(Attrs(FixSize(50, 30)), func() { Embed(1) })
		})
	}
	got := out.Embeds[0]
	if got.Zoom != 2 || got.Rect != (Rect{Origin: Vec2{0, 40}, Size: Vec2{100, 60}}) {
		t.Fatalf("zoomed = %+v", got)
	}
}
