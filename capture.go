package shirei

// Input capture hands input to something inside the layout that has controls
// and scroll views of its own, such as a web view drawn as an image. Nothing
// else in the window sees captured input, whatever the build order.

// CapturedInput is what a capturing container received this frame.
type CapturedInput struct {
	Scroll      Vec2 // while the pointer is over it
	Key         KeyCode
	Text        string
	PrimaryText string
}

type inputCapture struct {
	node   *identNode
	shared func(KeyCombo) bool
}

// CaptureInput gives the current container the wheel while it is hovered and
// the keyboard while it has focus, and returns what arrived. Call it on every
// frame; the first call only takes effect in the next frame. Keys for which
// shared returns true stay visible to the rest of the UI too.
func CaptureInput(shared func(KeyCombo) bool) CapturedInput {
	ui.captures = append(ui.captures, inputCapture{ui.current.node, shared})
	var in CapturedInput
	if ui.current.node == ui.keyCapture {
		in = ui.captured
		in.Scroll = Vec2{}
	}
	if ui.current.node == ui.scrollCapture {
		in.Scroll = ui.captured.Scroll
	}
	return in
}

// PassScroll returns wheel input that a capturing container had no use for, so
// that the views around it scroll in the next frame.
func PassScroll(delta Vec2) {
	ui.passedScroll = Vec2Add(ui.passedScroll, delta)
	RequestNextFrame()
}

// captureKeys runs once focus for the pass is known.
func captureKeys() {
	ui.captured, ui.keyCapture, ui.scrollCapture = CapturedInput{}, nil, nil
	input := &ui.Host.FrameInput
	for _, c := range ui.captures {
		if c.node != ui.focused {
			continue
		}
		ui.keyCapture = c.node
		ui.captured.Key, ui.captured.Text, ui.captured.PrimaryText = input.Key, input.Text, input.PrimaryText
		input.Text, input.PrimaryText = "", ""
		if c.shared == nil || !c.shared(ActiveCombo()) {
			input.Key = KeyCodeNone
		}
		break
	}
}

// captureScroll runs once the hovered containers are known. The innermost
// capturing one wins.
func captureScroll() {
	input := &ui.Host.FrameInput
hovered:
	for _, node := range ui.hoverList {
		for _, c := range ui.captures {
			if c.node == node {
				ui.scrollCapture, ui.captured.Scroll = node, input.Scroll
				input.Scroll = Vec2{}
				break hovered
			}
		}
	}
	input.Scroll = Vec2Add(input.Scroll, ui.passedScroll)
	ui.passedScroll = Vec2{}
	clear(ui.captures)
	ui.captures = ui.captures[:0]
}
