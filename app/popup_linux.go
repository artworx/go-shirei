//go:build linux && !android

package app

import (
	"go.hasen.dev/shirei"
	"go.hasen.dev/shirei/waylandbackend"
	"go.hasen.dev/shirei/x11backend"
)

func openPopupWindow(options PopupWindowOptions, root shirei.FrameFn) (PopupWindow, error) {
	if !useWayland {
		return x11backend.OpenPopupWindow(options, root)
	}
	return waylandbackend.OpenPopupWindow(options, root)
}

func closePopupWindow(window PopupWindow) {
	if useWayland {
		waylandbackend.ClosePopupWindow(window)
	} else {
		x11backend.ClosePopupWindow(window)
	}
}

func movePopupWindow(id PopupWindow, position *shirei.Vec2) {
	if useWayland {
		waylandbackend.MovePopupWindow(id, position)
	} else {
		x11backend.MovePopupWindow(id, position)
	}
}

// SetPopupWindowTitle operates on the UI thread.
func SetPopupWindowTitle(id PopupWindow, title string) {
	if useWayland {
		waylandbackend.SetPopupWindowTitle(id, title)
	} else {
		x11backend.SetPopupWindowTitle(id, title)
	}
}

// FocusPopupWindow operates on the UI thread.
func FocusPopupWindow(id PopupWindow) {
	if useWayland {
		waylandbackend.FocusPopupWindow(id)
	} else {
		x11backend.FocusPopupWindow(id)
	}
}

func ScreenPointer() (shirei.Vec2, bool) {
	if useWayland {
		return waylandbackend.ScreenPointer()
	}
	return x11backend.ScreenPointer()
}

func HitTestWindow(p shirei.Vec2, ignore shirei.PopupWindow) (shirei.PopupWindow, shirei.Vec2, bool) {
	if useWayland {
		return waylandbackend.HitTestWindow(p, ignore)
	}
	return x11backend.HitTestWindow(p, ignore)
}
