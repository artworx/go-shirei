package shirei

// Native embeds place a view that the platform draws, such as a web view,
// inside the layout. The framework only reports where each one goes; a
// backend or an extension package owns the native view and moves it.
//
// A native view always sits above everything Shirei paints. A floating
// container (a popup, menu, tooltip or modal scrim) painted after an embed
// and overlapping it would be hidden under the view, so the embed is reported
// as Covered and its owner should hide the view while that lasts.

// EmbedId names one native view. Its owner chooses it; zero is no embed.
type EmbedId uint64

// EmbedPlacement is where an embed goes this frame, in window points.
type EmbedPlacement struct {
	Id EmbedId
	// Rect is the embed's whole box, which may extend past what is visible.
	Rect Rect
	// Visible is Rect clipped by its scroll ports and other clipping ancestors.
	// It is empty when nothing of the embed shows.
	Visible Rect
	Corners Vec4
	// Covered is set while floating UI painted later overlaps Visible.
	Covered bool
	// Zoom is the view zoom the rest of the frame is painted at.
	Zoom float32
}

// Embed makes the current container the place of native view id. Size the
// container as usual; the native view takes its box. An embed whose container
// is not built in a frame is missing from that frame's placements, and its
// owner should hide it.
func Embed(id EmbedId) {
	if ui.current != nil {
		ui.current.embed = id
	}
}

// embedCover is a floating container's visible box, in paint order.
type embedCover struct {
	rect  Rect
	order int
}

type embedSeen struct {
	placement EmbedPlacement
	order     int
}

// noteEmbed runs for each painted container in paint order.
func noteEmbed(c *_Container) {
	if c.Floats {
		ui.embedCovers = append(ui.embedCovers, embedCover{c.ScreenRect, ui.embedOrder})
	}
	if c.embed != 0 {
		ui.embedsSeen = append(ui.embedsSeen, embedSeen{EmbedPlacement{
			Id: c.embed, Rect: Rect{Origin: c.resolvedOrigin, Size: c.resolvedSize}, Visible: c.ScreenRect, Corners: c.Corners, Zoom: 1,
		}, ui.embedOrder})
	}
	ui.embedOrder++
}

func resetEmbeds() {
	ui.embedCovers = ui.embedCovers[:0]
	ui.embedsSeen = ui.embedsSeen[:0]
	ui.embedOrder = 0
}

// finishEmbeds works out which embeds are covered.
func finishEmbeds() []EmbedPlacement {
	if len(ui.embedsSeen) == 0 {
		return nil
	}
	out := make([]EmbedPlacement, 0, len(ui.embedsSeen))
	for _, seen := range ui.embedsSeen {
		p := seen.placement
		if p.Visible.Size[0] <= 0 || p.Visible.Size[1] <= 0 {
			p.Visible = Rect{}
		}
		for _, cover := range ui.embedCovers {
			if cover.order > seen.order && rectsOverlap(cover.rect, p.Visible) {
				p.Covered = true
				break
			}
		}
		out = append(out, p)
	}
	return out
}

func rectsOverlap(a, b Rect) bool {
	if a.Size[0] <= 0 || a.Size[1] <= 0 || b.Size[0] <= 0 || b.Size[1] <= 0 {
		return false
	}
	return a.Origin[0] < b.Origin[0]+b.Size[0] && b.Origin[0] < a.Origin[0]+a.Size[0] &&
		a.Origin[1] < b.Origin[1]+b.Size[1] && b.Origin[1] < a.Origin[1]+a.Size[1]
}

func scaleEmbeds(z float32) {
	for i := range ui.embedsSeen {
		e := &ui.embedsSeen[i].placement
		e.Rect = scaleZoomRect(e.Rect, z)
		e.Visible = scaleZoomRect(e.Visible, z)
		for j := range e.Corners {
			e.Corners[j] *= z
		}
		e.Zoom = z
	}
}
