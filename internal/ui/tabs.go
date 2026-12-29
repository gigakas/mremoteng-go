package ui

import (
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// reorderTabs is the tab container used by the workspace and the local
// terminal group. It mirrors the subset of Fyne's DocTabs the window needs and
// adds drag-and-drop reordering: a tab header dragged past another tab's centre
// takes that slot. The dragged tab stays selected, and OnReordered lets the
// window persist the new order.
type reorderTabs struct {
	widget.BaseWidget

	Items      []*container.TabItem
	CreateTab  func() *container.TabItem
	OnClosed   func(*container.TabItem)
	OnSelected func(*container.TabItem)
	// OnReordered fires after a drag or keyboard move changed the tab order.
	OnReordered func(item *container.TabItem, index int)

	current int

	root        *fyne.Container
	bar         *fyne.Container
	scroller    *container.Scroll
	contentHost *fyne.Container
	create      *widget.Button
	more        *widget.Button
	chips       map[*container.TabItem]*tabChip
	popUp       *widget.PopUpMenu
}

// newReorderTabs creates a tab container; the first item, when present, starts
// selected just like Fyne's DocTabs.
func newReorderTabs(items ...*container.TabItem) *reorderTabs {
	t := &reorderTabs{Items: items, current: -1}
	if len(items) > 0 {
		t.current = 0
	}
	t.ExtendBaseWidget(t)
	return t
}

func (t *reorderTabs) CreateRenderer() fyne.WidgetRenderer {
	t.bar = container.NewHBox()
	t.scroller = container.NewHScroll(t.bar)
	t.scroller.Direction = container.ScrollHorizontalOnly
	t.more = widget.NewButtonWithIcon("", theme.MoreHorizontalIcon(), t.showAllTabs)
	t.more.Importance = widget.LowImportance
	t.create = widget.NewButtonWithIcon("", theme.ContentAddIcon(), t.addTab)
	t.create.Importance = widget.LowImportance
	t.contentHost = container.NewStack()
	accessories := container.NewHBox(t.create, t.more)
	barRow := container.NewBorder(nil, nil, nil, accessories, t.scroller)
	t.root = container.NewBorder(container.NewVBox(barRow, widget.NewSeparator()), nil, nil, nil, t.contentHost)
	t.updateActions()
	t.rebuildBar()
	t.syncContent()
	return &reorderTabsRenderer{tabs: t, root: t.root}
}

type reorderTabsRenderer struct {
	tabs *reorderTabs
	root *fyne.Container
}

func (r *reorderTabsRenderer) Layout(size fyne.Size)        { r.root.Resize(size) }
func (r *reorderTabsRenderer) MinSize() fyne.Size           { return r.root.MinSize() }
func (r *reorderTabsRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.root} }
func (r *reorderTabsRenderer) Destroy()                     {}

func (r *reorderTabsRenderer) Refresh() {
	r.tabs.updateActions()
	r.tabs.rebuildBar()
	r.tabs.syncContent()
	r.root.Refresh()
	canvas.Refresh(r.tabs)
}

func (t *reorderTabs) updateActions() {
	if t.more != nil {
		if len(t.Items) > 0 {
			t.more.Show()
		} else {
			t.more.Hide()
		}
	}
	if t.create != nil {
		if t.CreateTab != nil {
			t.create.Show()
		} else {
			t.create.Hide()
		}
	}
}

// rebuildBar keeps one chip per item so hover state survives selecting a tab.
func (t *reorderTabs) rebuildBar() {
	if t.bar == nil {
		return
	}
	if t.chips == nil {
		t.chips = make(map[*container.TabItem]*tabChip, len(t.Items))
	}
	alive := make(map[*container.TabItem]bool, len(t.Items))
	chips := make([]fyne.CanvasObject, 0, len(t.Items))
	for _, item := range t.Items {
		alive[item] = true
		chip := t.chips[item]
		if chip == nil {
			chip = newTabChip(t, item)
			t.chips[item] = chip
		}
		chips = append(chips, chip)
	}
	for item := range t.chips {
		if !alive[item] {
			delete(t.chips, item)
		}
	}
	t.bar.Objects = chips
	for _, item := range t.Items {
		if chip := t.chips[item]; chip != nil {
			chip.Refresh()
		}
	}
	t.bar.Refresh()
}

func (t *reorderTabs) syncContent() {
	if t.contentHost == nil {
		return
	}
	selected := t.Selected()
	if selected == nil {
		t.contentHost.Objects = nil
	} else {
		selected.Content.Show()
		t.contentHost.Objects = []fyne.CanvasObject{selected.Content}
	}
	t.contentHost.Refresh()
}

func (t *reorderTabs) addTab() {
	if t.CreateTab == nil {
		return
	}
	if tab := t.CreateTab(); tab != nil {
		t.Append(tab)
		t.Select(tab)
	}
}

func (t *reorderTabs) showAllTabs() {
	if t.more == nil || len(t.Items) == 0 {
		return
	}
	app := fyne.CurrentApp()
	if app == nil {
		return
	}
	canvas := app.Driver().CanvasForObject(t.more)
	if canvas == nil {
		return
	}
	items := make([]*fyne.MenuItem, len(t.Items))
	for i, tab := range t.Items {
		index := i
		item := fyne.NewMenuItem(tab.Text, func() {
			t.SelectIndex(index)
			if t.popUp != nil {
				t.popUp.Hide()
				t.popUp = nil
			}
		})
		item.Checked = index == t.current
		items[i] = item
	}
	t.popUp = widget.NewPopUpMenu(fyne.NewMenu("", items...), canvas)
	pos := app.Driver().AbsolutePositionForObject(t.more)
	size := t.more.Size()
	min := t.popUp.MinSize()
	at := fyne.NewPos(pos.X+size.Width-min.Width, pos.Y+size.Height)
	if at.X < 0 {
		at.X = 0
	}
	if at.Y < 0 {
		at.Y = 0
	}
	t.popUp.ShowAtPosition(at)
}

func (t *reorderTabs) indexOf(item *container.TabItem) int {
	for i, candidate := range t.Items {
		if candidate == item {
			return i
		}
	}
	return -1
}

func (t *reorderTabs) SelectedIndex() int {
	if t.current < 0 || t.current >= len(t.Items) {
		return -1
	}
	return t.current
}

func (t *reorderTabs) Selected() *container.TabItem {
	if index := t.SelectedIndex(); index >= 0 {
		return t.Items[index]
	}
	return nil
}

func (t *reorderTabs) selectIndex(index int) {
	if index < 0 || index >= len(t.Items) || index == t.current {
		return
	}
	t.current = index
	t.Refresh()
	if t.OnSelected != nil {
		t.OnSelected(t.Items[index])
	}
}

func (t *reorderTabs) Select(item *container.TabItem) {
	if index := t.indexOf(item); index >= 0 {
		t.selectIndex(index)
	}
}

func (t *reorderTabs) SelectIndex(index int) {
	t.selectIndex(index)
}

func (t *reorderTabs) Append(item *container.TabItem) {
	wasEmpty := len(t.Items) == 0
	t.Items = append(t.Items, item)
	if wasEmpty {
		t.current = 0
		t.Refresh()
		if t.OnSelected != nil {
			t.OnSelected(item)
		}
		return
	}
	if t.SelectedIndex() < 0 {
		t.current = 0
	}
	t.Refresh()
}

func (t *reorderTabs) SetItems(items []*container.TabItem) {
	selected := t.Selected()
	t.Items = items
	switch {
	case len(items) == 0:
		t.current = -1
		t.Refresh()
	case selected != nil && t.indexOf(selected) >= 0:
		t.current = t.indexOf(selected)
		t.Refresh()
	default:
		t.current = 0
		t.Refresh()
		if t.OnSelected != nil {
			t.OnSelected(t.Items[0])
		}
	}
}

func (t *reorderTabs) Remove(item *container.TabItem) {
	index := t.indexOf(item)
	if index < 0 {
		return
	}
	selected := t.Selected()
	t.Items = append(t.Items[:index:index], t.Items[index+1:]...)
	if len(t.Items) == 0 {
		t.current = -1
		t.Refresh()
		return
	}
	if selected == item {
		next := index
		if next >= len(t.Items) {
			next = len(t.Items) - 1
		}
		t.current = next
		t.Refresh()
		if t.OnSelected != nil {
			t.OnSelected(t.Items[next])
		}
		return
	}
	t.current = t.indexOf(selected)
	if t.current < 0 {
		t.current = 0
	}
	t.Refresh()
}

// MoveTab places item at target in the resulting tab order, keeping the selected
// tab selected, and reports whether the order changed.
func (t *reorderTabs) MoveTab(item *container.TabItem, target int) bool {
	from := t.indexOf(item)
	if from < 0 || len(t.Items) < 2 {
		return false
	}
	if target < 0 {
		target = 0
	}
	if target >= len(t.Items) {
		target = len(t.Items) - 1
	}
	if target == from {
		return false
	}
	selected := t.Selected()
	rest := make([]*container.TabItem, 0, len(t.Items)-1)
	rest = append(rest, t.Items[:from]...)
	rest = append(rest, t.Items[from+1:]...)
	ordered := make([]*container.TabItem, 0, len(t.Items))
	ordered = append(ordered, rest[:target]...)
	ordered = append(ordered, item)
	ordered = append(ordered, rest[target:]...)
	t.Items = ordered
	t.current = t.indexOf(selected)
	if t.current < 0 {
		t.current = t.indexOf(item)
	}
	t.Refresh()
	if t.OnReordered != nil {
		t.OnReordered(item, t.indexOf(item))
	}
	return true
}

// tabDropIndex decides the slot a dragged tab takes for a pointer at x, given
// each tab's horizontal centre in the current order. Counting the tabs whose
// centre lies before the pointer handles both directions without a special case.
func tabDropIndex(centers []float32, dragged int, x float32) int {
	target := 0
	for i, center := range centers {
		if i == dragged {
			continue
		}
		if center < x {
			target++
		}
	}
	if max := len(centers) - 1; target > max {
		target = max
	}
	return target
}

// dropTab finishes a drag of item at the absolute pointer position.
func (t *reorderTabs) dropTab(item *container.TabItem, point fyne.Position) {
	if len(t.Items) < 2 || len(t.chips) == 0 {
		return
	}
	from := t.indexOf(item)
	if from < 0 {
		return
	}
	driver := fyne.CurrentApp().Driver()
	centers := make([]float32, len(t.Items))
	for i, candidate := range t.Items {
		chip := t.chips[candidate]
		if chip == nil {
			continue
		}
		bounds := rectOf(driver, chip)
		centers[i] = bounds.x + bounds.width/2
	}
	target := tabDropIndex(centers, from, point.X)
	if target == from {
		return
	}
	if t.Selected() != item {
		t.Select(item)
	}
	t.MoveTab(item, target)
}

// tabChip is one clickable and draggable tab header.
type tabChip struct {
	widget.BaseWidget

	tabs     *reorderTabs
	item     *container.TabItem
	hovered  bool
	drag     fyne.Delta
	dragAt   fyne.Position
	dragFrom fyne.Position
}

func newTabChip(t *reorderTabs, item *container.TabItem) *tabChip {
	chip := &tabChip{tabs: t, item: item}
	chip.ExtendBaseWidget(chip)
	return chip
}

func (c *tabChip) CreateRenderer() fyne.WidgetRenderer {
	th := c.Theme()
	v := fyne.CurrentApp().Settings().ThemeVariant()
	background := canvas.NewRectangle(th.Color(theme.ColorNameHover, v))
	background.CornerRadius = th.Size(theme.SizeNameSelectionRadius)
	background.Hide()
	underline := canvas.NewRectangle(th.Color(theme.ColorNamePrimary, v))
	underline.Hide()
	icon := canvas.NewImageFromResource(c.item.Icon)
	if c.item.Icon == nil {
		icon.Hide()
	}
	label := canvas.NewText(c.item.Text, th.Color(theme.ColorNameForeground, v))
	label.TextStyle.Bold = true
	closeButton := newTabClose(c)
	closeButton.Hide()
	objects := []fyne.CanvasObject{background, underline, icon, label, closeButton}
	return &tabChipRenderer{
		chip:       c,
		background: background,
		underline:  underline,
		icon:       icon,
		label:      label,
		close:      closeButton,
		objects:    objects,
	}
}

func (c *tabChip) MouseIn(*desktop.MouseEvent) {
	c.hovered = true
	c.Refresh()
}

func (c *tabChip) MouseMoved(*desktop.MouseEvent) {}

func (c *tabChip) MouseOut() {
	c.hovered = false
	c.Refresh()
}

func (c *tabChip) Tapped(*fyne.PointEvent) {
	if c.tabs == nil || c.item == nil {
		return
	}
	c.tabs.Select(c.item)
}

func (c *tabChip) Dragged(event *fyne.DragEvent) {
	c.drag.DX += event.Dragged.DX
	c.drag.DY += event.Dragged.DY
	c.dragAt = event.AbsolutePosition
	c.dragFrom = event.Position
}

func (c *tabChip) DragEnd() {
	delta, point, relative := c.drag, c.dragAt, c.dragFrom
	c.drag, c.dragAt, c.dragFrom = fyne.Delta{}, fyne.Position{}, fyne.Position{}
	if math.Hypot(float64(delta.DX), float64(delta.DY)) < dragThreshold {
		return
	}
	if c.tabs == nil || c.item == nil {
		return
	}
	if point == (fyne.Position{}) {
		origin := fyne.CurrentApp().Driver().AbsolutePositionForObject(c)
		point = origin.Add(relative).Add(fyne.NewPos(delta.DX, delta.DY))
	}
	c.tabs.dropTab(c.item, point)
}

var (
	_ fyne.Tappable     = (*tabChip)(nil)
	_ desktop.Hoverable = (*tabChip)(nil)
	_ fyne.Draggable    = (*tabChip)(nil)
)

type tabChipRenderer struct {
	chip       *tabChip
	background *canvas.Rectangle
	underline  *canvas.Rectangle
	icon       *canvas.Image
	label      *canvas.Text
	close      *tabClose
	objects    []fyne.CanvasObject
}

func (r *tabChipRenderer) Destroy() {}

func (r *tabChipRenderer) Layout(size fyne.Size) {
	th := r.chip.Theme()
	pad := th.Size(theme.SizeNamePadding)
	r.background.Resize(size)
	divider := th.Size(theme.SizeNameSeparatorThickness)
	r.underline.Move(fyne.NewPos(0, size.Height-divider))
	r.underline.Resize(fyne.NewSize(size.Width, divider))
	padding := r.padding()
	innerSize := size.Subtract(padding)
	innerOffset := fyne.NewPos(padding.Width/2, padding.Height/2)
	labelShift := float32(0)
	if r.icon.Visible() {
		iconSize := r.iconSize()
		r.icon.Resize(fyne.NewSquareSize(iconSize))
		r.icon.Move(innerOffset.Add(fyne.NewPos(0, (innerSize.Height-iconSize)/2)))
		labelShift = iconSize + pad
	}
	if r.label.Text != "" {
		r.label.Move(innerOffset.Add(fyne.NewPos(labelShift, 0)))
		r.label.Resize(fyne.NewSize(innerSize.Width-labelShift, innerSize.Height))
	}
	inlineIconSize := th.Size(theme.SizeNameInlineIcon)
	r.close.Move(fyne.NewPos(size.Width-inlineIconSize-pad, (size.Height-inlineIconSize)/2))
	r.close.Resize(fyne.NewSquareSize(inlineIconSize))
}

func (r *tabChipRenderer) MinSize() fyne.Size {
	th := r.chip.Theme()
	textSize := r.label.MinSize()
	iconSize := r.iconSize()
	padding := th.Size(theme.SizeNamePadding)
	contentWidth := float32(0)
	contentHeight := fyne.Max(textSize.Height, iconSize)
	if r.icon.Visible() {
		contentWidth += iconSize
	}
	if r.label.Text != "" {
		if r.icon.Visible() {
			contentWidth += padding
		}
		contentWidth += textSize.Width
	}
	if r.chip.tabs != nil && r.chip.tabs.OnClosed != nil {
		inlineIconSize := th.Size(theme.SizeNameInlineIcon)
		contentWidth += inlineIconSize + padding
		contentHeight = fyne.Max(contentHeight, inlineIconSize)
	}
	return fyne.NewSize(contentWidth, contentHeight).Add(r.padding())
}

func (r *tabChipRenderer) Objects() []fyne.CanvasObject { return r.objects }

func (r *tabChipRenderer) Refresh() {
	c := r.chip
	th := c.Theme()
	v := fyne.CurrentApp().Settings().ThemeVariant()
	selected := c.tabs != nil && c.tabs.Selected() == c.item

	if c.hovered {
		r.background.FillColor = th.Color(theme.ColorNameHover, v)
		r.background.CornerRadius = th.Size(theme.SizeNameSelectionRadius)
		r.background.Show()
	} else {
		r.background.Hide()
	}
	r.background.Refresh()

	if selected {
		r.underline.FillColor = th.Color(theme.ColorNamePrimary, v)
		r.underline.Show()
	} else {
		r.underline.Hide()
	}
	r.underline.Refresh()

	r.label.Text = c.item.Text
	r.label.TextSize = th.Size(theme.SizeNameText)
	if selected {
		r.label.Color = th.Color(theme.ColorNamePrimary, v)
	} else {
		r.label.Color = th.Color(theme.ColorNameForeground, v)
	}
	if c.item.Text == "" {
		r.label.Hide()
	} else {
		r.label.Show()
	}
	r.label.Refresh()

	r.icon.Resource = c.item.Icon
	if c.item.Icon != nil {
		r.icon.Show()
		switch res := c.item.Icon.(type) {
		case *theme.ThemedResource:
			if selected {
				r.icon.Resource = theme.NewPrimaryThemedResource(res)
			}
		case *theme.PrimaryThemedResource:
			if !selected {
				r.icon.Resource = res.Original()
			}
		}
		r.icon.Refresh()
	} else {
		r.icon.Hide()
	}

	if c.tabs != nil && c.tabs.OnClosed != nil && (c.hovered || r.close.hovered) {
		r.close.Show()
	} else {
		r.close.Hide()
	}
	r.close.Refresh()
	canvas.Refresh(c)
}

func (r *tabChipRenderer) iconSize() float32 {
	return r.chip.Theme().Size(theme.SizeNameInlineIcon)
}

func (r *tabChipRenderer) padding() fyne.Size {
	th := r.chip.Theme()
	padding := th.Size(theme.SizeNameInnerPadding)
	if r.label.Text != "" {
		return fyne.NewSquareSize(padding * 2)
	}
	return fyne.NewSize(padding, padding)
}

// tabClose is the small close control on a hovered tab header.
type tabClose struct {
	widget.BaseWidget

	parent  *tabChip
	hovered bool
}

func newTabClose(parent *tabChip) *tabClose {
	b := &tabClose{parent: parent}
	b.ExtendBaseWidget(b)
	return b
}

func (b *tabClose) CreateRenderer() fyne.WidgetRenderer {
	th := b.Theme()
	v := fyne.CurrentApp().Settings().ThemeVariant()
	background := canvas.NewRectangle(th.Color(theme.ColorNameHover, v))
	background.CornerRadius = th.Size(theme.SizeNameSelectionRadius)
	background.Hide()
	icon := canvas.NewImageFromResource(theme.CancelIcon())
	return &tabCloseRenderer{
		button:     b,
		background: background,
		icon:       icon,
		objects:    []fyne.CanvasObject{background, icon},
	}
}

func (b *tabClose) MouseIn(*desktop.MouseEvent) {
	b.hovered = true
	b.parent.Refresh()
}

func (b *tabClose) MouseMoved(*desktop.MouseEvent) {}

func (b *tabClose) MouseOut() {
	b.hovered = false
	b.parent.Refresh()
}

func (b *tabClose) Tapped(*fyne.PointEvent) {
	if b.parent == nil || b.parent.tabs == nil || b.parent.item == nil {
		return
	}
	tabs, item := b.parent.tabs, b.parent.item
	tabs.Remove(item)
	if tabs.OnClosed != nil {
		tabs.OnClosed(item)
	}
}

var (
	_ fyne.Tappable     = (*tabClose)(nil)
	_ desktop.Hoverable = (*tabClose)(nil)
)

type tabCloseRenderer struct {
	button     *tabClose
	background *canvas.Rectangle
	icon       *canvas.Image
	objects    []fyne.CanvasObject
}

func (r *tabCloseRenderer) Destroy() {}

func (r *tabCloseRenderer) Layout(size fyne.Size) {
	r.background.Resize(size)
	r.icon.Resize(size)
}

func (r *tabCloseRenderer) MinSize() fyne.Size {
	return fyne.NewSquareSize(r.button.Theme().Size(theme.SizeNameInlineIcon))
}

func (r *tabCloseRenderer) Objects() []fyne.CanvasObject { return r.objects }

func (r *tabCloseRenderer) Refresh() {
	th := r.button.Theme()
	v := fyne.CurrentApp().Settings().ThemeVariant()
	if r.button.hovered {
		r.background.FillColor = th.Color(theme.ColorNameHover, v)
		r.background.CornerRadius = th.Size(theme.SizeNameSelectionRadius)
		r.background.Show()
	} else {
		r.background.Hide()
	}
	r.background.Refresh()
	selected := r.button.parent != nil && r.button.parent.tabs != nil &&
		r.button.parent.tabs.Selected() == r.button.parent.item
	switch res := r.icon.Resource.(type) {
	case *theme.ThemedResource:
		if selected {
			r.icon.Resource = theme.NewPrimaryThemedResource(res)
		}
	case *theme.PrimaryThemedResource:
		if !selected {
			r.icon.Resource = res.Original()
		}
	}
	r.icon.Refresh()
}
