package ui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

// Protocol badge colours. They are intentionally independent from the theme so
// SSH and RDP stay distinguishable in light and dark mode.
var (
	sshBadgeColor  = color.NRGBA{R: 0x2d, G: 0x7f, B: 0xf9, A: 0xff}
	rdpBadgeColor  = color.NRGBA{R: 0xd9, G: 0x7a, B: 0x00, A: 0xff}
	vncBadgeColor  = color.NRGBA{R: 0x2e, G: 0xa0, B: 0x7a, A: 0xff}
	termBadgeColor = color.NRGBA{R: 0x6c, G: 0x7b, B: 0x93, A: 0xff}
	webBadgeColor  = color.NRGBA{R: 0x9b, G: 0x6b, B: 0xd9, A: 0xff}
)

// badgeDiameter is the circular protocol icon size; it fits inside a tree row
// without shrinking the connection name more than necessary.
const badgeDiameter = 18

// protocolBadge is the circular protocol icon shown at the start of a
// connection row.
type protocolBadge struct {
	widget.BaseWidget

	letter string
	bg     color.Color
}

func newProtocolBadge() *protocolBadge {
	badge := &protocolBadge{letter: "S", bg: sshBadgeColor}
	badge.ExtendBaseWidget(badge)
	return badge
}

// Set adapts the badge to the connection protocol.
func (b *protocolBadge) Set(protocol profiles.Protocol) {
	switch protocol {
	case profiles.RDP:
		b.letter, b.bg = "R", rdpBadgeColor
	case profiles.VNC:
		b.letter, b.bg = "V", vncBadgeColor
	case profiles.TELNET, profiles.RAW, profiles.RLOGIN, localTerminalProtocol:
		b.letter, b.bg = "T", termBadgeColor
	case profiles.HTTP:
		b.letter, b.bg = "W", webBadgeColor
	default:
		b.letter, b.bg = "S", sshBadgeColor
	}
	b.Refresh()
}

func (b *protocolBadge) CreateRenderer() fyne.WidgetRenderer {
	circle := canvas.NewCircle(b.bg)
	letter := canvas.NewText(b.letter, color.White)
	letter.TextSize = 10
	letter.TextStyle = fyne.TextStyle{Bold: true}
	letter.Alignment = fyne.TextAlignCenter
	return &badgeRenderer{badge: b, circle: circle, letter: letter}
}

type badgeRenderer struct {
	badge  *protocolBadge
	circle *canvas.Circle
	letter *canvas.Text
}

func (r *badgeRenderer) Layout(size fyne.Size) {
	r.circle.Resize(size)
	textSize := r.letter.MinSize()
	r.letter.Resize(fyne.NewSize(size.Width, textSize.Height))
	r.letter.Move(fyne.NewPos(0, (size.Height-textSize.Height)/2))
}

func (r *badgeRenderer) MinSize() fyne.Size {
	return fyne.NewSize(badgeDiameter, badgeDiameter)
}

func (r *badgeRenderer) Refresh() {
	r.circle.FillColor = r.badge.bg
	r.circle.Refresh()
	r.letter.Text = r.badge.letter
	r.letter.Refresh()
}

func (r *badgeRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.circle, r.letter}
}

func (r *badgeRenderer) Destroy() {}

// treeRow is one connection-tree row: a circular protocol badge plus a
// truncated name. The full name and endpoint are reported in the status bar
// while the tree reports a highlight, because Fyne's tree consumes row hover.
type treeRow struct {
	widget.BaseWidget

	screen *screen
	uid    string
	kind   treeRowKind
	name   *widget.Label
	badge  *protocolBadge
	// drag accumulates the gesture and remembers the last pointer position,
	// because DragEnd itself carries no event.
	drag     fyne.Delta
	dragAt   fyne.Position
	dragFrom fyne.Position
}

type treeRowKind int

const (
	rowFolder treeRowKind = iota
	rowConnection
)

func newTreeRow(s *screen) *treeRow {
	row := &treeRow{screen: s, name: widget.NewLabel("")}
	row.name.Truncation = fyne.TextTruncateEllipsis
	row.badge = newProtocolBadge()
	row.ExtendBaseWidget(row)
	return row
}

func (r *treeRow) CreateRenderer() fyne.WidgetRenderer {
	// Badge first, name in the remaining space so it truncates instead of
	// pushing the badge out.
	return widget.NewSimpleRenderer(container.NewBorder(nil, nil, r.badge, nil, r.name))
}

func (r *treeRow) setFolder(uid, name string) {
	r.register(uid)
	r.kind = rowFolder
	r.name.TextStyle = fyne.TextStyle{Bold: true}
	r.name.SetText(name)
	r.badge.Hide()
	r.Refresh()
}

func (r *treeRow) setConnection(uid string, profile profiles.Profile) {
	r.register(uid)
	r.kind = rowConnection
	r.name.TextStyle = fyne.TextStyle{Bold: false}
	r.name.SetText(profile.Name)
	r.badge.Set(profile.Protocol)
	r.badge.Show()
	r.Refresh()
}

// register records this row for uid and forgets the uid it showed before. Fyne
// pools row objects across tree nodes, so a stale entry would later resolve a
// drop or a context menu to the wrong folder.
func (r *treeRow) register(uid string) {
	if r.screen == nil {
		r.uid = uid
		return
	}
	if r.uid != "" && r.uid != uid && r.screen.rows[r.uid] == r {
		delete(r.screen.rows, r.uid)
	}
	r.uid = uid
	r.screen.rows[uid] = r
}

// Tapped opens the row. The tree's own node may not receive taps once the row
// is draggable, so the row handles activation itself.
func (r *treeRow) Tapped(*fyne.PointEvent) {
	if r.screen == nil || r.uid == "" {
		return
	}
	r.screen.rowActivated(r.uid)
}

// TappedSecondary opens the row context menu.
func (r *treeRow) TappedSecondary(event *fyne.PointEvent) {
	if r.screen == nil || r.uid == "" {
		return
	}
	r.screen.showRowMenu(r.uid, event.AbsolutePosition)
}

// dragThreshold is the movement in pixels that separates a drag from the jitter
// of a click. A gesture shorter than this is ignored, so a slightly shaky click
// cannot relocate a connection.
const dragThreshold = 8

// Dragged accumulates the pointer movement and remembers where it is, because
// DragEnd receives no event of its own.
func (r *treeRow) Dragged(event *fyne.DragEvent) {
	r.drag.DX += event.Dragged.DX
	r.drag.DY += event.Dragged.DY
	r.dragAt = event.AbsolutePosition
	r.dragFrom = event.Position
}

// DragEnd moves a connection onto the row under the pointer.
func (r *treeRow) DragEnd() {
	delta, point, relative := r.drag, r.dragAt, r.dragFrom
	r.drag, r.dragAt, r.dragFrom = fyne.Delta{}, fyne.Position{}, fyne.Position{}
	if math.Hypot(float64(delta.DX), float64(delta.DY)) < dragThreshold {
		return
	}
	if r.screen == nil || r.kind != rowConnection || r.uid == "" || r.uid == localTerminalUID {
		return
	}
	if point == (fyne.Position{}) {
		origin := fyne.CurrentApp().Driver().AbsolutePositionForObject(r)
		point = origin.Add(relative).Add(fyne.NewPos(delta.DX, delta.DY))
	}
	r.screen.dropConnection(r.uid, point)
}

// The row must satisfy fyne.Draggable with its no-argument DragEnd, or Fyne
// never starts a drag at all.
var _ fyne.Draggable = (*treeRow)(nil)
