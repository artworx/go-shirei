//go:build linux && !android && (amd64 || arm64)

package webview

import (
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"go.hasen.dev/shirei"
)

// These tests need libwebkit2gtk-4.1 and a display, which may be Xvfb or a
// headless compositor. They open no window. SHIREI_WEBVIEW_SHOTS names a
// folder for pictures of the pages.

const testPage = `<!doctype html><meta charset="utf-8"><style>
body{margin:0;font:16px sans-serif;background:#def;height:900px} body>*{position:absolute;left:10px}
</style>
<button id="press" style="top:10px;width:100px;height:30px">Press</button>
<input id="text" style="top:50px;width:200px;height:20px">
<select id="pick" style="top:90px;width:120px;height:30px"><option>One<option>Two<option disabled>Three<option>Four</select>
<a id="link" href="https://example.com/a" style="top:130px;width:100px;height:20px;display:block">Link 😀</a>
<div id="inner" style="top:160px;width:100px;height:60px;overflow:auto"><div style="height:200px">inner</div></div>
<iframe src="test://frame/" style="top:230px;width:200px;height:30px;border:0"></iframe>
<canvas id="gl" width="40" height="40" style="left:150px;top:160px"></canvas>
<script>
const say = (t) => webkit.messageHandlers.shirei.postMessage(t);
const $ = (id) => document.getElementById(id);
$("press").onclick = (e) => say("click " + e.isTrusted + " " + e.detail + " " + navigator.userActivation.isActive);
$("text").onkeydown = (e) => say("down " + e.key + " " + e.code + (e.ctrlKey ? " ctrl" : "") + (e.repeat ? " repeat" : ""));
$("text").onkeyup = (e) => say("up " + e.key);
$("text").oninput = () => say("text " + $("text").value);
$("text").onpaste = (e) => say("paste " + e.clipboardData.getData("text/plain"));
$("pick").onchange = () => say("pick " + $("pick").value);
document.addEventListener("scroll", () => say("scroll " + scrollY));
$("inner").addEventListener("scroll", () => say("inner " + $("inner").scrollTop));
document.addEventListener("visibilitychange", () => say("page " + document.visibilityState));
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", (e) => say("dark " + e.matches));
addEventListener("resize", () => say("size " + innerWidth + "x" + innerHeight));
const gl = $("gl").getContext("webgl");
if (gl) { gl.clearColor(0, .5, 0, 1); gl.clear(gl.COLOR_BUFFER_BIT); }
say("hello " + isSecureContext + " webgl " + !!gl);
</script>`

const testFrame = `<body style="margin:0"><input id="text" oninput="webkit.messageHandlers.shirei.postMessage('text ' + this.value)" style="width:150px;height:20px"><script>
webkit.messageHandlers.shirei.postMessage("from the frame, parent " + (() => { try { return !!parent.document } catch { return "closed" } })());
</script>`

type harness struct {
	*testing.T
	view       *View
	said       []string // "main: " or "frame: " and the text
	navs       []Navigation
	crashed    bool
	size       shirei.Vec2
	placed     bool
	outer      float32
	windowKeys []shirei.KeyCode
	copied     string
}

func openPage(t *testing.T, scale, zoom float32) *harness {
	if err := startGTK(); err != nil {
		t.Skip(err)
	}
	h := &harness{T: t, size: shirei.Vec2{300, 300}, placed: true}
	var err error
	shirei.WithFrameLock(func() {
		shirei.ResetInputSession()
		host := shirei.GetHost()
		host.WindowSize, host.WindowScale, host.ViewZoom = shirei.Vec2{400, 400}, scale, zoom
		h.view, err = New(Options{
			Scheme: "test",
			Serve: func(r Request, respond func(Response)) {
				page := testPage
				if r.URL == "test://frame/" {
					page = testFrame
				} else if !r.MainFrame {
					respond(Response{Status: 404})
					return
				}
				respond(Response{Header: http.Header{"Content-Type": {"text/html"}, "Content-Security-Policy": {"default-src 'unsafe-inline' test:"}}, Body: []byte(page)})
			},
			StartScript: `window.started = "yes"`,
			OnMessage: func(text string, main bool) {
				from := "frame: "
				if main {
					from = "main: "
				}
				h.said = append(h.said, from+text)
			},
			OnNavigate: func(nav Navigation) { h.navs = append(h.navs, nav) },
			OnCrash:    func() { h.crashed = true },
		})
		if err == nil {
			h.view.SetZoom(zoom)
			h.view.Load("test://page/")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shirei.WithFrameLock(h.view.Close); h.frame() })
	h.hears("main: hello true webgl true")
	h.hears("frame: from the frame, parent closed")
	want := int(300*scale*zoom + .5)
	h.until("a picture of the size", func() bool {
		return h.view.native.front != nil && h.view.native.front.image.Rect.Dx() == want
	})
	time.Sleep(100 * time.Millisecond) // also the frame's
	return h
}

func (h *harness) frame() {
	out := shirei.RunFrameFn(func() {
		if key := shirei.GetFrameInput().Key; key != 0 {
			h.windowKeys = append(h.windowKeys, key)
		}
		shirei.ContainerWithKey(h, shirei.Attrs(shirei.FixSize(400, 400), shirei.Clip, shirei.NoAnimate), func() {
			shirei.ScrollOnInput()
			h.outer = shirei.GetScrollOffset()[1]
			if h.placed {
				shirei.Container(shirei.Attrs(shirei.FixSizeVec(h.size)), h.view.Place)
			}
			shirei.Element(shirei.Attrs(shirei.FixSize(10, 1000)))
		})
	})
	if out.Copy != "" {
		h.copied = out.Copy
	}
	time.Sleep(4 * time.Millisecond)
}

func (h *harness) until(what string, done func() bool) {
	h.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
		h.frame()
		if done() {
			return
		}
	}
	h.shot("failed")
	h.Fatalf("waited for %s; page said %q, navigations %+v", what, h.said, h.navs)
}

func (h *harness) hears(text string) {
	h.Helper()
	h.until(text, func() bool {
		at := slices.Index(h.said, text)
		if at >= 0 {
			h.said = h.said[at+1:]
		}
		return at >= 0
	})
}

// input applies one frame of input at a place of the page.
func (h *harness) input(x, y float32, change func(*shirei.InputStateData, *shirei.FrameInputData)) {
	shirei.WithFrameLock(func() {
		in, frame, zoom := shirei.GetInputState(), shirei.GetFrameInput(), shirei.GetHost().ViewZoom
		in.MousePoint = shirei.Vec2{x * zoom, (y - h.outer) * zoom}
		if change != nil {
			change(in, frame)
		}
	})
	h.frame()
}

func (h *harness) click(x, y float32) {
	h.input(x, y, func(in *shirei.InputStateData, frame *shirei.FrameInputData) {
		in.MouseButton, frame.Mouse = shirei.MousePrimary, shirei.MouseClick
	})
	h.input(x, y, func(_ *shirei.InputStateData, frame *shirei.FrameInputData) { frame.Mouse = shirei.MouseRelease })
	time.Sleep(150 * time.Millisecond) // WebKit handles keys apart from clicks, so one may overtake
}

func (h *harness) wheel(x, y, by float32) {
	h.input(x, y, func(_ *shirei.InputStateData, frame *shirei.FrameInputData) {
		frame.Scroll[1] = by * shirei.GetHost().ViewZoom
	})
}

func (h *harness) key(key shirei.KeyCode, text string, mods shirei.Modifiers) {
	press := func(down bool) {
		shirei.WithFrameLock(func() {
			in, frame := shirei.GetInputState(), shirei.GetFrameInput()
			in.Modifiers = mods
			in.DownKeys = nil
			if down {
				in.DownKeys = []shirei.KeyCode{key}
				frame.Key, frame.Text = key, text
			}
		})
		h.frame()
	}
	press(true)
	press(false)
}

func (h *harness) shot(name string) {
	folder := os.Getenv("SHIREI_WEBVIEW_SHOTS")
	if folder == "" || h.view.native.front == nil {
		return
	}
	file, err := os.Create(filepath.Join(folder, strings.ReplaceAll(h.Name(), "/", "-")+"-"+name+".png"))
	if err == nil {
		err = png.Encode(file, h.view.native.front.image)
		file.Close()
	}
	if err != nil {
		h.Error(err)
	}
}

func TestPage(t *testing.T) {
	for _, at := range []struct {
		name        string
		scale, zoom float32
	}{{"plain", 1, 1}, {"dense", 2, 1}, {"zoomed", 1.5, 1.2}} {
		t.Run(at.name, func(t *testing.T) {
			h := openPage(t, at.scale, at.zoom)
			h.click(50, 25)
			h.hears("main: click true 1 true")
			h.click(50, 25)
			h.hears("main: click true 2 true")

			h.click(100, 60)
			h.key(shirei.KeyA, "a", 0)
			h.hears("main: down a KeyA")
			h.hears("main: text a")
			h.hears("main: up a")
			h.key(shirei.KeyW, "é", 0)
			h.hears("main: down é KeyW")
			h.hears("main: text aé")
			h.input(100, 60, func(_ *shirei.InputStateData, frame *shirei.FrameInputData) { frame.Text = "日本😀" })
			h.hears("main: text aé日本😀")
			h.key(shirei.KeyDeleteBackward, "", 0)
			h.hears("main: text aé日本")
			h.key(shirei.KeySpace, " ", 0)
			h.hears("main: text aé日本 ")
			if len(h.windowKeys) != 0 {
				t.Errorf("the window saw the keys %v", h.windowKeys)
			}
			h.key(shirei.KeyK, "", shirei.ModCtrl)
			h.hears("main: down k KeyK ctrl")
			if !slices.Equal(h.windowKeys, []shirei.KeyCode{shirei.KeyK}) {
				t.Errorf("the window saw the keys %v, not Ctrl+K", h.windowKeys)
			}

			h.key(shirei.KeyA, "", shirei.ModCtrl)
			h.key(shirei.KeyC, "", shirei.ModCtrl)
			if onWayland {
				h.until("the copy", func() bool { return h.copied == "aé日本 " })
			}
			h.key(shirei.KeyEnd, "", 0)
			h.key(shirei.KeyV, "", shirei.ModCtrl)
			if onWayland { // the backend answers with the clipboard's text
				h.input(100, 60, func(_ *shirei.InputStateData, frame *shirei.FrameInputData) { frame.Text = h.copied })
			}
			h.hears("main: paste aé日本 ")
			h.hears("main: text aé日本 aé日本 ")

			h.click(50, 240) // the same inside the frame
			h.key(shirei.KeyV, "", shirei.ModCtrl)
			if onWayland {
				h.input(50, 240, func(_ *shirei.InputStateData, frame *shirei.FrameInputData) { frame.Text = "x\u200b\"y" })
				h.hears("frame: text x\u200b\"y")
				h.key(shirei.KeyA, "", shirei.ModCtrl)
				h.key(shirei.KeyX, "", shirei.ModCtrl)
				h.hears("frame: text ")
				h.until("the cut", func() bool { return h.copied == "x\u200b\"y" })
			} else {
				h.hears("frame: text aé日本 ")
			}

			h.click(60, 105)
			h.until("the list", func() bool { return h.view.native.menu != nil })
			h.key(shirei.KeyDown, "", 0)
			h.key(shirei.KeyDown, "", 0)
			h.key(shirei.KeyEnter, "", 0)
			h.hears("main: pick Four")
			h.shot("page")

			h.click(30, 140)
			h.until("the link", func() bool { return len(h.navs) == 1 })
			if nav := h.navs[0]; nav.URL != "https://example.com/a" || !nav.ByUser || nav.NewWindow {
				t.Errorf("navigation %+v", nav)
			}

			h.view.Eval("say('eval ' + window.started + ' ' + scrollY)")
			h.hears("main: eval yes 0")
		})
	}
}

func TestWheel(t *testing.T) {
	h := openPage(t, 1, 1)
	h.wheel(250, 100, 60)
	h.hears("main: scroll 60")
	h.wheel(50, 180, 30)
	h.hears("main: scroll 90") // the inner view moved up with the page
	h.wheel(50, 100, 30)
	h.hears("main: inner 30")
	if h.outer != 0 {
		t.Errorf("the window scrolled too, to %v", h.outer)
	}
	h.wheel(250, 100, 2000)
	h.hears("main: scroll 600") // its end
	time.Sleep(300 * time.Millisecond)
	h.wheel(250, 100, 50)
	h.until("the window to go on", func() bool { return h.outer == 50 })
}

// A page must not act in the user's name because the app ran a script in it.
func TestEvalIsNoGesture(t *testing.T) {
	h := openPage(t, 1, 1)
	real := func() (yes bool) {
		shirei.WithFrameLock(func() { yes = h.view.GesturesReal() })
		return yes
	}
	shirei.WithFrameLock(func() { h.view.Eval("say('ran')") })
	h.hears("main: ran")
	if real() {
		t.Error("a script counts as the user")
	}
	h.click(50, 25)
	h.hears("main: click true 1 true")
	if !real() {
		t.Error("a click does not count as the user")
	}
}

func TestShownAndHidden(t *testing.T) {
	h := openPage(t, 1, 1)
	h.size = shirei.Vec2{200, 100}
	h.hears("main: size 200x100")
	h.until("a smaller picture", func() bool { return h.view.native.front.image.Rect.Dx() == 200 })
	h.placed = false
	h.hears("main: page hidden")
	h.placed = true
	h.hears("main: page visible")
	shirei.WithFrameLock(func() { h.view.SetDark(true) })
	h.hears("main: dark true")
	shirei.WithFrameLock(func() { h.view.SetDark(false) })
	h.hears("main: dark false")
}

func bindTerminate(t *testing.T) (kill func(object)) {
	lib, err := purego.Dlopen("libwebkit2gtk-4.1.so.0", purego.RTLD_NOW)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&kill, lib, "webkit_web_view_terminate_web_process")
	return kill
}

func TestCrash(t *testing.T) {
	h := openPage(t, 1, 1)
	kill := bindTerminate(t)
	for range crashesMost {
		onGTK(func() { kill(h.view.native.web) })
		h.hears("main: hello true webgl true")
	}
	onGTK(func() { kill(h.view.native.web) })
	h.until("the last crash", func() bool { return h.crashed })
}

// JavaScriptCore replaces signal handlers, which must not break Go's own.
func TestGoStillRecovers(t *testing.T) {
	openPage(t, 1, 1)
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	var none *harness
	_ = none.size
}

func TestNextFrame(t *testing.T) {
	f := nextFrame(nil, 3, 2)
	for range 3 * frameStarts {
		old := f
		if f = nextFrame(old, 3, 2); &f.image.Pix[0] == &old.image.Pix[0] || &f.memory[0] != &old.memory[0] || len(f.image.Pix) != 24 {
			t.Fatal("the next frame must use the same memory from another address")
		}
	}
	if g := nextFrame(f, 4, 2); &g.memory[0] == &f.memory[0] || len(g.image.Pix) != 32 {
		t.Fatal("another size needs other memory")
	}
}
