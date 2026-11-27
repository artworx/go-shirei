//go:build linux || (darwin && x11darwin)

package x11backend

import (
	"fmt"
	"math"
	"sync"
	"sync/atomic"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	g "go.hasen.dev/generic"
	"go.hasen.dev/shirei"
)

var uiThreadID atomic.Int64
var popupWindows = map[shirei.PopupWindow]*windowState{}
var nextPopupID shirei.PopupWindow
var mainCloseRequested bool
var closeQueue struct {
	sync.Mutex
	ids []shirei.PopupWindow
}

// SetupTransparent preserves per-pixel alpha. Requires an X11 compositing
// manager for desktop transparency. Call before Run.
func SetupTransparent() { mainWindow.ui.Host.TransparentBackground = true }

// SetupUndecorated requests a window without title bar or buttons. Call before Run.
func SetupUndecorated() { mainWindow.undecorated = true }

// OpenPopupWindow opens an owned auxiliary window with independent UI state.
func OpenPopupWindow(options shirei.PopupWindowOptions, root shirei.FrameFn) (shirei.PopupWindow, error) {
	if uiThreadID.Load() == 0 || uiThreadID.Load() != threadID() {
		return 0, fmt.Errorf("OpenPopupWindow must run on the UI thread after Run starts")
	}
	owner := currentWindow
	if options.TopLevel && !options.Floating {
		owner = mainWindow
	}
	if owner.closed || mainCloseRequested {
		return 0, fmt.Errorf("OpenPopupWindow requires a running owner window")
	}
	if root == nil || options.Width <= 0 || options.Height <= 0 {
		return 0, fmt.Errorf("OpenPopupWindow requires a root view and positive content dimensions")
	}
	if p := options.Position; p != nil && (math.IsNaN(float64(p[0])) || math.IsNaN(float64(p[1])) || math.IsInf(float64(p[0]), 0) || math.IsInf(float64(p[1]), 0)) {
		return 0, fmt.Errorf("OpenPopupWindow position must be finite")
	}
	if options.Transparent && argbVisual == 0 {
		return 0, fmt.Errorf("X11 ARGB visual unavailable")
	}
	w := &windowState{ui: shirei.NewUI(), owner: owner, frameFn: root, winTitle: options.Title, winW: options.Width, winH: options.Height, windowScale: owner.windowScale, undecorated: options.Undecorated, dirty: true, onClose: options.OnClose}
	w.onCloseRequest = options.OnCloseRequest
	w.ui.Host.WindowSize = shirei.Vec2{float32(options.Width), float32(options.Height)}
	w.ui.Host.WindowScale = w.windowScale
	w.ui.Host.GlyphCacheBudgetBytes = glyphCacheBudget
	w.ui.Host.TransparentBackground = options.Transparent
	w.ui.Host.WindowTitle = options.Title
	w.ui.Host.WindowHandle = options.Handle
	w.ui.Host.EscapeHatchBackendContext = Context{window: w}
	leave := enterWindow(w)
	err := createWindow()
	leave()
	if err != nil {
		return 0, err
	}
	leave = enterWindow(w)
	imeInit()
	leave()
	nextPopupID++
	w.popupID = nextPopupID
	popupWindows[w.popupID] = w
	windowsByID[w.win] = w
	w.unsubscribe = shirei.RegisterWindowUI(w.ui)
	if !options.TopLevel {
		data := make([]byte, 4)
		xgb.Put32(data, uint32(owner.win))
		xproto.ChangeProperty(X, xproto.PropModeReplace, w.win, xproto.AtomWmTransientFor, xproto.AtomWindow, 32, 1, data)
	}
	placePopupWindow(w, options.Position, options.ScreenPosition)
	return w.popupID, nil
}

// ClosePopupWindow queues disposal on the UI thread.
func ClosePopupWindow(id shirei.PopupWindow) {
	if id == 0 || uiThreadID.Load() == 0 {
		return
	}
	closeQueue.Lock()
	closeQueue.ids = append(closeQueue.ids, id)
	closeQueue.Unlock()
}

func disposePopup(w *windowState, callbacks *[]func()) {
	if w.closed {
		return
	}
	w.closed = true
	for _, child := range popupWindows {
		if child.owner == w {
			disposePopup(child, callbacks)
		}
	}
	if focusedWindow == w {
		leave := enterWindow(w)
		imeFocusOut()
		leave()
		focusedWindow = nil
	}
	delete(windowsByID, w.win)
	delete(popupWindows, w.popupID)
	leave := enterWindow(w)
	releaseShm()
	imeClose()
	leave()
	xproto.FreeGC(X, w.gc)
	xproto.DestroyWindow(X, w.win)
	xproto.FreeColormap(X, w.colormap)
	w.unsubscribe()
	if fn := w.onClose; fn != nil {
		owner := w.owner
		*callbacks = append(*callbacks, func() {
			if owner.closed {
				owner = mainWindow
			}
			leave := enterWindow(owner)
			defer leave()
			fn()
			owner.ui.RequestFrame()
		})
	}
	*w = windowState{closed: true}
}

func updatePopupWindows() {
	for {
		closeQueue.Lock()
		ids := closeQueue.ids
		closeQueue.ids = nil
		closeQueue.Unlock()
		var callbacks []func()
		if mainCloseRequested {
			for _, w := range popupWindows {
				disposePopup(w, &callbacks)
			}
		}
		for _, id := range ids {
			if w := popupWindows[id]; w != nil {
				disposePopup(w, &callbacks)
			}
		}
		for _, cb := range callbacks {
			cb()
		}
		closeQueue.Lock()
		more := len(closeQueue.ids) > 0
		closeQueue.Unlock()
		if !more && !(mainCloseRequested && len(popupWindows) > 0) {
			break
		}
	}
	if mainCloseRequested {
		uiThreadID.Store(0)
		releaseShm()
		imeClose()
		X.Close()
		g.ExitWithCleanup(0)
	}
	for _, w := range popupWindows {
		if !w.mapped {
			xproto.MapWindow(X, w.win)
			w.mapped = true
		}
	}
	X.Sync()
}

func dispatchEvent(ev xgb.Event) {
	var id xproto.Window
	switch e := ev.(type) {
	case randr.NotifyEvent, randr.ScreenChangeNotifyEvent:
		refreshPrimaryMonitor()
		return
	case xproto.ExposeEvent:
		id = e.Window
	case xproto.ConfigureNotifyEvent:
		id = e.Window
	case xproto.DestroyNotifyEvent:
		id = e.Window
	case xproto.ClientMessageEvent:
		id = e.Window
	case xproto.MotionNotifyEvent:
		id = e.Event
	case xproto.ButtonPressEvent:
		id = e.Event
	case xproto.ButtonReleaseEvent:
		id = e.Event
	case xproto.KeyPressEvent:
		id = e.Event
	case xproto.KeyReleaseEvent:
		id = e.Event
	case xproto.FocusInEvent:
		id = e.Event
	case xproto.FocusOutEvent:
		id = e.Event
	case xproto.SelectionRequestEvent:
		id = e.Owner
	case xproto.SelectionNotifyEvent:
		id = e.Requestor
	case xproto.SelectionClearEvent:
		id = e.Owner
	}
	w := windowsByID[id]
	if w == nil {
		return
	}
	leave := enterWindow(w)
	defer leave()
	w.dirty = handleEvent(ev) || w.dirty
}

// SetPopupWindowTitle operates on the UI thread.
func SetPopupWindowTitle(id shirei.PopupWindow, title string) {
	if w := popupWindows[id]; w != nil && !w.closed {
		xproto.ChangeProperty(X, xproto.PropModeReplace, w.win, xproto.AtomWmName, xproto.AtomString, 8, uint32(len(title)), []byte(title))
		xproto.ChangeProperty(X, xproto.PropModeReplace, w.win, internAtom("_NET_WM_NAME"), internAtom("UTF8_STRING"), 8, uint32(len(title)), []byte(title))
	}
}

// FocusPopupWindow operates on the UI thread.
func FocusPopupWindow(id shirei.PopupWindow) {
	if w := popupWindows[id]; w != nil && !w.closed {
		xproto.ConfigureWindow(X, w.win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
		xproto.SetInputFocus(X, xproto.InputFocusParent, w.win, xproto.TimeCurrentTime)
	}
}

func FocusMainWindow() {
	if X != nil && mainWindow.win != 0 {
		xproto.ConfigureWindow(X, mainWindow.win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
		xproto.SetInputFocus(X, xproto.InputFocusParent, mainWindow.win, xproto.TimeCurrentTime)
	}
}

func ScreenPointer() (shirei.Vec2, bool) {
	if X != nil {
		p, err := xproto.QueryPointer(X, screen.Root).Reply()
		if err == nil && p.SameScreen {
			return screenLogicalPoint(float32(p.RootX), float32(p.RootY)), true
		}
	}
	return shirei.Vec2{}, false
}

// Follow the visible child at each level through window-manager decoration frames.
func HitTestWindow(p shirei.Vec2, ignore shirei.PopupWindow) (shirei.PopupWindow, shirei.Vec2, bool) {
	if X == nil {
		return 0, shirei.Vec2{}, false
	}
	px, py := rootPixels(p)
	x, y := int16(px), int16(py)
	// In the usual case X already knows the topmost visible child, including
	// shaped windows and reparenting frames. Only enumerate behind an ignored overlay.
	for parent := screen.Root; ; {
		r, err := xproto.TranslateCoordinates(X, screen.Root, parent, x, y).Reply()
		if err != nil {
			return 0, shirei.Vec2{}, false
		}
		if w := windowsByID[parent]; w != nil {
			if ignore != 0 && w.popupID == ignore {
				break
			}
			return x11ContentPoint(w, r.DstX, r.DstY)
		}
		if r.Child == 0 {
			return 0, shirei.Vec2{}, false
		}
		parent = r.Child
	}
	tree, err := xproto.QueryTree(X, screen.Root).Reply()
	if err == nil {
		for i := len(tree.Children) - 1; i >= 0; i-- {
			child := tree.Children[i]
			attr, e := xproto.GetWindowAttributes(X, child).Reply()
			if e != nil || attr.MapState != xproto.MapStateViewable {
				continue
			}
			g, e := xproto.GetGeometry(X, xproto.Drawable(child)).Reply()
			if e != nil || x < g.X || y < g.Y || int(x) >= int(g.X)+int(g.Width) || int(y) >= int(g.Y)+int(g.Height) {
				continue
			}
			for child != 0 {
				r, e := xproto.TranslateCoordinates(X, screen.Root, child, x, y).Reply()
				if e != nil {
					return 0, shirei.Vec2{}, false
				}
				if w := windowsByID[child]; w != nil {
					if ignore != 0 && w.popupID == ignore {
						break
					}
					return x11ContentPoint(w, r.DstX, r.DstY)
				}
				child = r.Child
				if child == 0 {
					return 0, shirei.Vec2{}, false
				}
			}
		}
	}
	return 0, shirei.Vec2{}, false
}
func x11ContentPoint(w *windowState, x, y int16) (shirei.PopupWindow, shirei.Vec2, bool) {
	if x < 0 || y < 0 || int(x) >= w.curW || int(y) >= w.curH {
		return 0, shirei.Vec2{}, false
	}
	return w.popupID, shirei.Vec2Mul(shirei.Vec2{float32(x), float32(y)}, 1/w.windowScale), true
}

func MovePopupWindow(id shirei.PopupWindow, p *shirei.Vec2) {
	if w := popupWindows[id]; w != nil {
		placePopupWindow(w, nil, p)
	}
}
