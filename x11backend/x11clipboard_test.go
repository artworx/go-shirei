//go:build linux || (darwin && x11darwin)

package x11backend

import (
	"os"
	"testing"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

func TestSelectionClearIsolation(t *testing.T) {
	previous, clip, primary, stamp := atomClipboard, clipboardText, primaryText, lastEventTime
	defer func() { atomClipboard, clipboardText, primaryText, lastEventTime = previous, clip, primary, stamp }()
	atomClipboard = 123
	for _, selection := range []xproto.Atom{atomClipboard, xproto.AtomPrimary, 777} {
		clipboardText, primaryText = "explicit", "highlight"
		handleEvent(xproto.SelectionClearEvent{Selection: selection})
		if (clipboardText == "") != (selection == atomClipboard) || (primaryText == "") != (selection == xproto.AtomPrimary) {
			t.Fatalf("clear %d: clipboard %q, primary %q", selection, clipboardText, primaryText)
		}
	}
}

// Use a disposable X server because this exercises actual selection ownership.
func TestSelectionRoundTrip(t *testing.T) {
	display := os.Getenv("SHIREI_TEST_X_DISPLAY")
	if display == "" {
		t.Skip("set SHIREI_TEST_X_DISPLAY to a disposable X server")
	}
	conn, err := xgb.NewConnDisplay(display)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	previous, window, stamp := X, mainWindow, lastEventTime
	previousCurrent := currentWindow
	mainWindow = new(windowState)
	currentWindow = mainWindow
	clipboard, utf8, targets, incr, prop, primaryProp := atomClipboard, atomUTF8, atomTargets, atomIncr, atomPasteProp, atomPrimaryProp
	clip, primary := clipboardText, primaryText
	defer func() {
		X, mainWindow, lastEventTime = previous, window, stamp
		currentWindow = previousCurrent
		atomClipboard, atomUTF8, atomTargets, atomIncr, atomPasteProp, atomPrimaryProp = clipboard, utf8, targets, incr, prop, primaryProp
		clipboardText, primaryText = clip, primary
	}()
	X = conn
	screen := xproto.Setup(X).DefaultScreen(X)
	mainWindow.win, err = xproto.NewWindowId(X)
	if err != nil {
		t.Fatal(err)
	}
	if err := xproto.CreateWindowChecked(X, screen.RootDepth, mainWindow.win, screen.Root, 0, 0, 1, 1, 0, xproto.WindowClassInputOutput, screen.RootVisual, 0, nil).Check(); err != nil {
		t.Fatal(err)
	}
	lastEventTime = xproto.TimeCurrentTime
	initClipboard()
	setClipboard("explicit")
	setPrimarySelection("highlight")
	requestPaste()
	requestPrimaryPaste()
	// Each conversion generates a SelectionRequest followed by a SelectionNotify.
	for range 4 {
		event, err := X.WaitForEvent()
		if err != nil {
			t.Fatal(err)
		}
		switch event.(type) {
		case xproto.SelectionRequestEvent, xproto.SelectionNotifyEvent:
			handleEvent(event)
		default:
			t.Fatalf("unexpected event %T", event)
		}
	}
	if currentWindow.pendingPaste != "explicit" || currentWindow.pendingPrimary != "highlight" {
		t.Fatalf("CLIPBOARD=%q PRIMARY=%q", currentWindow.pendingPaste, currentWindow.pendingPrimary)
	}
}
