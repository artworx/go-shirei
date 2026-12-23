//go:build darwin

package main

import (
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// capture writes the app's key window, as the screen shows it, to a PNG.
func capture(path string) string {
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return err.Error()
	}
	io, err := purego.Dlopen("/System/Library/Frameworks/ImageIO.framework/ImageIO", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return err.Error()
	}
	type rect struct{ x, y, w, h float64 }
	var windowImage func(r rect, option uint32, window uint32, imageOption uint32) uintptr
	purego.RegisterLibFunc(&windowImage, cg, "CGWindowListCreateImage")
	var dest func(url uintptr, kind uintptr, count uintptr, options uintptr) uintptr
	purego.RegisterLibFunc(&dest, io, "CGImageDestinationCreateWithURL")
	var add func(d, image, props uintptr)
	purego.RegisterLibFunc(&add, io, "CGImageDestinationAddImage")
	var finish func(d uintptr) bool
	purego.RegisterLibFunc(&finish, io, "CGImageDestinationFinalize")

	app := objc.ID(objc.GetClass("NSApplication")).Send(objc.RegisterName("sharedApplication"))
	windows := app.Send(objc.RegisterName("windows"))
	if objc.Send[uint](windows, objc.RegisterName("count")) == 0 {
		return "no window"
	}
	win := windows.Send(objc.RegisterName("objectAtIndex:"), uint(0))
	number := objc.Send[int](win, objc.RegisterName("windowNumber"))
	// kCGWindowListOptionIncludingWindow, kCGWindowImageBoundsIgnoreFraming
	image := windowImage(rect{}, 1<<3, uint32(number), 1<<0)
	if image == 0 {
		return "no image"
	}
	nsPath := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), path)
	url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), nsPath)
	kind := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "public.png")
	d := dest(uintptr(url), uintptr(kind), 1, 0)
	if d == 0 {
		return "no destination"
	}
	add(d, image, 0)
	if !finish(d) {
		return "not written"
	}
	return "wrote " + path
}
