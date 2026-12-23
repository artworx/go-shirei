//go:build darwin && !ios

package cocoabackend

import (
	"github.com/ebitengine/purego/objc"
	"go.hasen.dev/shirei"
)

// Native embeds: an NSView registered under an EmbedId is moved to wherever
// the frames of a window place that id. Each embed sits in a clip view of its
// own, so scroll ports cut it as they cut everything else. A view is hidden
// while a frame does not place it, nothing of it is visible, or floating UI
// covers it.

type embedView struct {
	view   objc.ID // the app's view, retained
	clip   objc.ID // our clipping parent, retained
	window *windowState
	shown  bool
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
		[]objc.MethodDef{{Cmd: sel("isFlipped"), Fn: viewIsFlipped}})
	return err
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
		show := !p.Covered && p.Visible.Size[0] > 0 && p.Visible.Size[1] > 0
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
