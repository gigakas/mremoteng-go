package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	sshclient "github.com/mRemoteNG/mremoteng-go/internal/protocol/ssh"
)

const (
	localTerminalUID      = "builtin:local-terminal"
	localTerminalName     = "Local Terminal"
	localTerminalProtocol = profiles.Protocol("LOCAL")
)

func (s *screen) localTerminalVisible() bool {
	return localTerminalAvailable && strings.Contains(strings.ToLower(localTerminalName),
		strings.ToLower(strings.TrimSpace(s.filter.Text)))
}

func (s *screen) treeChildren(uid string) []string {
	children := s.index.childUIDs(uid)
	if uid == "" && s.localTerminalVisible() {
		return append([]string{localTerminalUID}, children...)
	}
	return children
}

func (s *screen) selectLocalTerminal() {
	if s.selectedUID == localTerminalUID {
		return
	}
	s.resetEditor()
	s.selectedUID = localTerminalUID
	s.selectUID(localTerminalUID)
}

func (s *screen) openLocalTerminal() {
	s.selectLocalTerminal()
	if s.localTerminals == nil {
		tabs := newReorderTabs()
		tabs.CreateTab = s.newLocalTerminalTab
		tabs.OnSelected = func(item *container.TabItem) {
			if s.tabs.Selected() == s.localTerminalGroup {
				s.tabSelected(item)
			}
		}
		tabs.OnClosed = s.forgetSessionTab
		tabs.OnReordered = func(item *container.TabItem, index int) {
			s.setStatus(fmt.Sprintf("Moved %q to terminal position %d of %d.", item.Text, index+1, len(tabs.Items)))
		}
		s.localTerminals = tabs
		s.localTerminalGroup = s.newSessionTabItem(localTerminalName, tabs)
		s.tabs.Append(s.localTerminalGroup)
	}
	if tab := s.newLocalTerminalTab(); tab != nil {
		s.localTerminals.Append(tab)
		s.localTerminals.Select(tab)
		s.tabs.Select(s.localTerminalGroup)
		s.renameKeyTab = tab
	}
}

func (s *screen) newLocalTerminalTab() *container.TabItem {
	id, err := profiles.NewID()
	if err != nil {
		s.setProblem("Could not open a local terminal: " + err.Error())
		return nil
	}
	s.localTerminalNumber++
	profile := profiles.Profile{
		ID:       id,
		Name:     fmt.Sprintf("%s %d", localTerminalName, s.localTerminalNumber),
		Protocol: localTerminalProtocol,
	}
	panel := s.newSessionPanel(profile)
	tab := container.NewTabItem(fmt.Sprintf("Terminal %d", s.localTerminalNumber), newRootPane(panel).view)
	s.openTabs[id], s.panels[id] = tab, panel
	panel.connectLocalTerminal(nil)
	return tab
}

func (s *screen) closeLocalTerminalGroup() {
	for _, tab := range s.localTerminals.Items {
		s.forgetSessionTab(tab)
	}
	delete(s.tabTitles, s.localTerminalGroup)
	s.localTerminalGroup = nil
	s.localTerminals = nil
}

func (p *sessionPanel) localTerminalBar() fyne.CanvasObject {
	name := widget.NewLabelWithStyle(p.profile.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	buttons := []fyne.CanvasObject{p.connect, p.copyScreen, p.ctrlC, p.ctrlD}
	buttons = append(buttons, p.paneButtons()...)
	buttons = append(buttons, p.disconnect)
	return container.NewVBox(container.NewBorder(nil, nil, nil, container.NewHBox(buttons...), name), widget.NewSeparator())
}

func (p *sessionPanel) connectLocalTerminal(parent shellSession) {
	p.setConnecting("Starting local shell ...")
	attempt := p.beginAttempt()
	go func() {
		shell, err := openLocalShell(sshclient.TermSize{Cols: 80, Rows: 24}, parent)
		runOnUI(func() {
			if p.stale(attempt) {
				if err == nil {
					discard(shell, nil)
				}
				return
			}
			if err != nil {
				p.setConnected(false)
				p.setProblem("Could not start the local shell: " + err.Error())
				return
			}
			p.startTerminalSession(shell)
			p.setStatus(p.profile.Name + " is running.")
		})
	}()
}
