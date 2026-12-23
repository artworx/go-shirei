//go:build linux && !android && (amd64 || arm64)

package webview

import (
	"math"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"go.hasen.dev/shirei"
	"go.hasen.dev/shirei/internal/qwerty"
)

// pageInput is what the page was last told, on the UI thread.
type pageInput struct {
	at      [2]float32 // the pointer, in widget pixels
	inside  bool
	button  uint32 // held; zero for none
	keys    []heldKey
	focused bool
	acted   time.Time // the last click or key
	pasting time.Time // when the clipboard was asked for
}

type heldKey struct {
	code   shirei.KeyCode
	keyval uint32
}

// The GdkEvent types and modifiers that are used.
const (
	gdkMotion        = 3
	gdkPress         = 4
	gdkRelease       = 7
	gdkKeyPress      = 8
	gdkKeyRelease    = 9
	gdkLeave         = 11
	gdkFocus         = 12
	gdkScroll        = 31
	gdkScrollSmooth  = 4
	gdkShiftMask     = 1 << 0
	gdkControlMask   = 1 << 2
	gdkAltMask       = 1 << 3
	gdkSuperMask     = 1 << 6
	gdkButtonOneMask = 1 << 8
)

// lineStep is how many widget pixels WebKit scrolls for a delta of 1 in a view
// that is this high or wide.
func lineStep(size int32) float64 {
	return max(1, math.Floor(math.Pow(float64(size), 2./3)))
}

func gdkState(mods shirei.Modifiers, button uint32) (state uint32) {
	for mod, mask := range map[shirei.Modifiers]uint32{
		shirei.ModShift: gdkShiftMask, shirei.ModCtrl: gdkControlMask, shirei.ModAlt: gdkAltMask, shirei.ModSuper: gdkSuperMask,
	} {
		if mods&mod != 0 {
			state |= mask
		}
	}
	if button != 0 {
		state |= gdkButtonOneMask << (button - 1)
	}
	return state
}

func gdkButton(button shirei.MouseButton) uint32 {
	switch button {
	case shirei.MouseSecondary:
		return 3
	case shirei.MouseTertiary:
		return 2
	}
	return 1
}

// windowKey tells the shortcuts that the window sees as well as the page:
// those that do not edit text.
func windowKey(combo shirei.KeyCombo) bool {
	if combo.Mod&(shirei.ModCtrl|shirei.ModAlt|shirei.ModSuper) == 0 {
		return combo.Key >= shirei.KeyF1 && combo.Key <= shirei.KeyF12
	}
	return combo.Key < 128 && !strings.ContainsRune("ACVXYZ", rune(combo.Key))
}

func (n *native) handleInput(host *shirei.Host) {
	shirei.FocusOnClick()
	captured := shirei.CaptureInput(windowKey)
	in, frame, state := &n.input, &host.FrameInput, gdkState(host.Input.Modifiers, n.input.button)
	point := shirei.Vec2Sub(host.Input.MousePoint, shirei.GetResolvedRectOf(shirei.CurrentId()).Origin)
	at := [2]float32{point[0] * host.WindowScale, point[1] * host.WindowScale}
	hovered := shirei.IsHovered()
	switch {
	case hovered || in.button != 0:
		if !in.inside || at != in.at {
			in.at, in.inside = at, true
			n.pointer(gdkMotion, at, 0, state)
		}
	case in.inside:
		in.inside = false
		n.pointer(gdkLeave, at, 0, state)
	}
	n.focus(shirei.HasFocus() && host.WindowFocused)
	if in.button != 0 && frame.Mouse.Has(shirei.MouseRelease) && !frame.Mouse.Has(shirei.MouseClick) {
		n.pointer(gdkRelease, at, in.button, state)
		in.button = 0
	}
	if n.menu != nil {
		n.menu.key(captured.Key)
		return
	}
	if hovered && frame.Mouse.Has(shirei.MouseClick) && in.button == 0 {
		in.button, in.acted = gdkButton(host.Input.MouseButton), time.Now()
		n.pointer(gdkPress, at, in.button, state)
	}
	if in.button != 0 && frame.Mouse.Has(shirei.MouseRelease) {
		n.pointer(gdkRelease, at, in.button, gdkState(host.Input.Modifiers, in.button))
		in.button = 0
	}
	if captured.Scroll != (shirei.Vec2{}) {
		n.wheel(at, shirei.Vec2Mul(captured.Scroll, host.WindowScale), state)
	}
	if shirei.HasFocus() {
		shirei.WantKeyboard()
		box := shirei.GetScreenRect()
		host.CaretPos, host.CaretHeight = box.Origin, box.Size[1] // the page does not say more
		host.CompositionPos = box.Origin
		n.keyboard(captured, host.Input)
	}
	in.keys = slices.DeleteFunc(in.keys, func(key heldKey) bool {
		up := !slices.Contains(host.Input.DownKeys, key.code)
		if up {
			n.key(gdkKeyRelease, key.code, key.keyval, state)
		}
		return up
	})
}

// releaseInput ends whatever the page thinks is held.
func (n *native) releaseInput() {
	in := &n.input
	if in.button != 0 {
		n.pointer(gdkRelease, in.at, in.button, 0)
	}
	for _, key := range in.keys {
		n.key(gdkKeyRelease, key.code, key.keyval, 0)
	}
	if in.inside {
		n.pointer(gdkLeave, in.at, 0, 0)
	}
	n.focus(false)
	*in = pageInput{}
}

func (n *native) focus(on bool) {
	if n.input.focused == on {
		return
	}
	n.input.focused = on
	onGTK(func() {
		n.send(n.window, gdkFocus, func(e unsafe.Pointer) { *(*int16)(unsafe.Add(e, 18)) = int16(toInt(on)) })
	})
}

func (n *native) keyboard(captured shirei.CapturedInput, input shirei.InputStateData) {
	key, mods, typed := captured.Key, input.Modifiers, captured.Text+captured.PrimaryText
	in := &n.input
	if !in.pasting.IsZero() && typed != "" && key == shirei.KeyCodeNone {
		if time.Since(in.pasting) < 2*time.Second {
			n.paste(typed)
			typed = ""
		}
		in.pasting = time.Time{}
	}
	if onWayland && key == shirei.KeyV && mods&^shirei.ModShift == shirei.ModCtrl {
		in.pasting, in.acted = time.Now(), time.Now()
		shirei.RequestPaste()
		return
	}
	state := gdkState(mods, 0)
	runes := []rune(typed)
	keyval := specialKeys[key].keyval
	if key != shirei.KeyCodeNone && keyval == 0 {
		if last := len(runes) - 1; last >= 0 {
			keyval, runes = uint32(runes[last]), runes[:last]
		} else if keyval = uint32(key); mods&shirei.ModShift == 0 && key >= shirei.KeyA && key <= shirei.KeyZ {
			keyval += 'a' - 'A'
		}
	} else if key == shirei.KeySpace && len(runes) > 0 {
		runes = runes[:len(runes)-1]
	}
	for _, r := range runes {
		n.key(gdkKeyPress, 0, uint32(r), state&gdkShiftMask)
		n.key(gdkKeyRelease, 0, uint32(r), state&gdkShiftMask)
	}
	if key == shirei.KeyCodeNone {
		return
	}
	if key != shirei.KeyEscape {
		in.acted = time.Now()
	}
	n.key(gdkKeyPress, key, keyval, state)
	if !slices.Contains(input.DownKeys, key) {
		n.key(gdkKeyRelease, key, keyval, state) // pressed and released since the last frame
	} else if held := (heldKey{key, keyval}); !slices.ContainsFunc(in.keys, func(k heldKey) bool { return k.code == key }) {
		in.keys = append(in.keys, held)
	}
}

// key sends a key. A keyval below 0xff00 is a character.
func (n *native) key(kind int32, code shirei.KeyCode, keyval, state uint32) {
	onGTK(func() {
		if keyval < 0xff00 || keyval > 0xffff {
			keyval = gdkUnicodeKeyval(keyval)
		}
		n.send(n.web, kind, func(e unsafe.Pointer) {
			*(*uint32)(unsafe.Add(e, 24)) = state
			*(*uint32)(unsafe.Add(e, 28)) = keyval
			*(*uint16)(unsafe.Add(e, 48)) = hardwareCode(code)
		})
	})
}

// pointer sends a pointer event at a place in device pixels.
func (n *native) pointer(kind int32, at [2]float32, button, state uint32) {
	onGTK(func() {
		x, y := float64(at[0])/float64(n.scale), float64(at[1])/float64(n.scale)
		n.send(n.web, kind, func(e unsafe.Pointer) {
			place, shift := 24, 48
			if kind == gdkLeave {
				place, shift = 40, 84
				*(*int32)(unsafe.Add(e, 76)) = 3 // GDK_NOTIFY_NONLINEAR
			}
			*(*float64)(unsafe.Add(e, place)) = x
			*(*float64)(unsafe.Add(e, place+8)) = y
			*(*uint32)(unsafe.Add(e, shift)) = state
			if kind != gdkLeave {
				*(*float64)(unsafe.Add(e, 64)) = x // of the root window
				*(*float64)(unsafe.Add(e, 72)) = y
			}
			if button != 0 {
				*(*uint32)(unsafe.Add(e, 52)) = button
			}
		})
	})
}

// wheel scrolls by delta device pixels.
func (n *native) wheel(at [2]float32, delta shirei.Vec2, state uint32) {
	onGTK(func() {
		scale := float64(n.scale)
		n.send(n.web, gdkScroll, func(e unsafe.Pointer) {
			*(*float64)(unsafe.Add(e, 24)) = float64(at[0]) / scale
			*(*float64)(unsafe.Add(e, 32)) = float64(at[1]) / scale
			*(*uint32)(unsafe.Add(e, 40)) = state
			*(*int32)(unsafe.Add(e, 44)) = gdkScrollSmooth
			*(*float64)(unsafe.Add(e, 72)) = float64(delta[0]) / scale / lineStep(n.width)
			*(*float64)(unsafe.Add(e, 80)) = float64(delta[1]) / scale / lineStep(n.height)
		})
	})
}

var began = time.Now()

// send hands an event to a widget. fill writes what follows the common part of
// the GdkEvent, whose layout is part of GTK 3's stable ABI.
func (n *native) send(widget object, kind int32, fill func(unsafe.Pointer)) {
	if pages[n.web] != n {
		return
	}
	window := gtkWindow(widget)
	if window == 0 {
		return // hidden
	}
	event := gdkEventNew(kind)
	e := cPointer(event)
	*(*object)(unsafe.Add(e, 8)) = gObjectRef(window)
	now := uint32(time.Since(began).Milliseconds())
	switch kind {
	case gdkFocus: // has no time
	case gdkLeave:
		*(*uint32)(unsafe.Add(e, 32)) = now
	default:
		*(*uint32)(unsafe.Add(e, 20)) = now
	}
	fill(e)
	if seat := gdkSeat(gdkDisplay()); seat != 0 {
		device := gdkPointer(seat)
		if kind == gdkKeyPress || kind == gdkKeyRelease || kind == gdkFocus {
			device = gdkKeyboard(seat)
		}
		if device != 0 {
			gdkEventDevice(event, device)
		}
	}
	gtkEvent(widget, event)
	gdkEventFree(event)
}

// cPointer makes a pointer to C memory, which Go's collector leaves alone.
func cPointer(at uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&at)) }

func registerInputCallbacks() {
	// Wheel input that the page has no use for comes back to the window.
	onScroll = purego.NewCallback(func(window object, event, _ uintptr) uintptr {
		n := pages[window]
		if n == nil {
			return 0
		}
		e := cPointer(event)
		x := *(*float64)(unsafe.Add(e, 72)) * lineStep(n.width) * float64(n.scale)
		y := *(*float64)(unsafe.Add(e, 80)) * lineStep(n.height) * float64(n.scale)
		n.post(func() {
			scale := float64(n.ui.Host.WindowScale)
			if zoom := float64(n.ui.Host.ViewZoom); zoom > 0 {
				scale *= zoom
			}
			shirei.PassScroll(shirei.Vec2{float32(x / scale), float32(y / scale)})
		})
		return 1
	})
	onMenu = purego.NewCallback(func(web, menu object, _, box, _ uintptr) uintptr {
		n := pages[web]
		if n == nil {
			return 0
		}
		m := &optionMenu{n: n, menu: gObjectRef(menu), at: -1}
		m.box = *(*[4]int32)(cPointer(box))
		for i := range m.box {
			m.box[i] *= n.scale
		}
		for i := range wkMenuCount(menu) {
			item := wkMenuItem(menu, i)
			o := option{label: wkItemLabel(item), title: wkItemIs["is_group_label"](item), child: wkItemIs["is_group_child"](item), enabled: wkItemIs["is_enabled"](item)}
			if wkItemIs["is_selected"](item) {
				m.at = int(i)
			}
			m.options = append(m.options, o)
		}
		connect(menu, "close", onMenuClose, web)
		n.post(func() { n.menu = m })
		return 1
	})
	onMenuClose = purego.NewCallback(func(menu, web object) uintptr {
		if n := pages[web]; n != nil {
			n.post(func() {
				if n.menu != nil && n.menu.menu == menu {
					n.menu = nil
				}
			})
		}
		gObjectUnref(menu)
		return 0
	})
}

// specialKeys are the keys without a character of their own, and the space.
var specialKeys = map[shirei.KeyCode]struct {
	keyval uint32 // X11 keysym
	code   uint16 // evdev
}{
	shirei.KeySpace: {' ', 57}, shirei.KeyEnter: {0xff0d, 28}, shirei.KeyEscape: {0xff1b, 1}, shirei.KeyTab: {0xff09, 15},
	shirei.KeyDeleteBackward: {0xff08, 14}, shirei.KeyDeleteForward: {0xffff, 111}, shirei.KeyInsert: {0xff63, 110},
	shirei.KeyLeft: {0xff51, 105}, shirei.KeyUp: {0xff52, 103}, shirei.KeyRight: {0xff53, 106}, shirei.KeyDown: {0xff54, 108},
	shirei.KeyHome: {0xff50, 102}, shirei.KeyEnd: {0xff57, 107}, shirei.KeyPageUp: {0xff55, 104}, shirei.KeyPageDown: {0xff56, 109},
	shirei.KeyF1: {0xffbe, 59}, shirei.KeyF2: {0xffbf, 60}, shirei.KeyF3: {0xffc0, 61}, shirei.KeyF4: {0xffc1, 62},
	shirei.KeyF5: {0xffc2, 63}, shirei.KeyF6: {0xffc3, 64}, shirei.KeyF7: {0xffc4, 65}, shirei.KeyF8: {0xffc5, 66},
	shirei.KeyF9: {0xffc6, 67}, shirei.KeyF10: {0xffc7, 68}, shirei.KeyF11: {0xffc8, 87}, shirei.KeyF12: {0xffc9, 88},
}

// hardwareCode is the X11 keycode, which gives the page KeyboardEvent.code.
func hardwareCode(key shirei.KeyCode) uint16 {
	if key == shirei.KeyCodeNone {
		return 0
	}
	if special, ok := specialKeys[key]; ok {
		return special.code + 8
	}
	for code := range uint16(math.MaxUint8) {
		if qwerty.FromScan(code) == key {
			return code + 8
		}
	}
	return 0
}
