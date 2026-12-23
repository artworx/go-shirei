//go:build darwin && !ios

package webview

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/cstrings"
	"github.com/ebitengine/purego/objc"
	"go.hasen.dev/shirei"
	"go.hasen.dev/shirei/cocoabackend"
)

// Supported reports whether New can make a view here.
func Supported() bool { return loadWebKit() == nil }

type native struct {
	view    *View
	web     objc.ID
	content objc.ID // its user content controller
	tasks   map[objc.ID]bool
	crashes []time.Time // recent ones
}

const (
	crashesMost = 2 // within crashWindow; one more ends the reloading
	crashWindow = time.Minute
)

const messageName = "shirei"

var (
	webkitOnce sync.Once
	webkitErr  error

	schemeClass, messageClass, navigationClass objc.Class
	schemeHandler, messageHandler, navigator   objc.ID

	natives = map[objc.ID]*native{} // by web view
)

func sel(name string) objc.SEL { return objc.RegisterName(name) }

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func nsString(s string) objc.ID {
	if s == "" {
		return class("NSString").Send(sel("string"))
	}
	b := []byte(s)
	return class("NSString").Send(sel("alloc")).Send(sel("initWithBytes:length:encoding:"),
		unsafe.Pointer(&b[0]), uint(len(b)), uint(4)).Send(sel("autorelease")) // NSUTF8StringEncoding
}

func goString(s objc.ID) string {
	if s == 0 {
		return ""
	}
	return cstrings.NSStringToString(s)
}

func loadWebKit() error {
	webkitOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/WebKit.framework/WebKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
			webkitErr = fmt.Errorf("webview: %w", err)
			return
		}
		if objc.GetClass("WKWebView") == 0 {
			webkitErr = ErrUnsupported
			return
		}
		webkitErr = registerClasses()
	})
	return webkitErr
}

func registerClasses() error {
	var err error
	protocols := func(names ...string) (out []*objc.Protocol) {
		for _, name := range names {
			if p := objc.GetProtocol(name); p != nil {
				out = append(out, p)
			}
		}
		return out
	}
	schemeClass, err = objc.RegisterClass("ShireiWebSchemeHandler", objc.GetClass("NSObject"), protocols("WKURLSchemeHandler"), nil,
		[]objc.MethodDef{
			{Cmd: sel("webView:startURLSchemeTask:"), Fn: startTask},
			{Cmd: sel("webView:stopURLSchemeTask:"), Fn: stopTask},
		})
	if err != nil {
		return err
	}
	messageClass, err = objc.RegisterClass("ShireiWebMessageHandler", objc.GetClass("NSObject"), protocols("WKScriptMessageHandler"), nil,
		[]objc.MethodDef{{Cmd: sel("userContentController:didReceiveScriptMessage:"), Fn: receiveMessage}})
	if err != nil {
		return err
	}
	navigationClass, err = objc.RegisterClass("ShireiWebNavigator", objc.GetClass("NSObject"), protocols("WKNavigationDelegate", "WKUIDelegate"), nil,
		[]objc.MethodDef{
			{Cmd: sel("webView:decidePolicyForNavigationAction:decisionHandler:"), Fn: decideNavigation},
			{Cmd: sel("webView:createWebViewWithConfiguration:forNavigationAction:windowFeatures:"), Fn: createWindow},
			{Cmd: sel("webViewWebContentProcessDidTerminate:"), Fn: contentEnded},
		})
	if err != nil {
		return err
	}
	schemeHandler = objc.ID(schemeClass).Send(sel("new"))
	messageHandler = objc.ID(messageClass).Send(sel("new"))
	navigator = objc.ID(navigationClass).Send(sel("new"))
	return nil
}

func newNative(v *View) (*native, error) {
	if err := loadWebKit(); err != nil {
		return nil, err
	}
	config := class("WKWebViewConfiguration").Send(sel("new"))
	defer config.Send(sel("release"))
	config.Send(sel("setWebsiteDataStore:"), class("WKWebsiteDataStore").Send(sel("nonPersistentDataStore")))
	config.Send(sel("setURLSchemeHandler:forURLScheme:"), schemeHandler, nsString(v.options.Scheme))
	content := config.Send(sel("userContentController"))
	content.Send(sel("addScriptMessageHandler:name:"), messageHandler, nsString(messageName))
	if v.options.StartScript != "" {
		script := class("WKUserScript").Send(sel("alloc")).Send(sel("initWithSource:injectionTime:forMainFrameOnly:"),
			nsString(v.options.StartScript), 0, !v.options.AllFrames) // WKUserScriptInjectionTimeAtDocumentStart
		content.Send(sel("addUserScript:"), script)
		script.Send(sel("release"))
	}
	type rect struct{ x, y, w, h float64 }
	web := class("WKWebView").Send(sel("alloc")).Send(sel("initWithFrame:configuration:"), rect{0, 0, 100, 100}, config)
	if web == 0 {
		return nil, fmt.Errorf("webview: could not make a WKWebView")
	}
	web.Send(sel("setNavigationDelegate:"), navigator)
	web.Send(sel("setUIDelegate:"), navigator)
	if v.options.Transparent {
		web.Send(sel("setValue:forKey:"), class("NSNumber").Send(sel("numberWithBool:"), false), nsString("drawsBackground"))
	}
	if v.options.Inspectable && web.Send(sel("respondsToSelector:"), sel("setInspectable:")) != 0 {
		web.Send(sel("setInspectable:"), true)
	}
	if occlusion := sel("_setWindowOcclusionDetectionEnabled:"); cocoabackend.Invisible() && objc.Send[bool](web, sel("respondsToSelector:"), occlusion) {
		web.Send(occlusion, false) // a private switch, for tests: paint though nobody sees it
	}
	n := &native{view: v, web: web, content: content.Send(sel("retain")), tasks: map[objc.ID]bool{}}
	natives[web] = n
	cocoabackend.AttachEmbed(v.id, uintptr(web))
	return n, nil
}

func (n *native) load(url string) {
	address := class("NSURL").Send(sel("URLWithString:"), nsString(url))
	if address == 0 {
		return
	}
	n.web.Send(sel("loadRequest:"), class("NSURLRequest").Send(sel("requestWithURL:"), address))
}

// quietEval runs a script without the user gesture that WebKit otherwise lends
// it. It is not public.
const quietEval = "_evaluateJavaScriptWithoutUserGesture:completionHandler:"

func (n *native) gesturesReal() bool {
	return objc.Send[bool](n.web, sel("respondsToSelector:"), sel(quietEval))
}

func (n *native) eval(script string) {
	if n.gesturesReal() {
		n.web.Send(sel(quietEval), nsString(script), objc.ID(0))
		return
	}
	n.web.Send(sel("evaluateJavaScript:completionHandler:"), nsString(script), objc.ID(0))
}

func (n *native) setZoom(zoom float32) {
	if n.web.Send(sel("respondsToSelector:"), sel("setPageZoom:")) != 0 {
		n.web.Send(sel("setPageZoom:"), float64(zoom))
	}
}

func (n *native) setDark(dark bool) {
	name := "NSAppearanceNameAqua"
	if dark {
		name = "NSAppearanceNameDarkAqua"
	}
	n.web.Send(sel("setAppearance:"), class("NSAppearance").Send(sel("appearanceNamed:"), nsString(name)))
}

func (n *native) place() { shirei.Embed(n.view.id) }

func (n *native) close() {
	delete(natives, n.web)
	for task := range n.tasks {
		task.Send(sel("release"))
	}
	n.tasks = nil
	n.web.Send(sel("stopLoading"))
	n.web.Send(sel("setNavigationDelegate:"), objc.ID(0))
	n.web.Send(sel("setUIDelegate:"), objc.ID(0))
	n.content.Send(sel("removeAllUserScripts"))
	n.content.Send(sel("removeScriptMessageHandlerForName:"), nsString(messageName))
	n.content.Send(sel("release"))
	cocoabackend.DetachEmbed(n.view.id)
	n.web.Send(sel("release"))
}

// later runs fn on the UI thread under the frame lock. AppKit calls the
// delegates outside it.
func later(fn func()) { shirei.Post(fn) }

func startTask(_ objc.ID, _ objc.SEL, web, task objc.ID) {
	n := natives[web]
	if n == nil {
		failTask(task)
		return
	}
	task.Send(sel("retain"))
	n.tasks[task] = true
	request := task.Send(sel("request"))
	url := goString(request.Send(sel("URL")).Send(sel("absoluteString")))
	main := request.Send(sel("mainDocumentURL"))
	isMain := main != 0 && goString(main.Send(sel("absoluteString"))) == url
	var once sync.Once
	respond := func(r Response) {
		once.Do(func() { later(func() { n.finish(task, url, r) }) })
	}
	later(func() {
		if n.tasks[task] {
			n.view.options.Serve(Request{URL: url, MainFrame: isMain}, respond)
		}
	})
}

func (n *native) finish(task objc.ID, url string, r Response) {
	if !n.tasks[task] {
		return // stopped, or the view closed
	}
	delete(n.tasks, task)
	defer task.Send(sel("release"))
	status := r.Status
	if status == 0 {
		status = http.StatusOK
	}
	header := class("NSMutableDictionary").Send(sel("dictionary"))
	for name, values := range r.Header {
		header.Send(sel("setObject:forKey:"), nsString(strings.Join(values, ", ")), nsString(name))
	}
	if r.Header.Get("Content-Length") == "" {
		header.Send(sel("setObject:forKey:"), nsString(fmt.Sprint(len(r.Body))), nsString("Content-Length"))
	}
	address := class("NSURL").Send(sel("URLWithString:"), nsString(url))
	response := class("NSHTTPURLResponse").Send(sel("alloc")).Send(sel("initWithURL:statusCode:HTTPVersion:headerFields:"),
		address, status, nsString("HTTP/1.1"), header)
	task.Send(sel("didReceiveResponse:"), response)
	response.Send(sel("release"))
	if len(r.Body) > 0 {
		data := class("NSData").Send(sel("dataWithBytes:length:"), unsafe.Pointer(&r.Body[0]), uint(len(r.Body)))
		task.Send(sel("didReceiveData:"), data)
	}
	task.Send(sel("didFinish"))
}

func failTask(task objc.ID) {
	failure := class("NSError").Send(sel("errorWithDomain:code:userInfo:"), nsString("NSURLErrorDomain"), -1100, objc.ID(0))
	task.Send(sel("didFailWithError:"), failure)
}

func stopTask(_ objc.ID, _ objc.SEL, web, task objc.ID) {
	if n := natives[web]; n != nil && n.tasks[task] {
		delete(n.tasks, task)
		task.Send(sel("release"))
	}
}

func receiveMessage(_ objc.ID, _ objc.SEL, _ objc.ID, message objc.ID) {
	n := natives[message.Send(sel("webView"))]
	if n == nil || n.view.options.OnMessage == nil {
		return
	}
	body := message.Send(sel("body"))
	if body == 0 || !objc.Send[bool](body, sel("isKindOfClass:"), class("NSString")) {
		return // only text is passed on
	}
	text := goString(body)
	frame := message.Send(sel("frameInfo"))
	main := frame != 0 && objc.Send[bool](frame, sel("isMainFrame"))
	later(func() {
		if natives[n.web] == n {
			n.view.options.OnMessage(text, main)
		}
	})
}

// decideNavigation lets the page load what the app serves and refuses the rest.
func decideNavigation(_ objc.ID, _ objc.SEL, web, action objc.ID, decide objc.Block) {
	n := natives[web]
	request := action.Send(sel("request"))
	url := goString(request.Send(sel("URL")).Send(sel("absoluteString")))
	target := action.Send(sel("targetFrame"))
	main := target == 0 || objc.Send[bool](target, sel("isMainFrame"))
	allowed := n != nil && strings.HasPrefix(strings.ToLower(url), strings.ToLower(n.view.options.Scheme)+":")
	if !allowed && strings.HasPrefix(url, "about:") && !main {
		allowed = true // about:blank and srcdoc frames load nothing
	}
	if allowed {
		callPolicy(decide, 1) // WKNavigationActionPolicyAllow
		return
	}
	callPolicy(decide, 0)
	if n == nil || n.view.options.OnNavigate == nil {
		return
	}
	byUser := objc.Send[int](action, sel("navigationType")) == 0 // WKNavigationTypeLinkActivated
	nav := Navigation{URL: url, MainFrame: main, ByUser: byUser}
	later(func() {
		if natives[web] == n {
			n.view.options.OnNavigate(nav)
		}
	})
}

func createWindow(_ objc.ID, _ objc.SEL, web, _, action, _ objc.ID) objc.ID {
	n := natives[web]
	if n == nil || n.view.options.OnNavigate == nil {
		return 0
	}
	url := goString(action.Send(sel("request")).Send(sel("URL")).Send(sel("absoluteString")))
	byUser := objc.Send[int](action, sel("navigationType")) == 0
	later(func() {
		if natives[web] == n {
			n.view.options.OnNavigate(Navigation{URL: url, MainFrame: true, ByUser: byUser, NewWindow: true})
		}
	})
	return 0
}

// contentEnded reloads a page whose web process crashed or was killed, unless
// it keeps happening.
func contentEnded(_ objc.ID, _ objc.SEL, web objc.ID) {
	n := natives[web]
	if n == nil {
		return
	}
	now := time.Now()
	n.crashes = slices.DeleteFunc(n.crashes, func(at time.Time) bool { return now.Sub(at) > crashWindow })
	n.crashes = append(n.crashes, now)
	if len(n.crashes) <= crashesMost {
		web.Send(sel("reload"))
		return
	}
	later(func() {
		if natives[web] == n && n.view.options.OnCrash != nil {
			n.view.options.OnCrash()
		}
	})
}

// callPolicy calls an Objective-C block of type void (^)(NSInteger).
func callPolicy(block objc.Block, policy int) {
	invoke := *(*uintptr)(unsafe.Add(unsafe.Pointer(block), 16))
	purego.SyscallN(invoke, uintptr(block), uintptr(policy))
}
