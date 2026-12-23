//go:build linux && !android && (amd64 || arm64)

package webview

import (
	"go.hasen.dev/shirei"
)

// optionMenu is the open list of a <select>, which the page leaves to the app.
type optionMenu struct {
	n       *native
	menu    object
	box     [4]int32 // of the <select>, in device pixels of the page: x, y, width, height
	options []option
	at      int // marked; -1 for none
	reveal  bool
}

type option struct {
	label        string
	title, child bool // a group's name, and what is under one
	enabled      bool
}

func (m *optionMenu) close(chosen int) {
	m.n.menu = nil
	onGTK(func() { // which also ends in the menu's "close"
		if chosen >= 0 {
			wkMenuActivate(m.menu, uint32(chosen))
		}
		wkMenuClose(m.menu)
	})
	shirei.RequestNextFrame()
}

func (m *optionMenu) key(key shirei.KeyCode) {
	step := 0
	switch key {
	case shirei.KeyEscape, shirei.KeyTab:
		m.close(-1)
	case shirei.KeyEnter, shirei.KeySpace:
		m.close(m.at)
	case shirei.KeyUp:
		step = -1
	case shirei.KeyDown:
		step = 1
	}
	for i := m.at + step; step != 0 && i >= 0 && i < len(m.options); i += step {
		if !m.options[i].title && m.options[i].enabled {
			m.at, m.reveal = i, true
			break
		}
	}
}

const (
	optionHeight = 26
	optionsMost  = 12 // shown at once
)

// showMenu draws the list over the window, next to its <select>.
func (n *native) showMenu(host *shirei.Host) {
	m := n.menu
	if m == nil {
		return
	}
	origin, scale := shirei.GetResolvedRectOf(shirei.CurrentId()).Origin, host.WindowScale
	x, y := origin[0]+float32(m.box[0])/scale, origin[1]+float32(m.box[1])/scale
	width, below := max(float32(m.box[2])/scale, 120), y+float32(m.box[3])/scale
	height := float32(min(len(m.options), optionsMost))*optionHeight + 10
	if below+height > host.WindowSize[1] && y > height {
		below = y - height
	}
	below = max(0, min(below, host.WindowSize[1]-height))
	back, text, border, mark := shirei.Vec4{0, 0, 100, 1}, shirei.Vec4{0, 0, 10, 1}, shirei.Vec4{0, 0, 80, 1}, shirei.Vec4{215, 90, 90, 1}
	if n.dark {
		back, text, border, mark = shirei.Vec4{0, 0, 16, 1}, shirei.Vec4{0, 0, 92, 1}, shirei.Vec4{0, 0, 30, 1}, shirei.Vec4{215, 40, 34, 1}
	}
	shirei.Popup(func() {
		if n.menu != m {
			return
		}
		shirei.ContainerWithKey(m, shirei.Attrs(shirei.Float(x, below), shirei.MinWidth(width), shirei.FixHeight(height), shirei.Pad(5), shirei.Corners(8), shirei.Clip, shirei.NoAnimate,
			shirei.BackgroundVec(back), shirei.BorderWidth(1), shirei.BorderColorVec(border)), func() {
			if !shirei.IsHovered() && shirei.GetFrameInput().Mouse.Has(shirei.MouseClick) {
				m.close(-1)
			}
			shirei.Container(shirei.Attrs(shirei.Expand, shirei.Grow(1), shirei.Extrinsic, shirei.Clip, shirei.NoAnimate), func() {
				if shirei.FirstRender() || m.reveal {
					m.reveal = false
					shirei.SetScrollOffset(shirei.Vec2{0, max(0, float32(m.at-optionsMost/2)*optionHeight)})
				}
				shirei.ScrollOnInput()
				for i, o := range m.options {
					shirei.ContainerWithKey(i, shirei.Attrs(shirei.Row, shirei.Expand, shirei.CrossMid, shirei.FixHeight(optionHeight), shirei.Pad2(0, 8), shirei.Corners(5), shirei.NoAnimate), func() {
						usable := o.enabled && !o.title
						if usable && shirei.IsHovered() && shirei.GetFrameInput().Motion != (shirei.Vec2{}) {
							m.at = i
						}
						if i == m.at {
							shirei.ModAttrs(shirei.BackgroundVec(mark))
						}
						shirei.NextAccessRole("option")
						shirei.NextAccessName(o.label)
						shirei.AssignAccess()
						if shirei.PressAction() && usable {
							m.close(i)
						}
						color, label := text, o.label
						if !o.enabled {
							color[3] = .5
						}
						if o.child {
							label = "    " + label
						}
						attrs := []shirei.TextStyleFn{shirei.FontSize(13), shirei.TextColorVec(color)}
						if o.title {
							attrs = append(attrs, shirei.FontWeight(shirei.WeightSemibold))
						}
						shirei.Label(label, attrs...)
					})
				}
			})
		})
	})
}
