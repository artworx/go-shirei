//go:build linux && !android && (amd64 || arm64)

package webview

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// GTK and WebKitGTK run on a thread of their own, which goes through GLib's
// main loop. Everything below that takes or returns a GObject runs there; use
// onGTK to reach it. The UI thread never waits for it after start.

type object = uintptr // a GObject or another C pointer

var (
	gtkOnce sync.Once
	gtkErr  error

	onWayland bool // the display that GDK opened

	queueMu sync.Mutex
	queue   []func()
	drainFn uintptr
)

var (
	setenv           func(name, value string, overwrite int32) int32
	gFree            func(uintptr)
	gObjectRef       func(object) object
	gObjectUnref     func(object)
	gObjectSetInt    func(o object, name string, value int32, end uintptr)
	gSignalConnect   func(o object, signal string, fn, data, destroy uintptr, flags int32) uint64
	gIdleAdd         func(priority int32, fn, data, destroy uintptr) uint32
	gMainLoopNew     func(context uintptr, running bool) uintptr
	gMainLoopRun     func(uintptr)
	gTypeName        func(object) string
	gBytesStream     func(bytes uintptr) object
	gBytesNew        func(data unsafe.Pointer, size uintptr) uintptr
	gBytesUnref      func(uintptr)
	gtkInit          func(argc, argv uintptr) bool
	gtkNoLocale      func()
	gtkSettings      func() object
	gtkOffscreen     func() object
	gtkAdd           func(container, child object)
	gtkSizeRequest   func(widget object, w, h int32)
	gtkShowAll       func(object)
	gtkHide          func(object)
	gtkDestroy       func(object)
	gtkDraw          func(widget object, cairo uintptr)
	gtkPaintable     func(widget object, on bool)
	gtkWindow        func(widget object) object
	gtkScale         func(widget object) int32
	gtkEvent         func(widget object, event uintptr) bool
	gtkCheckResize   func(container object)
	gdkDisplay       func() object
	gdkSeat          func(object) object
	gdkPointer       func(object) object
	gdkKeyboard      func(object) object
	gdkEventNew      func(kind int32) uintptr
	gdkEventFree     func(uintptr)
	gdkEventDevice   func(event uintptr, device object)
	gdkUnicodeKeyval func(r uint32) uint32
	cairoSurface     func(data unsafe.Pointer, format, w, h, stride int32) uintptr
	cairoFlush       func(uintptr)
	cairoFreeSurface func(uintptr)
	cairoCreate      func(surface uintptr) uintptr
	cairoFree        func(uintptr)
	cairoScale       func(cairo uintptr, x, y float64)
	jscContext       func() object
	jscEvaluate      func(context object, code string, size int) object
	jscIsString      func(object) bool
	jscToString      func(object) uintptr
	soupHeaders      func(kind int32) uintptr
	soupAppend       func(headers uintptr, name, value string)

	wkContext        func() object
	wkSandbox        func(context object, on bool)
	wkScheme         func(context object, scheme string, fn, data, destroy uintptr)
	wkSecurity       func(context object) object
	wkSecure         func(manager object, scheme string)
	wkRequestURI     func(object) string
	wkRequestView    func(object) object
	wkResponse       func(stream object, size int64) object
	wkResponseStatus func(response object, status uint32, reason string)
	wkResponseType   func(response object, mime string)
	wkResponseHeader func(response object, headers uintptr)
	wkFinish         func(request, response object)
	wkContentNew     func() object
	wkContentHandler func(manager object, name string) bool
	wkScript         func(source string, frames, when int32, allow, block uintptr) uintptr
	wkScriptUnref    func(uintptr)
	wkAddScript      func(manager object, script uintptr)
	wkResultValue    func(uintptr) object
	wkViewType       func() uintptr
	wkSettings       func(view object) object
	wkSetBool        = map[string]func(settings object, on bool){}
	wkInputMethod    func(view, context object)
	wkLoad           func(view object, url string)
	wkReload         func(view object)
	wkURI            func(view object) string
	wkZoom           func(view object, zoom float64)
	wkBackground     func(view object, rgba *[4]float64)
	wkEval           func(view object, script string, size int, world, source, cancel, fn, data uintptr)
	wkNavAction      func(decision object) uintptr
	wkNavRequest     func(action uintptr) object
	wkNavType        func(action uintptr) int32
	wkURIRequestURI  func(object) string
	wkUse            func(decision object)
	wkIgnore         func(decision object)
	wkDeny           func(permission object)
	wkCancelDownload func(object)
	wkMenuCount      func(menu object) uint32
	wkMenuItem       func(menu object, at uint32) uintptr
	wkMenuActivate   func(menu object, at uint32)
	wkMenuClose      func(menu object)
	wkItemLabel      func(uintptr) string
	wkItemIs         = map[string]func(uintptr) bool{}

	gObjectNew uintptr // variadic
)

// viewSettings are the settings that every view gets.
var viewSettings = map[string]bool{
	"webkit_settings_set_enable_fullscreen":                         false,
	"webkit_settings_set_javascript_can_open_windows_automatically": false,
	"webkit_settings_set_enable_smooth_scrolling":                   false, // as the rest of the window
	"webkit_settings_set_enable_back_forward_navigation_gestures":   false,
}

const developerExtras = "webkit_settings_set_enable_developer_extras"

// Supported reports whether New can make a view here.
func Supported() bool { return startGTK() == nil }

func startGTK() error {
	gtkOnce.Do(func() {
		if gtkErr = bindGTK(); gtkErr != nil {
			return
		}
		started := make(chan error)
		go runGTK(started)
		gtkErr = <-started
	})
	return gtkErr
}

func bindGTK() (err error) {
	open := func(name string) uintptr {
		if err != nil {
			return 0
		}
		lib, failed := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if failed != nil {
			err = fmt.Errorf("%w: %w", ErrUnsupported, failed)
		}
		return lib
	}
	webkit := open("libwebkit2gtk-4.1.so.0")
	jsc := open("libjavascriptcoregtk-4.1.so.0")
	gtk := open("libgtk-3.so.0") // and with it GDK, GLib, cairo and libc
	soup := open("libsoup-3.0.so.0")
	if err != nil {
		return err
	}
	bind := func(lib uintptr, fn any, name string) {
		if err != nil {
			return
		}
		at, failed := purego.Dlsym(lib, name)
		if failed != nil {
			err = fmt.Errorf("%w: %w", ErrUnsupported, failed) // too old
			return
		}
		if p, ok := fn.(*uintptr); ok {
			*p = at
			return
		}
		purego.RegisterFunc(fn, at)
	}
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{gtk, &setenv, "setenv"},
		{gtk, &gFree, "g_free"},
		{gtk, &gObjectNew, "g_object_new"},
		{gtk, &gObjectRef, "g_object_ref"},
		{gtk, &gObjectUnref, "g_object_unref"},
		{gtk, &gObjectSetInt, "g_object_set"},
		{gtk, &gSignalConnect, "g_signal_connect_data"},
		{gtk, &gIdleAdd, "g_idle_add_full"},
		{gtk, &gMainLoopNew, "g_main_loop_new"},
		{gtk, &gMainLoopRun, "g_main_loop_run"},
		{gtk, &gTypeName, "g_type_name_from_instance"},
		{gtk, &gBytesNew, "g_bytes_new"},
		{gtk, &gBytesUnref, "g_bytes_unref"},
		{gtk, &gBytesStream, "g_memory_input_stream_new_from_bytes"},
		{gtk, &gtkInit, "gtk_init_check"},
		{gtk, &gtkNoLocale, "gtk_disable_setlocale"},
		{gtk, &gtkSettings, "gtk_settings_get_default"},
		{gtk, &gtkOffscreen, "gtk_offscreen_window_new"},
		{gtk, &gtkAdd, "gtk_container_add"},
		{gtk, &gtkSizeRequest, "gtk_widget_set_size_request"},
		{gtk, &gtkShowAll, "gtk_widget_show_all"},
		{gtk, &gtkHide, "gtk_widget_hide"},
		{gtk, &gtkDestroy, "gtk_widget_destroy"},
		{gtk, &gtkDraw, "gtk_widget_draw"},
		{gtk, &gtkPaintable, "gtk_widget_set_app_paintable"},
		{gtk, &gtkWindow, "gtk_widget_get_window"},
		{gtk, &gtkScale, "gtk_widget_get_scale_factor"},
		{gtk, &gtkEvent, "gtk_widget_event"},
		{gtk, &gtkCheckResize, "gtk_container_check_resize"},
		{gtk, &gdkDisplay, "gdk_display_get_default"},
		{gtk, &gdkSeat, "gdk_display_get_default_seat"},
		{gtk, &gdkPointer, "gdk_seat_get_pointer"},
		{gtk, &gdkKeyboard, "gdk_seat_get_keyboard"},
		{gtk, &gdkEventNew, "gdk_event_new"},
		{gtk, &gdkEventFree, "gdk_event_free"},
		{gtk, &gdkEventDevice, "gdk_event_set_device"},
		{gtk, &gdkUnicodeKeyval, "gdk_unicode_to_keyval"},
		{gtk, &cairoSurface, "cairo_image_surface_create_for_data"},
		{gtk, &cairoFlush, "cairo_surface_flush"},
		{gtk, &cairoFreeSurface, "cairo_surface_destroy"},
		{gtk, &cairoCreate, "cairo_create"},
		{gtk, &cairoFree, "cairo_destroy"},
		{gtk, &cairoScale, "cairo_scale"},
		{jsc, &jscContext, "jsc_context_new"},
		{jsc, &jscEvaluate, "jsc_context_evaluate"},
		{jsc, &jscIsString, "jsc_value_is_string"},
		{jsc, &jscToString, "jsc_value_to_string"},
		{soup, &soupHeaders, "soup_message_headers_new"},
		{soup, &soupAppend, "soup_message_headers_append"},
		{webkit, &wkContext, "webkit_web_context_new_ephemeral"},
		{webkit, &wkSandbox, "webkit_web_context_set_sandbox_enabled"},
		{webkit, &wkScheme, "webkit_web_context_register_uri_scheme"},
		{webkit, &wkSecurity, "webkit_web_context_get_security_manager"},
		{webkit, &wkSecure, "webkit_security_manager_register_uri_scheme_as_secure"},
		{webkit, &wkRequestURI, "webkit_uri_scheme_request_get_uri"},
		{webkit, &wkRequestView, "webkit_uri_scheme_request_get_web_view"},
		{webkit, &wkResponse, "webkit_uri_scheme_response_new"},
		{webkit, &wkResponseStatus, "webkit_uri_scheme_response_set_status"},
		{webkit, &wkResponseType, "webkit_uri_scheme_response_set_content_type"},
		{webkit, &wkResponseHeader, "webkit_uri_scheme_response_set_http_headers"},
		{webkit, &wkFinish, "webkit_uri_scheme_request_finish_with_response"},
		{webkit, &wkContentNew, "webkit_user_content_manager_new"},
		{webkit, &wkContentHandler, "webkit_user_content_manager_register_script_message_handler"},
		{webkit, &wkScript, "webkit_user_script_new"},
		{webkit, &wkScriptUnref, "webkit_user_script_unref"},
		{webkit, &wkAddScript, "webkit_user_content_manager_add_script"},
		{webkit, &wkResultValue, "webkit_javascript_result_get_js_value"},
		{webkit, &wkViewType, "webkit_web_view_get_type"},
		{webkit, &wkSettings, "webkit_web_view_get_settings"},
		{webkit, &wkInputMethod, "webkit_web_view_set_input_method_context"},
		{webkit, &wkLoad, "webkit_web_view_load_uri"},
		{webkit, &wkReload, "webkit_web_view_reload"},
		{webkit, &wkURI, "webkit_web_view_get_uri"},
		{webkit, &wkZoom, "webkit_web_view_set_zoom_level"},
		{webkit, &wkBackground, "webkit_web_view_set_background_color"},
		{webkit, &wkEval, "webkit_web_view_evaluate_javascript"},
		{webkit, &wkNavAction, "webkit_navigation_policy_decision_get_navigation_action"},
		{webkit, &wkNavRequest, "webkit_navigation_action_get_request"},
		{webkit, &wkNavType, "webkit_navigation_action_get_navigation_type"},
		{webkit, &wkURIRequestURI, "webkit_uri_request_get_uri"},
		{webkit, &wkUse, "webkit_policy_decision_use"},
		{webkit, &wkIgnore, "webkit_policy_decision_ignore"},
		{webkit, &wkDeny, "webkit_permission_request_deny"},
		{webkit, &wkCancelDownload, "webkit_download_cancel"},
		{webkit, &wkMenuCount, "webkit_option_menu_get_n_items"},
		{webkit, &wkMenuItem, "webkit_option_menu_get_item"},
		{webkit, &wkMenuActivate, "webkit_option_menu_activate_item"},
		{webkit, &wkMenuClose, "webkit_option_menu_close"},
		{webkit, &wkItemLabel, "webkit_option_menu_item_get_label"},
	} {
		bind(f.lib, f.fn, f.name)
	}
	for _, name := range []string{"is_group_label", "is_group_child", "is_enabled", "is_selected"} {
		var fn func(uintptr) bool
		bind(webkit, &fn, "webkit_option_menu_item_"+name)
		wkItemIs[name] = fn
	}
	settings := []string{developerExtras}
	for name := range viewSettings {
		settings = append(settings, name)
	}
	for _, name := range settings {
		var fn func(object, bool)
		bind(webkit, &fn, name)
		wkSetBool[name] = fn
	}
	return err
}

func runGTK(started chan<- error) {
	runtime.LockOSThread()
	// Frames come as memory that can be read, not as a buffer of the GPU. GTK
	// must not change the locale of the process.
	setenv("WEBKIT_DMABUF_RENDERER_FORCE_SHM", "1", 0)
	gtkNoLocale()
	if !gtkInit(0, 0) {
		started <- errors.New("webview: GTK found no display")
		return
	}
	onWayland = gTypeName(gdkDisplay()) == "GdkWaylandDisplay"
	if !onWayland {
		surviveXErrors()
	}
	// JavaScriptCore takes over some signals when it starts. WebKit has to come
	// first, or it does not use the main loop.
	gObjectUnref(wkContext())
	context := jscContext()
	gObjectUnref(jscEvaluate(context, "1", -1))
	gObjectUnref(context)
	keepSignalStacks()
	registerCallbacks()
	drainFn = purego.NewCallback(func(uintptr) uintptr {
		queueMu.Lock()
		work := queue
		queue = nil
		queueMu.Unlock()
		for _, fn := range work {
			fn()
		}
		return 0
	})
	loop := gMainLoopNew(0, false)
	started <- nil
	gMainLoopRun(loop)
}

// surviveXErrors replaces GDK's handler, which ends the process. GDK asks the X
// server about windows that exist only off screen, and that fails.
func surviveXErrors() {
	xlib, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	var setHandler func(uintptr) uintptr
	purego.RegisterLibFunc(&setHandler, xlib, "XSetErrorHandler")
	setHandler(purego.NewCallback(func(display, event uintptr) uintptr { return 0 }))
}

// onGTK runs fn on the GTK thread, in order.
func onGTK(fn func()) {
	queueMu.Lock()
	queue = append(queue, fn)
	first := len(queue) == 1
	queueMu.Unlock()
	if first {
		gIdleAdd(0, drainFn, 0, 0) // G_PRIORITY_DEFAULT: before drawing
	}
}

// keepSignalStacks makes signal handlers that C code installed run on the
// signal stack. Go needs that, because a goroutine's own stack is small.
func keepSignalStacks() {
	const onStack = 0x08000000 // SA_ONSTACK
	type action struct {
		handler, flags, restorer uintptr
		mask                     uint64
	}
	for signal := uintptr(1); signal <= 64; signal++ {
		var a action
		at := uintptr(unsafe.Pointer(&a))
		if _, _, failed := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, signal, 0, at, 8, 0, 0); failed != 0 {
			continue
		}
		if a.handler > 1 && a.flags&onStack == 0 {
			a.flags |= onStack
			syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, signal, at, 0, 8, 0, 0)
		}
		runtime.KeepAlive(&a)
	}
}

// canSandbox reports whether bubblewrap may make a sandbox for page processes
// here. WebKit ends the whole app when it is told to use one and cannot.
var canSandbox = sync.OnceValue(func() bool {
	if os.Getenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS") == "1" {
		return false
	}
	if _, err := os.Stat("/usr/bin/xdg-dbus-proxy"); err != nil {
		return false
	}
	try := exec.Command("/usr/bin/bwrap", "--ro-bind", "/", "/", "--unshare-all", "--proc", "/proc", "--dev", "/dev", "/bin/true")
	try.WaitDelay = time.Second
	if try.Start() != nil {
		return false
	}
	timer := time.AfterFunc(3*time.Second, func() { _ = try.Process.Kill() })
	defer timer.Stop()
	return try.Wait() == nil
})

// newWebView calls g_object_new, which is variadic.
func newWebView(context, content object) object {
	first, second := []byte("web-context\x00"), []byte("user-content-manager\x00")
	view, _, _ := purego.SyscallN(gObjectNew, wkViewType(),
		uintptr(unsafe.Pointer(&first[0])), context, uintptr(unsafe.Pointer(&second[0])), content, 0)
	runtime.KeepAlive(first)
	runtime.KeepAlive(second)
	return view
}

func text(p uintptr) string {
	if p == 0 {
		return ""
	}
	size := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), size)) != 0 {
		size++
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(p)), size))
}
