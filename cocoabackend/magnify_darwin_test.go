//go:build darwin && !ios

package cocoabackend

import (
	"runtime"
	"testing"

	"github.com/ebitengine/purego/objc"
	"go.hasen.dev/shirei"
)

func TestPinchReachesOneFrame(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ensureAppkit(); err != nil {
		t.Fatal(err)
	}
	if !objc.Send[bool](objc.ID(viewClass), sel("instancesRespondToSelector:"), sel("magnifyWithEvent:")) {
		t.Fatal("the view does not take pinches")
	}
	shirei.ResetInputSession()
	t.Cleanup(shirei.ResetInputSession)
	onMagnify(.25)
	onMagnify(.25)
	var got float32
	runInputFrame(func() { got = shirei.GetFrameInput().Magnify })
	if got != .5 {
		t.Fatalf("magnify = %v", got)
	}
	runInputFrame(func() { got = shirei.GetFrameInput().Magnify })
	if got != 0 {
		t.Fatalf("magnify leaked into the next frame: %v", got)
	}
}
