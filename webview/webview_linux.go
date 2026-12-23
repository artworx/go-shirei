//go:build linux && !android && (amd64 || arm64)

package webview

import (
	"crypto/rand"
	"fmt"
	"image"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"go.hasen.dev/shirei"
)

// A GTK window can neither be put inside a Wayland window of another toolkit
// nor be cut like the rest of the layout. So the page is drawn off screen, its
// pixels are shown as an image, and the input over the image is handed to it.

type native struct {
	view  *View
	token string // tells the messages of the top document from those of frames

	// On the GTK thread.
	window, web, content, context object
	requests                      map[object]bool
	width, height                 int32 // in widget pixels, which are device pixels / scale
	scale                         int32 // of GTK
	drawn                         bool  // a redraw is queued
	stale                         bool  // the last frame was not taken yet
	mapped                        bool
	crashes                       []time.Time

	mu    sync.Mutex
	ready *frame   // the newest, not taken yet
	free  []*frame // to draw into

	// On the UI thread.
	front, last *frame // shown, and shown before
	size        [2]int // in device pixels
	zoom        float32
	pixels      float32 // device pixels per point
	shown       bool
	loaded      time.Time
	ui          *shirei.UI
	placed      int64 // the frame of ui it was last placed in
	input       pageInput
	menu        *optionMenu
	dark        bool
}

const (
	crashesMost = 2 // within crashWindow; one more ends the reloading
	crashWindow = time.Minute
)

const messageName = "shirei"

var (
	pages = map[object]*native{} // by web view and by window, on the GTK thread

	placedMu  sync.Once
	placedAll = map[*native]bool{} // on the UI thread

	onScheme, onMessage, onPolicy, onEnded, onDamage, onScroll, onRefuse, onPermission,
	onDownload, onMenu, onMenuClose, onCopy, onDraw uintptr
)

func newNative(v *View) (*native, error) {
	if err := startGTK(); err != nil {
		return nil, err
	}
	n := &native{view: v, token: rand.Text(), requests: map[object]bool{}, zoom: 1}
	placedAll[n] = true
	placedMu.Do(func() { shirei.RegisterFrameCleanup(hideUnplaced) })
	onGTK(n.create)
	return n, nil
}

func (n *native) create() {
	options := n.view.options
	n.context = wkContext()
	if canSandbox() {
		wkSandbox(n.context, true)
	}
	wkScheme(n.context, options.Scheme, onScheme, 0, 0)
	wkSecure(wkSecurity(n.context), options.Scheme)
	connect(n.context, "download-started", onDownload, 0)

	n.content = wkContentNew()
	const topFrame, allFrames, atStart = 1, 0, 0
	// WebKitGTK does not say which frame a message is from. Only the top
	// document learns the token.
	addScript(n.content, `{
  const handler = Object.getPrototypeOf(window.webkit.messageHandlers.`+messageName+`), post = handler.postMessage, call = Reflect.apply;
  handler.postMessage = function (text) { if (typeof text === "string") call(post, this, ["`+n.token+`" + text]); };
}`, topFrame, atStart)
	if options.StartScript != "" {
		frames := int32(topFrame)
		if options.AllFrames {
			frames = allFrames
		}
		addScript(n.content, options.StartScript, frames, atStart)
	}

	n.web = newWebView(n.context, n.content)
	connect(n.content, "script-message-received::"+messageName, onMessage, n.web)
	wkContentHandler(n.content, messageName)
	if onWayland {
		addScript(n.content, clipboardScript, allFrames, atStart)
		connect(n.content, "script-message-received::"+clipboardName, onCopy, n.web)
		wkContentHandler(n.content, clipboardName)
	}
	settings := wkSettings(n.web)
	for name, on := range viewSettings {
		wkSetBool[name](settings, on)
	}
	wkSetBool[developerExtras](settings, options.Inspectable)
	wkInputMethod(n.web, 0) // text arrives composed
	if options.Transparent {
		wkBackground(n.web, &[4]float64{})
	}
	connect(n.web, "decide-policy", onPolicy, 0)
	connect(n.web, "web-process-terminated", onEnded, 0)
	connect(n.web, "permission-request", onPermission, 0)
	connect(n.web, "show-option-menu", onMenu, 0)
	for _, signal := range []string{"context-menu", "script-dialog", "run-file-chooser", "run-color-chooser", "print", "authenticate", "show-notification"} {
		connect(n.web, signal, onRefuse, 0) // they would open windows
	}

	n.window = gtkOffscreen()
	gtkPaintable(n.window, true)
	gtkAdd(n.window, n.web)
	connect(n.window, "damage-event", onDamage, 0)
	connect(n.window, "scroll-event", onScroll, 0)
	pages[n.web], pages[n.window] = n, n
	n.scale = max(1, gtkScale(n.window))
	keepSignalStacks()
}

func connect(o object, signal string, fn, data uintptr) { gSignalConnect(o, signal, fn, data, 0, 0) }

func addScript(content object, source string, frames, when int32) {
	script := wkScript(source, frames, when, 0, 0)
	wkAddScript(content, script)
	wkScriptUnref(script)
}

// settling is how long a page runs that is placed but scrolled out of sight. A
// hidden page has no layout, so it could not even say how large it wants to be.
const settling = 5 * time.Second

func (n *native) load(url string) {
	n.loaded = time.Now()
	time.AfterFunc(settling, func() { shirei.Post(func() {}) }) // a frame to hide it
	onGTK(func() { wkLoad(n.web, url) })
}

func (n *native) eval(script string) {
	onGTK(func() { wkEval(n.web, script, len(script), 0, 0, 0, 0, 0) })
}

// gestureLasts is how long WebKit counts a page as activated by the user.
const gestureLasts = 5 * time.Second

// gesturesReal goes by the input itself, since every script that WebKitGTK is
// given counts as a gesture.
func (n *native) gesturesReal() bool { return time.Since(n.input.acted) < gestureLasts }

func (n *native) setZoom(zoom float32) { n.zoom = zoom }

func (n *native) setDark(dark bool) {
	if n.dark == dark {
		return
	}
	n.dark = dark
	onGTK(func() { gObjectSetInt(gtkSettings(), "gtk-application-prefer-dark-theme", toInt(dark), 0) })
}

func toInt(on bool) int32 {
	if on {
		return 1
	}
	return 0
}

func (n *native) close() {
	delete(placedAll, n)
	n.menu = nil
	onGTK(func() {
		delete(pages, n.web)
		delete(pages, n.window)
		for request := range n.requests {
			gObjectUnref(request)
		}
		n.requests = nil
		gtkDestroy(n.window)
		gObjectUnref(n.content)
		gObjectUnref(n.context)
	})
}

// place shows the page in the current container.
func (n *native) place() {
	host := shirei.GetHost()
	n.ui, n.placed = shirei.ActiveUI(), shirei.GetFrameNumber()
	size := shirei.GetResolvedSize()
	seen := shirei.GetScreenRect().Size
	n.show(size, host, seen[0] > 0 && seen[1] > 0 || time.Since(n.loaded) < settling)
	n.takeFrame()
	if n.front != nil {
		use := shirei.UseOpaqueImage
		if n.view.options.Transparent {
			use = shirei.UseImage
		}
		shirei.FillWithImage(use(fmt.Sprintf("webview %d", n.view.id), n.front.image))
	}
	n.handleInput(host)
	n.showMenu(host)
}

// show passes on where the page is seen, if that changed.
func (n *native) show(size shirei.Vec2, host *shirei.Host, seen bool) {
	device := [2]int{int(size[0]*host.WindowScale + .5), int(size[1]*host.WindowScale + .5)}
	seen = seen && device[0] > 0 && device[1] > 0
	pixels := host.WindowScale * n.zoom
	if host.ViewZoom > 0 {
		pixels /= host.ViewZoom // SetZoom has it already
	}
	if seen && (device != n.size || pixels != n.pixels) {
		n.size, n.pixels = device, pixels
		onGTK(func() {
			n.width, n.height = (int32(device[0])+n.scale-1)/n.scale, (int32(device[1])+n.scale-1)/n.scale
			gtkSizeRequest(n.web, n.width, n.height)
			wkZoom(n.web, float64(pixels)/float64(n.scale))
		})
	}
	if seen == n.shown {
		return
	}
	n.shown = seen
	onGTK(func() {
		n.mapped = seen
		if seen {
			gtkShowAll(n.window)
		} else {
			gtkHide(n.window) // the page learns that it is hidden and rests
		}
	})
	if !seen {
		n.releaseInput()
		n.mu.Lock()
		n.free = nil
		n.mu.Unlock()
	}
}

// hideUnplaced runs after each window's build.
func hideUnplaced() {
	ui, now := shirei.ActiveUI(), shirei.GetFrameNumber()
	for n := range placedAll {
		if n.ui == ui && n.shown && n.placed != now {
			n.show(shirei.Vec2{}, shirei.GetHost(), false)
		}
	}
}

// takeFrame takes over the newest frame. The one before the last is free then,
// as nothing draws it any more.
func (n *native) takeFrame() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.ready == nil {
		return
	}
	if n.last != nil && n.shown {
		n.free = append(n.free, n.last)
	}
	n.last, n.front, n.ready = n.front, n.ready, nil
	onGTK(func() {
		if n.stale {
			n.stale = false
			n.queueDraw()
		}
	})
}

// queueDraw redraws once GTK is done with its frame.
func (n *native) queueDraw() {
	if !n.drawn && pages[n.web] == n {
		n.drawn = true
		gIdleAdd(200, onDraw, n.web, 0) // G_PRIORITY_DEFAULT_IDLE
	}
}

func (n *native) draw() {
	n.drawn = false
	gtkCheckResize(n.window) // it must have its layout to be drawn
	width, height := int(n.width*n.scale), int(n.height*n.scale)
	if width <= 0 || height <= 0 || !n.mapped {
		return
	}
	n.mu.Lock()
	n.stale = n.ready != nil
	if n.stale {
		n.mu.Unlock()
		return // the window has not kept up; takeFrame goes on
	}
	var old *frame
	if last := len(n.free) - 1; last >= 0 {
		old, n.free = n.free[last], n.free[:last]
	}
	n.mu.Unlock()

	next := nextFrame(old, width, height)
	picture := next.image
	clear(picture.Pix)
	surface := cairoSurface(unsafe.Pointer(&picture.Pix[0]), 0, int32(width), int32(height), int32(picture.Stride)) // CAIRO_FORMAT_ARGB32
	cairo := cairoCreate(surface)
	if n.scale != 1 {
		cairoScale(cairo, float64(n.scale), float64(n.scale))
	}
	gtkDraw(n.window, cairo)
	cairoFree(cairo)
	cairoFlush(surface)
	cairoFreeSurface(surface)
	pixels := unsafe.Slice((*uint32)(unsafe.Pointer(&picture.Pix[0])), width*height)
	for i, p := range pixels { // BGRA to RGBA
		pixels[i] = p&0xff00ff00 | p>>16&0xff | p&0xff<<16
	}

	n.mu.Lock()
	n.ready = next
	n.mu.Unlock()
	shirei.Post(func() {}) // wakes the window, also when it is idle
}

// frame is a picture of the page. The renderer caches pictures by the address
// of their pixels, so each use of the memory starts at another one.
type frame struct {
	memory []byte
	start  int
	image  *image.RGBA
}

const frameStarts = 16

// nextFrame reuses old's memory if it fits.
func nextFrame(old *frame, width, height int) *frame {
	size, f := width*height*4, &frame{}
	if old != nil && old.image.Rect.Dx() == width && old.image.Rect.Dy() == height {
		f.memory, f.start = old.memory, (old.start+4)%(frameStarts*4)
	} else {
		f.memory = make([]byte, size+frameStarts*4)
	}
	f.image = &image.RGBA{Pix: f.memory[f.start:][:size:size], Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
	return f
}

// post runs fn on the UI thread while the view is open.
func (n *native) post(fn func()) {
	shirei.Post(func() {
		if !n.view.closed {
			fn()
		}
	})
}

func (n *native) finish(request object, r Response) {
	if !n.requests[request] {
		return
	}
	delete(n.requests, request)
	defer gObjectUnref(request)
	var at unsafe.Pointer
	if len(r.Body) > 0 {
		at = unsafe.Pointer(&r.Body[0])
	}
	data := gBytesNew(at, uintptr(len(r.Body))) // a copy
	runtime.KeepAlive(r.Body)
	stream := gBytesStream(data)
	response := wkResponse(stream, int64(len(r.Body)))
	gBytesUnref(data)
	gObjectUnref(stream)
	status := r.Status
	if status == 0 {
		status = http.StatusOK
	}
	wkResponseStatus(response, uint32(status), http.StatusText(status))
	if kind := r.Header.Get("Content-Type"); kind != "" {
		wkResponseType(response, kind)
	}
	headers := soupHeaders(1) // SOUP_MESSAGE_HEADERS_RESPONSE
	for name, values := range r.Header {
		for _, value := range values {
			soupAppend(headers, name, value)
		}
	}
	wkResponseHeader(response, headers) // takes the headers over
	wkFinish(request, response)
	gObjectUnref(response)
}

func (n *native) crashed() {
	now := time.Now()
	n.crashes = slices.DeleteFunc(n.crashes, func(at time.Time) bool { return now.Sub(at) > crashWindow })
	n.crashes = append(n.crashes, now)
	if len(n.crashes) <= crashesMost {
		wkReload(n.web)
		return
	}
	n.post(func() {
		if n.view.options.OnCrash != nil {
			n.view.options.OnCrash()
		}
	})
}

// registerCallbacks makes the C functions that GLib calls, on the GTK thread.
func registerCallbacks() {
	onScheme = purego.NewCallback(func(request object, _ uintptr) uintptr {
		web := wkRequestView(request)
		n := pages[web]
		if n == nil {
			return 0
		}
		gObjectRef(request)
		n.requests[request] = true
		url := wkRequestURI(request)
		load := Request{URL: url, MainFrame: url == wkURI(web)}
		var once sync.Once
		n.post(func() {
			n.view.options.Serve(load, func(r Response) {
				once.Do(func() { onGTK(func() { n.finish(request, r) }) })
			})
		})
		return 0
	})
	hear := func(tell func(n *native, message string, main bool)) uintptr {
		return purego.NewCallback(func(_ object, result uintptr, web object) uintptr {
			n, value := pages[web], wkResultValue(result)
			if n == nil || !jscIsString(value) {
				return 0 // only text is passed on
			}
			at := jscToString(value)
			message, main := strings.CutPrefix(text(at), n.token)
			gFree(at)
			n.post(func() { tell(n, message, main) })
			return 0
		})
	}
	onMessage = hear(func(n *native, message string, main bool) {
		if n.view.options.OnMessage != nil {
			n.view.options.OnMessage(message, main)
		}
	})
	onCopy = hear(func(n *native, message string, _ bool) { n.copy(message) })
	onPolicy = purego.NewCallback(func(web, decision object, kind int32) uintptr {
		n := pages[web]
		const newWindow, response = 1, 2
		if n == nil || kind == response {
			return 0
		}
		action := wkNavAction(decision)
		url := wkURIRequestURI(wkNavRequest(action))
		scheme, _, _ := strings.Cut(url, ":")
		if kind != newWindow && (strings.EqualFold(scheme, n.view.options.Scheme) || scheme == "about") {
			wkUse(decision)
			return 1
		}
		wkIgnore(decision)
		nav := Navigation{URL: url, MainFrame: true, ByUser: wkNavType(action) == 0, NewWindow: kind == newWindow} // WEBKIT_NAVIGATION_TYPE_LINK_CLICKED
		n.post(func() {
			if n.view.options.OnNavigate != nil {
				n.view.options.OnNavigate(nav)
			}
		})
		return 1
	})
	onEnded = purego.NewCallback(func(web object, _ int32, _ uintptr) uintptr {
		if n := pages[web]; n != nil {
			n.crashed()
		}
		return 0
	})
	onRefuse = purego.NewCallback(func(object, uintptr, uintptr, uintptr) uintptr { return 1 })
	onPermission = purego.NewCallback(func(_, request object, _ uintptr) uintptr {
		wkDeny(request)
		return 1
	})
	onDownload = purego.NewCallback(func(_, download object, _ uintptr) uintptr {
		wkCancelDownload(download)
		return 0
	})
	onDamage = purego.NewCallback(func(window object, _, _ uintptr) uintptr {
		if n := pages[window]; n != nil {
			n.queueDraw()
		}
		return 0
	})
	onDraw = purego.NewCallback(func(web object) uintptr {
		if n := pages[web]; n != nil {
			n.draw()
		}
		return 0 // G_SOURCE_REMOVE
	})
	registerInputCallbacks()
}
