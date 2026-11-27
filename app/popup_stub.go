//go:build (!darwin || ios || x11darwin) && !windows && (!linux || android)

package app

import (
	"fmt"
	"go.hasen.dev/shirei"
)

func openPopupWindow(PopupWindowOptions, shirei.FrameFn) (PopupWindow, error) {
	return 0, fmt.Errorf("native popup windows are not supported by this backend")
}

func closePopupWindow(PopupWindow) {}

func movePopupWindow(PopupWindow, *shirei.Vec2) {}

// SetPopupWindowTitle operates on the UI thread.
func SetPopupWindowTitle(id PopupWindow, title string) {}

// FocusPopupWindow operates on the UI thread.
func FocusPopupWindow(id PopupWindow) {}
