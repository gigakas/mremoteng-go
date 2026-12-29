package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
)

const (
	splitRightKeys = "Ctrl+Shift+Right"
	splitDownKeys  = "Ctrl+Shift+Down"
	closePaneKeys  = "Ctrl+Shift+W"
)

// paneNode is one cell of a tab's tmux-style layout: a leaf shows one session
// panel, a split shows two child nodes side by side or stacked. view is the
// stack that displays the node, so a leaf can turn into a split (and back) in
// place without its parent noticing.
type paneNode struct {
	parent *paneNode
	panel  *sessionPanel
	a, b   *paneNode
	view   *fyne.Container
	// sideBySide is the orientation of a split node: children next to each other
	// rather than stacked. It is kept on the node so the layout can be written back
	// without reading it out of the Fyne widget.
	sideBySide bool
}

// newRootPane wraps the panel of a freshly opened tab.
func newRootPane(panel *sessionPanel) *paneNode {
	node := &paneNode{panel: panel, view: container.NewStack(panel.content())}
	panel.pane = node
	return node
}

// leaves lists the session panels under this node, in layout order.
func (n *paneNode) leaves() []*sessionPanel {
	if n.panel != nil {
		return []*sessionPanel{n.panel}
	}
	return append(n.a.leaves(), n.b.leaves()...)
}

func (n *paneNode) root() *paneNode {
	for n.parent != nil {
		n = n.parent
	}
	return n
}

// splittable reports whether a protocol can be duplicated into another pane.
// RDP and VNC embed a native view that cannot be shared or tiled safely.
func splittable(protocol profiles.Protocol) bool {
	switch protocol {
	case profiles.SSH, profiles.TELNET, profiles.RAW, profiles.RLOGIN, localTerminalProtocol:
		return true
	}
	return false
}

// splitPane duplicates the connection of p into a new pane next to it
// (sideBySide) or below it, and connects the copy.
func (s *screen) splitPane(p *sessionPanel, sideBySide bool) {
	if dup, ok := s.addPane(p, sideBySide); ok {
		if dup.profile.Protocol == localTerminalProtocol {
			dup.connectLocalTerminal(p.shell)
		} else {
			dup.connectShell()
		}
		s.rememberSessions()
	}
}

// addPane duplicates the connection of p into a new pane without connecting it. The
// split command connects the copy; the restore does not, because no credential is
// stored and each restored pane waits for its own Connect.
func (s *screen) addPane(p *sessionPanel, sideBySide bool) (*sessionPanel, bool) {
	if p == nil || p.pane == nil {
		s.setStatus("Open a terminal session first, then split its pane.")
		return nil, false
	}
	if !splittable(p.profile.Protocol) {
		s.setStatus("Only local, SSH, Telnet, RAW and rlogin terminals can be split.")
		return nil, false
	}
	leaf := p.pane
	dup := s.newSessionPanel(p.profile)
	dup.password.SetText(p.password.Text)

	mine := &paneNode{parent: leaf, panel: p, view: container.NewStack(leaf.view.Objects...)}
	other := &paneNode{parent: leaf, panel: dup, view: container.NewStack(dup.content())}
	p.pane, dup.pane = mine, other
	leaf.panel, leaf.a, leaf.b = nil, mine, other

	if sideBySide {
		leaf.view.Objects = []fyne.CanvasObject{container.NewHSplit(mine.view, other.view)}
	} else {
		leaf.view.Objects = []fyne.CanvasObject{container.NewVSplit(mine.view, other.view)}
	}
	leaf.sideBySide = sideBySide
	leaf.view.Refresh()
	// Both panes now live in a split, so either can be closed even when idle.
	p.disconnect.Enable()
	dup.disconnect.Enable()
	return dup, true
}

// closePane ends the session of p and gives its space to the sibling pane. The
// last pane of a tab stays: closing the tab ends the session.
func (s *screen) closePane(p *sessionPanel) {
	if p == nil || p.pane == nil || p.pane.parent == nil {
		s.setStatus("This is the only pane of the tab; close the tab to end the session.")
		return
	}
	node := p.pane
	parent := node.parent
	sibling := parent.a
	if sibling == node {
		sibling = parent.b
	}
	p.disconnectShell()

	parent.panel, parent.a, parent.b = sibling.panel, sibling.a, sibling.b
	parent.sideBySide = sibling.sideBySide
	if parent.panel != nil {
		parent.panel.pane = parent
	} else {
		parent.a.parent, parent.b.parent = parent, parent
	}
	parent.view.Objects = sibling.view.Objects
	parent.view.Refresh()

	// The tab keeps pointing at a live panel if the one it knew was closed.
	for id, known := range s.panels {
		if known == p {
			s.panels[id] = parent.leaves()[0]
		}
	}
	if survivor := parent.leaves()[0]; survivor.term != nil {
		survivor.term.focus()
	}
	s.rememberSessions()
}

// liveSessionsInTab counts the other sessions of p's tab that are still open.
// Every tab holds one group of sessions — splitting duplicates the connection
// into the same tab — so this is the group the disconnect question is about.
func (s *screen) liveSessionsInTab(p *sessionPanel) int {
	others := 0
	for _, panel := range s.tabPanels(p.profile.ID) {
		if panel != p && panel.hasSession() {
			others++
		}
	}
	return others
}

// tabPanels lists every session panel of the tab opened for a connection.
func (s *screen) tabPanels(id string) []*sessionPanel {
	main, ok := s.panels[id]
	if !ok {
		return nil
	}
	if main.pane == nil {
		return []*sessionPanel{main}
	}
	return main.pane.root().leaves()
}

// allPanels lists every session panel in every tab.
func (s *screen) allPanels() []*sessionPanel {
	var all []*sessionPanel
	for id := range s.panels {
		all = append(all, s.tabPanels(id)...)
	}
	return all
}

// focusedPanel returns the session panel whose terminal owns the keyboard.
func (s *screen) focusedPanel() *sessionPanel {
	term, ok := s.focusedTerminal()
	if !ok {
		return nil
	}
	for _, panel := range s.allPanels() {
		if panel.term == term {
			return panel
		}
	}
	return nil
}

func (s *screen) splitFocusedPane(sideBySide bool) { s.splitPane(s.focusedPanel(), sideBySide) }
func (s *screen) closeFocusedPane()                { s.closePane(s.focusedPanel()) }

// handlePaneShortcut runs from the terminal that received the key, so other
// widgets keep their own shortcuts and a split acts on the correct pane.
func (p *sessionPanel) handlePaneShortcut(key fyne.KeyName) bool {
	if p.screen.modalDepth != 0 {
		return false
	}
	switch key {
	case fyne.KeyRight:
		p.screen.splitPane(p, true)
	case fyne.KeyDown:
		p.screen.splitPane(p, false)
	case fyne.KeyW:
		p.screen.closePane(p)
	default:
		return false
	}
	return true
}

// layoutOf turns a tab's pane tree into the stored shape, or nil when the tab is a
// single pane and there is nothing to remember.
func layoutOf(node *paneNode) *profiles.PaneLayout {
	if node == nil || (node.panel != nil && node.a == nil) {
		return nil
	}
	layout := &profiles.PaneLayout{Split: true, SideBySide: node.sideBySide, Offset: node.splitOffset()}
	layout.A = layoutOrLeaf(node.a)
	layout.B = layoutOrLeaf(node.b)
	return layout
}

// defaultSplitOffset is where a fresh split puts its divider.
const defaultSplitOffset = 0.5

// splitOffset reads where the user left the divider, so a restored tab looks like the
// one that was saved instead of snapping back to half.
func (n *paneNode) splitOffset() float64 {
	if n == nil || n.view == nil || len(n.view.Objects) == 0 {
		return 0
	}
	split, ok := n.view.Objects[0].(*container.Split)
	if !ok || split.Offset <= 0 || split.Offset >= 1 || split.Offset == defaultSplitOffset {
		// The half is the default, so storing it would be noise in every divided tab.
		return 0
	}
	return split.Offset
}

// applySplitOffset puts a stored divider back where it was.
func (n *paneNode) applySplitOffset(offset float64) {
	if n == nil || n.view == nil || len(n.view.Objects) == 0 || offset <= 0 || offset >= 1 {
		return
	}
	if split, ok := n.view.Objects[0].(*container.Split); ok {
		split.SetOffset(offset)
	}
}

// layoutOrLeaf keeps a child subtree, defaulting to a leaf so a half-built tree can
// still be written.
func layoutOrLeaf(node *paneNode) *profiles.PaneLayout {
	if stored := layoutOf(node); stored != nil {
		return stored
	}
	return &profiles.PaneLayout{}
}

// restorePanes rebuilds a tab's split tree from the stored shape. Every pane is
// created without connecting, and a shape this build cannot rebuild is ignored: an
// unreadable layout must not cost the user the tab.
func (s *screen) restorePanes(panel *sessionPanel, layout *profiles.PaneLayout) {
	if layout == nil || !layout.Split || layout.Validate() != nil {
		return
	}
	s.growPanes(panel, layout)
}

// growPanes applies one stored split: the existing pane keeps the left/top side and a
// fresh pane takes the other, which is the order the split command produces.
func (s *screen) growPanes(panel *sessionPanel, layout *profiles.PaneLayout) {
	if panel == nil || layout == nil || !layout.Split {
		return
	}
	dup, ok := s.addPane(panel, layout.SideBySide)
	if !ok {
		return
	}
	// The split that addPane just built is the parent of both panes.
	panel.pane.parent.applySplitOffset(layout.Offset)
	s.growPanes(panel, layout.A)
	s.growPanes(dup, layout.B)
}
