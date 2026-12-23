package shirei

import "testing"

func TestCaptureInput(t *testing.T) {
	old := ActiveUI()
	defer bindUI(old)
	bindUI(NewUI())
	GetHost().WindowSize = Vec2{200, 200}
	GetInputState().MousePoint = Vec2{50, 50}
	var got CapturedInput
	var outer Vec2
	var key KeyCode
	var text string
	shared := false
	frame := func() {
		RunFrameFn(func() {
			// Built before the capturing container, as window shortcuts are.
			key, text = GetFrameInput().Key, GetFrameInput().Text
			Container(Attrs(FixSize(200, 200), Clip), func() {
				ScrollOnInput()
				outer = GetScrollOffset()
				Container(Attrs(FixSize(100, 100)), func() {
					FocusOnClick()
					if in := CaptureInput(func(KeyCombo) bool { return shared }); in != (CapturedInput{}) {
						got = in
					}
				})
				Element(Attrs(FixSize(10, 1000)))
			})
		})
	}
	frame()
	frame()
	GetFrameInput().Scroll = Vec2{0, 30}
	GetFrameInput().Key, GetFrameInput().Text = KeyA, "a"
	frame()
	if got != (CapturedInput{Scroll: Vec2{0, 30}}) || outer[1] != 0 || key != KeyA || text != "a" {
		t.Fatalf("unfocused: captured %+v, outer scrolled %v, window got %v %q", got, outer, key, text)
	}
	got = CapturedInput{}
	PassScroll(Vec2{0, 30})
	frame()
	if got != (CapturedInput{}) || outer[1] != 30 {
		t.Fatalf("passed on: captured %+v, outer scrolled %v", got, outer)
	}
	GetFrameInput().Mouse = MouseClick
	frame()
	for _, shared = range []bool{false, true} {
		GetFrameInput().Key, GetFrameInput().Text = KeyTab, "b"
		var seen KeyCode
		if shared {
			seen = KeyTab
		}
		frame()
		if got.Key != KeyTab || got.Text != "b" || key != seen || text != "" {
			t.Fatalf("focused, shared %v: captured %+v, window got %v %q", shared, got, key, text)
		}
		FocusImmediateOn(FocusedId())
	}
	GetInputState().MousePoint = Vec2{150, 150}
	frame()
	got = CapturedInput{}
	GetFrameInput().Scroll = Vec2{0, 30}
	frame()
	if got.Scroll != (Vec2{}) || outer[1] != 60 {
		t.Fatalf("pointer beside it: captured %+v, outer scrolled %v", got, outer)
	}
}
