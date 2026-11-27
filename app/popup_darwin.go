//go:build darwin && !ios && !x11darwin

package app

import (
	"go.hasen.dev/shirei"
	"go.hasen.dev/shirei/cocoabackend"
)

func openPopupWindow(options PopupWindowOptions, root shirei.FrameFn) (PopupWindow, error) {
	return cocoabackend.OpenPopupWindow(options, root)
}

func closePopupWindow(window PopupWindow) { cocoabackend.ClosePopupWindow(window) }

func movePopupWindow(window PopupWindow, position *shirei.Vec2) {
	cocoabackend.MovePopupWindow(window, position)
}

// SetPopupWindowTitle operates on the UI thread.
func SetPopupWindowTitle(id PopupWindow, title string) { cocoabackend.SetPopupWindowTitle(id, title) }

// FocusPopupWindow operates on the UI thread.
func FocusPopupWindow(id PopupWindow) { cocoabackend.FocusPopupWindow(id) }

func ScreenPointer() (shirei.Vec2, bool) { return cocoabackend.ScreenPointer() }

func HitTestWindow(p shirei.Vec2, ignore shirei.PopupWindow) (shirei.PopupWindow, shirei.Vec2, bool) {
	return cocoabackend.HitTestWindow(p, ignore)
}
