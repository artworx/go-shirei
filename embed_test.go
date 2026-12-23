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
	if covers := out.Embeds[0].Covers; len(covers) != 1 || covers[0].Rect != (Rect{Origin: Vec2{10, 50}, Size: Vec2{50, 50}}) || out.Embeds[0].Covered || len(out.Embeds[1].Covers) != 0 {
		t.Fatalf("cover = %+v", out.Embeds)
	}
	out = RunFrameFn(func() {})
	if len(out.Embeds) != 0 {
		t.Fatalf("stale embeds %+v", out.Embeds)
	}
}

func TestEmbedCovers(t *testing.T) {
	ui.Host.WindowSize = Vec2{400, 300}
	frame := func(attrs ...AttrsFn) EmbedPlacement {
		var out FrameOutputData
		for range 2 {
			out = RunFrameFn(func() {
				Container(Attrs(FixSize(200, 100)), func() { Embed(1) })
				Element(Attrs(append([]AttrsFn{FixSize(200, 20), NoAnimate}, attrs...)...))
			})
		}
		return out.Embeds[0]
	}
	if got := frame(Float(0, 80), Corners(4)); len(got.Covers) != 1 || got.Covers[0].Corners != (Vec4{4, 4, 4, 4}) || got.Covered {
		t.Errorf("float = %+v", got)
	}
	if got := frame(Float(0, 80), UnderEmbeds); len(got.Covers) != 0 || got.Covered {
		t.Errorf("decoration = %+v", got)
	}
	if got := frame(Float(0, 0), FixSize(400, 300)); !got.Covered {
		t.Errorf("scrim = %+v", got)
	}

	box := func(x, y, w, h float32) EmbedCover {
		return EmbedCover{Rect: Rect{Origin: Vec2{x, y}, Size: Vec2{w, h}}}
	}
	covers := addCover(nil, box(0, 0, 10, 10))
	covers = addCover(covers, box(2, 2, 3, 3)) // inside
	covers = addCover(covers, box(30, 0, 10, 10))
	if len(covers) != 2 {
		t.Fatalf("covers = %+v", covers)
	}
	if covers = addCover(covers, box(5, 5, 30, 10)); len(covers) != 1 || covers[0].Rect != (Rect{Size: Vec2{40, 15}}) {
		t.Fatalf("joined = %+v", covers)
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
			Element(Attrs(Float(5, 25), FixSize(10, 10), NoAnimate))
		})
	}
	got := out.Embeds[0]
	if got.Zoom != 2 || got.Rect != (Rect{Origin: Vec2{0, 40}, Size: Vec2{100, 60}}) {
		t.Fatalf("zoomed = %+v", got)
	}
	if len(got.Covers) != 1 || got.Covers[0].Rect != (Rect{Origin: Vec2{10, 50}, Size: Vec2{20, 20}}) {
		t.Fatalf("zoomed covers = %+v", got.Covers)
	}
}
