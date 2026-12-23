// Package webview embeds a platform web view in a Shirei layout.
//
// A View is a native view placed through shirei.Embed: build a container of
// the size you want and call Place inside it. The view draws above everything
// Shirei paints, so floating UI over it cuts a hole in it (see
// shirei.EmbedPlacement).
//
// The page can only load what the app serves under the custom Scheme, and every
// navigation away from it is refused and reported to OnNavigate instead. Pages
// talk to the app with
//
//	window.webkit.messageHandlers.shirei.postMessage(text)
//
// which arrives in OnMessage, and the app answers with Eval. Nothing a page
// stores outlives its view.
//
// Every method must run on the UI thread, inside a frame or a shirei.Post
// callback. Callbacks run there too, under the frame lock.
//
// Supported on macOS (WKWebView). Elsewhere New returns ErrUnsupported.
package webview

import (
	"errors"
	"net/http"

	"go.hasen.dev/shirei"
)

// ErrUnsupported is returned by New where this platform has no web view.
var ErrUnsupported = errors.New("webview: not supported on this platform")

// Request is a load of a URL under the custom scheme.
type Request struct {
	URL string
	// MainFrame is set for the top document, not for frames and subresources.
	MainFrame bool
}

// Response answers a Request.
type Response struct {
	Status int // 200 if zero
	Header http.Header
	Body   []byte
}

// Navigation is a page's attempt to leave what the app serves: a link, a
// form, a redirect or window.open.
type Navigation struct {
	URL       string
	MainFrame bool
	// ByUser is set for a followed link. A script can click a link too, so
	// this does not prove that the user meant to go there.
	ByUser bool
	// NewWindow is set for target=_blank and window.open.
	NewWindow bool
}

// Options configure a View. Only Scheme and Serve are required.
type Options struct {
	// Scheme is the custom URL scheme the app serves, such as "app". All its
	// hosts are separate origins.
	Scheme string
	// Serve answers loads under Scheme. Call respond once, from any goroutine.
	Serve func(request Request, respond func(Response))
	// OnMessage receives what the page posts. MainFrame tells whether the top
	// document sent it, rather than a frame inside it.
	OnMessage func(text string, mainFrame bool)
	// OnNavigate hears of refused navigations.
	OnNavigate func(Navigation)
	// OnCrash is called when the page's process died so often that it is no
	// longer reloaded. A first crash only reloads the page.
	OnCrash func()
	// StartScript runs at the start of the top document, before its own
	// scripts.
	StartScript string
	// AllFrames runs StartScript in the frames of the page too.
	AllFrames bool
	// Transparent lets the layout show through where the page has no
	// background.
	Transparent bool
	// Inspectable allows Safari's Web Inspector to attach.
	Inspectable bool
}

// View is one web view. Close it when it is no longer shown.
type View struct {
	id      shirei.EmbedId
	options Options
	native  *native
	closed  bool
}

var nextID shirei.EmbedId = 1 << 40 // apart from ids that apps choose

// New makes a hidden view. Load something into it and place it.
func New(options Options) (*View, error) {
	if options.Scheme == "" || options.Serve == nil {
		return nil, errors.New("webview: Scheme and Serve are required")
	}
	v := &View{id: nextID, options: options}
	nextID++
	n, err := newNative(v)
	if err != nil {
		return nil, err
	}
	v.native = n
	return v, nil
}

// Place puts the view in the current container's box. Call it every frame the
// view should show.
func (v *View) Place() {
	if v != nil && !v.closed {
		shirei.Embed(v.id)
	}
}

// Load opens url, which should be under the custom scheme.
func (v *View) Load(url string) {
	if v != nil && !v.closed {
		v.native.load(url)
	}
}

// Eval runs script in the top document and ignores its result.
func (v *View) Eval(script string) {
	if v != nil && !v.closed {
		v.native.eval(script)
	}
}

// GesturesReal reports whether navigator.userActivation in the page means that
// the user did something. Otherwise Eval sets it too.
func (v *View) GesturesReal() bool { return v != nil && !v.closed && v.native.gesturesReal() }

// SetZoom scales the page, such as with the app's view zoom.
func (v *View) SetZoom(zoom float32) {
	if v != nil && !v.closed && zoom > 0 {
		v.native.setZoom(zoom)
	}
}

// Close removes the view and frees what its page used.
func (v *View) Close() {
	if v == nil || v.closed {
		return
	}
	v.closed = true
	v.native.close()
}

// Closed reports whether Close ran.
func (v *View) Closed() bool { return v == nil || v.closed }
