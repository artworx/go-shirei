// Manual check of an embedded web view: it scrolls with the text around it,
// is cut by the scroll port, hides under a popup and grows to its page.
//
//	go run ./webview/example
//	go run ./webview/example -exit-after 3s   # prints what the page said, then quits
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	. "go.hasen.dev/shirei"
	app "go.hasen.dev/shirei/cocoabackend"
	"go.hasen.dev/shirei/webview"
	. "go.hasen.dev/shirei/widgets"
)

const page = `<!doctype html>
<html><head><style>
body { margin: 0; font: 14px -apple-system; background: #eef4ff; }
.box { padding: 12px; }
button { font-size: 14px; }
</style></head>
<body><div class="box">
<h3>Embedded page</h3>
<p>Served under app://page/. <a href="https://example.com">A link</a> is refused and reported.</p>
<button onclick="grow()">Grow</button> <input placeholder="Type here">
<div id="more"></div>
</div>
<script>
function post(m) { window.webkit.messageHandlers.shirei.postMessage(JSON.stringify(m)); }
function grow() { document.getElementById('more').innerHTML += '<p>Another line</p>'; }
new ResizeObserver(() => post({height: document.documentElement.getBoundingClientRect().height}))
  .observe(document.documentElement);
post({hello: location.href});
</script></body></html>`

var (
	view       *webview.View
	pageHeight float32 = 100
	menuOpen   bool
	heard      []string
	scrollBy   float32
)

func main() {
	exitAfter := flag.Duration("exit-after", 0, "quit after this long and print the page's messages")
	shots := flag.String("shots", "", "with -exit-after: write PNGs named PREFIX-plain, -scrolled and -popup")
	flag.Parse()
	if *shots != "" {
		go func() {
			step := func(name string, change func()) {
				WithFrameLock(change)
				RequestNextFrame()
				time.Sleep(700 * time.Millisecond)
				done := make(chan string)
				Post(func() { done <- capture(*shots + "-" + name + ".png") })
				fmt.Println(<-done)
			}
			time.Sleep(2 * time.Second)
			step("plain", func() {})
			step("scrolled", func() { scrollBy = 200 })
			step("popup", func() { scrollBy = 0; menuOpen = true })
		}()
	}
	app.SetupWindow("webview embed", 700, 520)
	if *exitAfter > 0 {
		go func() {
			time.Sleep(*exitAfter)
			WithFrameLock(func() {
				for _, m := range heard {
					fmt.Println("page:", m)
				}
				os.Exit(0)
			})
		}()
	}
	app.Run(frame)
}

func open() {
	var err error
	view, err = webview.New(webview.Options{
		Scheme:      "app",
		Inspectable: true,
		Serve: func(r webview.Request, respond func(webview.Response)) {
			respond(webview.Response{Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: []byte(page)})
		},
		OnMessage: func(text string, main bool) {
			heard = append(heard, text)
			var m struct{ Height float32 }
			if n, err := strconv.ParseFloat(heightOf(text), 32); err == nil {
				m.Height = float32(n)
				pageHeight = m.Height
			}
		},
		OnNavigate: func(n webview.Navigation) {
			heard = append(heard, fmt.Sprintf("refused %+v", n))
		},
	})
	if err != nil {
		heard = append(heard, err.Error())
		return
	}
	view.Load("app://page/")
}

// heightOf picks the number out of {"height":N}.
func heightOf(text string) string {
	const prefix = `{"height":`
	if len(text) > len(prefix) && text[:len(prefix)] == prefix {
		return text[len(prefix) : len(text)-1]
	}
	return ""
}

func frame() {
	if view == nil {
		open()
	}
	Container(Attrs(Viewport, Pad(16), Gap(10)), func() {
		Container(Attrs(Row, Gap(10)), func() {
			if Button(IconGlyph{}, "Menu") {
				menuOpen = !menuOpen
			}
			Label(fmt.Sprintf("%d messages", len(heard)))
		})
		if menuOpen {
			Popup(func() {
				Container(Attrs(Float(200, 120), FixSize(220, 160), Pad(10), Background(0, 0, 95, 1), Corners(6), BoxShadow(6)), func() {
					Label("A popup over the page")
					if Button(IconGlyph{}, "Close") {
						menuOpen = false
					}
				})
			})
		}
		Container(Attrs(FixSize(600, 380), Clip, Gap(10)), func() {
			ScrollOnInput()
			if scrollBy != 0 {
				SetScrollOffset(Vec2{0, scrollBy}) // held while the shots run
			}
			for i := range 8 {
				Label(fmt.Sprintf("Text before the page, line %d", i+1))
			}
			Container(Attrs(FixSize(520, pageHeight), Corners(8)), func() { view.Place() })
			for i := range 30 {
				Label(fmt.Sprintf("Text after the page, line %d", i+1))
			}
		})
	})
}
