package shirei

import (
	"os"
	"testing"
)

func TestFontInstancesDifferByWeight(t *testing.T) {
	const path = "/System/Library/Fonts/SFNS.ttf"
	if _, err := os.Stat(path); err != nil {
		t.Skip("needs the macOS system font, a variable font")
	}
	const family = "Shirei Instance Test"
	instance := func(weight Weight) FontInstance {
		return FontInstance{Family: family, Aspect: FontAspect{Weight: weight}, Axes: map[string]float32{"wght": float32(weight)}}
	}
	if !UseFontInstances(path, instance(WeightNormal), instance(WeightBold)) {
		t.Fatal("the variable font was not registered")
	}
	width := func(weight Weight) float32 {
		id := LookupFace(FaceLookupKey{family, FontAspect{Weight: weight, Style: StyleNormal, Stretch: StretchNormal}})
		if id == 0 {
			t.Fatalf("weight %v is not registered", weight)
		}
		glyph := LookupGlyph(id, 'n')
		before := GlyphWidth(id, glyph)
		// An idle file-backed face is dropped and parsed again later.
		faceRegistryMu.Lock()
		res.faces[id].parsed = nil
		faceRegistryMu.Unlock()
		if after := GlyphWidth(id, glyph); after != before {
			t.Errorf("weight %v is %v wide after a reload, was %v", weight, after, before)
		}
		return before
	}
	if regular, bold := width(WeightNormal), width(WeightBold); regular <= 0 || bold <= regular {
		t.Errorf("regular is %v wide and bold is %v", regular, bold)
	}
	if UseFontInstances("/System/Library/Fonts/Menlo.ttc", instance(WeightNormal)) || UseFontInstances("/missing.ttf") {
		t.Error("a font without axes was accepted")
	}
}
