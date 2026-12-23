//go:build darwin && !ios

package cocoabackend

import (
	"slices"

	"github.com/ebitengine/purego/objc"
	"go.hasen.dev/shirei"
)

// Native embeds: an NSView registered under an EmbedId is moved to wherever
// the frames of a window place that id. Each embed sits in a clip view of its
// own, so scroll ports cut it as they cut everything else. Where floating UI
// is over a view, the clip view has a hole that shows it and lets clicks
// through. A view is hidden while a frame does not place it, nothing of it is
// visible, or floating UI covers all of it.

type embedView struct {
	view   objc.ID // the app's view, retained
	clip   objc.ID // our clipping parent, retained
	window *windowState
	shown  bool
	holes  []shirei.EmbedCover // cut out of clip, in its coordinates
	size   nsSize              // of clip, when the holes were cut
}

var embedViews = map[shirei.EmbedId]*embedView{}
var embedClipClass objc.Class

// AttachEmbed shows view, an NSView, in place of the embed id. It retains the
// view until DetachEmbed. Call it on the UI thread.
func AttachEmbed(id shirei.EmbedId, view uintptr) {
	if id == 0 || view == 0 || ensureAppkit() != nil || ensureEmbedClass() != nil {
		return
	}
	DetachEmbed(id)
	v := objc.ID(view)
	v.Send(sel("retain"))
	clip := objc.ID(embedClipClass).Send(sel("alloc")).Send(sel("initWithFrame:"), nsRect{})
	clip.Send(sel("setWantsLayer:"), true)
	clip.Send(sel("layer")).Send(sel("setMasksToBounds:"), true)
	clip.Send(sel("setHidden:"), true)
	clip.Send(sel("addSubview:"), v)
	embedViews[id] = &embedView{view: v, clip: clip}
	requestRedraw()
}

// DetachEmbed removes the view of id and releases it.
func DetachEmbed(id shirei.EmbedId) {
	e := embedViews[id]
	if e == nil {
		return
	}
	delete(embedViews, id)
	e.view.Send(sel("removeFromSuperview"))
	e.clip.Send(sel("removeFromSuperview"))
	e.view.Send(sel("release"))
	e.clip.Send(sel("release"))
}

func ensureEmbedClass() error {
	if embedClipClass != 0 {
		return nil
	}
	var err error
	embedClipClass, err = objc.RegisterClass("ShireiEmbedClip", objc.GetClass("NSView"), nil, nil,
		[]objc.MethodDef{
			{Cmd: sel("isFlipped"), Fn: viewIsFlipped},
			{Cmd: sel("hitTest:"), Fn: embedHitTest},
		})
	return err
}

// embedHitTest gives clicks in a hole to the view below. The point is in the
// parent's coordinates, which are the window points of the placements; as two
// floats it arrives in the same registers as an NSPoint.
func embedHitTest(self objc.ID, cmd objc.SEL, x, y float64) objc.ID {
	for _, e := range embedViews {
		if e.clip != self {
			continue
		}
		origin := objc.Send[nsRect](self, sel("frame")).Origin
		for _, hole := range e.holes {
			r := embedRect(hole.Rect)
			if left, top := x-origin.X-r.Origin.X, y-origin.Y-r.Origin.Y; left >= 0 && top >= 0 && left < r.Size.Width && top < r.Size.Height {
				return 0
			}
		}
	}
	return objc.SendSuper[objc.ID](self, cmd, nsPoint{X: x, Y: y})
}

// canCutHoles: NSBezierPath has had CGPath since macOS 14. Before that, a view
// hides while anything is over it.
func canCutHoles() bool {
	return objc.Send[bool](objc.ID(objc.GetClass("NSBezierPath")), sel("instancesRespondToSelector:"), sel("CGPath"))
}

// cutHoles masks the clip view so the covers show through it.
func (e *embedView) cutHoles(visible shirei.Rect, covers []shirei.EmbedCover) {
	holes := make([]shirei.EmbedCover, len(covers))
	for i, cover := range covers {
		cover.Rect.Origin[0] -= visible.Origin[0]
		cover.Rect.Origin[1] -= visible.Origin[1]
		holes[i] = cover
	}
	size := embedRect(visible).Size
	if slices.Equal(holes, e.holes) && (size == e.size || len(holes) == 0) {
		return
	}
	e.holes, e.size = holes, size
	layer := e.clip.Send(sel("layer"))
	if len(holes) == 0 {
		layer.Send(sel("setMask:"), objc.ID(0))
		return
	}
	// Even-odd: the box minus the covers, which never overlap each other.
	bezier := func(r nsRect, radius float64) objc.ID {
		return objc.ID(objc.GetClass("NSBezierPath")).Send(sel("bezierPathWithRoundedRect:xRadius:yRadius:"), r, radius, radius)
	}
	// The box reaches past the view, so no edge of the mask shows at the view's.
	const past = 10000
	path := bezier(nsRect{Origin: nsPoint{X: -past, Y: -past}, Size: nsSize{Width: size.Width + 2*past, Height: size.Height + 2*past}}, 0)
	for _, hole := range holes {
		r := embedRect(hole.Rect)
		radius := float64(max(hole.Corners[0], hole.Corners[1], hole.Corners[2], hole.Corners[3]))
		path.Send(sel("appendBezierPath:"), bezier(r, min(radius, r.Size.Width/2, r.Size.Height/2)))
	}
	mask := objc.ID(objc.GetClass("CAShapeLayer")).Send(sel("layer"))
	mask.Send(sel("setFrame:"), nsRect{Size: size})
	mask.Send(sel("setFillRule:"), nsString("even-odd"))
	mask.Send(sel("setPath:"), path.Send(sel("CGPath")))
	layer.Send(sel("setMask:"), mask)
}

// placeEmbeds applies one presented frame's placements to the current window.
func placeEmbeds(placements []shirei.EmbedPlacement) {
	w := currentWindow
	if w.gView == 0 || len(embedViews) == 0 {
		return
	}
	placed := make(map[shirei.EmbedId]bool, len(placements))
	for _, p := range placements {
		e := embedViews[p.Id]
		if e == nil {
			continue
		}
		placed[p.Id] = true
		show := !p.Covered && p.Visible.Size[0] > 0 && p.Visible.Size[1] > 0 && (len(p.Covers) == 0 || canCutHoles())
		if e.window != w {
			e.clip.Send(sel("removeFromSuperview"))
			w.gView.Send(sel("addSubview:"), e.clip)
			e.window = w
		}
		if show {
			visible := embedRect(p.Visible)
			e.clip.Send(sel("setFrame:"), visible)
			inner := embedRect(p.Rect)
			inner.Origin.X -= visible.Origin.X
			inner.Origin.Y -= visible.Origin.Y
			if objc.Send[nsRect](e.view, sel("frame")) != inner {
				e.view.Send(sel("setFrame:"), inner)
			}
			e.cutHoles(p.Visible, p.Covers)
			radius := max(p.Corners[0], p.Corners[1], p.Corners[2], p.Corners[3])
			e.view.Send(sel("setWantsLayer:"), true)
			layer := e.view.Send(sel("layer"))
			if layer != 0 {
				layer.Send(sel("setCornerRadius:"), float64(radius))
				layer.Send(sel("setMasksToBounds:"), radius > 0)
			}
		}
		setEmbedShown(e, show)
	}
	for id, e := range embedViews {
		if e.window == w && !placed[id] {
			setEmbedShown(e, false)
		}
	}
}

func setEmbedShown(e *embedView, show bool) {
	if e.shown == show {
		return
	}
	e.shown = show
	e.clip.Send(sel("setHidden:"), !show)
	if !show && e.window != nil && e.window.gWindow != 0 {
		// Keys go back to the app when its focused view disappears.
		responder := e.window.gWindow.Send(sel("firstResponder"))
		if responder != 0 && objc.Send[bool](responder, sel("isKindOfClass:"), objc.ID(objc.GetClass("NSView"))) &&
			objc.Send[bool](responder, sel("isDescendantOf:"), e.clip) {
			e.window.gWindow.Send(sel("makeFirstResponder:"), e.window.gView)
		}
	}
}

func embedRect(r shirei.Rect) nsRect {
	return nsRect{
		Origin: nsPoint{X: float64(r.Origin[0]), Y: float64(r.Origin[1])},
		Size:   nsSize{Width: float64(r.Size[0]), Height: float64(r.Size[1])},
	}
}

// takeKeysBack gives keyboard focus back to the Shirei view when the user
// clicks it while an embedded view had it.
func takeKeysBack(view objc.ID) {
	win := view.Send(sel("window"))
	if win != 0 && win.Send(sel("firstResponder")) != view {
		win.Send(sel("makeFirstResponder:"), view)
	}
}
