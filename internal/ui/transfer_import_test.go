package ui

import (
	"strings"
	"testing"

	"github.com/mRemoteNG/mremoteng-go/internal/profiles"
	"github.com/mRemoteNG/mremoteng-go/internal/transfer"
)

// messageConfirm records the message of every confirmation instead of opening a
// dialog, because the wording is part of what these tests check.
type messageConfirm struct {
	messages []string
	accept   bool
}

func (f *messageConfirm) ask(title, message string, onConfirm, onDecline func()) {
	f.messages = append(f.messages, title+"\n"+message)
	if f.accept {
		onConfirm()
		return
	}
	if onDecline != nil {
		onDecline()
	}
}

func TestImportActions_EmptyPreview_DoesNotOfferReplace(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})

	merge, replace := s.importActions(transfer.Preview{Format: transfer.FormatCSV}, func() {})

	if merge == nil {
		t.Fatal("the preview lost its Merge button")
	}
	if replace != nil {
		t.Fatal("a preview with no connections must not offer Replace")
	}
}

func TestImportActions_WithConnections_OffersReplace(t *testing.T) {
	s := newTestScreen(t, &fakeStore{})
	preview := transfer.Preview{Format: transfer.FormatXML, Profiles: []profiles.Profile{{Name: "web01"}}}

	_, replace := s.importActions(preview, func() {})

	if replace == nil {
		t.Fatal("a preview with connections must offer Replace")
	}
}

func TestConfirmReplaceImport_StatesHowManyConnectionsItRemoves(t *testing.T) {
	store := &fakeStore{profiles: []profiles.Profile{
		sampleProfile(t, "old-one", "", "SSH", "one.example.com", 22),
		sampleProfile(t, "old-two", "", "SSH", "two.example.com", 22),
		sampleProfile(t, "old-three", "", "SSH", "three.example.com", 22),
	}}
	s := newTestScreen(t, store)
	guard := &messageConfirm{accept: false}
	s.confirm = guard.ask

	s.confirmReplaceImport(transfer.Preview{Profiles: []profiles.Profile{{Name: "new"}}})

	if len(guard.messages) != 1 {
		t.Fatalf("confirmations = %d, want one", len(guard.messages))
	}
	if !strings.Contains(guard.messages[0], "3 existing connection(s)") ||
		!strings.Contains(guard.messages[0], "1 from this file") {
		t.Fatalf("message = %q, want the number removed and the number replacing them", guard.messages[0])
	}
	if len(store.profiles) != 3 {
		t.Fatal("declining the confirmation changed the store")
	}
}

func TestConfirmReplaceImport_Accepted_ReplacesTheStore(t *testing.T) {
	store := &fakeStore{profiles: []profiles.Profile{
		sampleProfile(t, "old", "", "SSH", "old.example.com", 22),
	}}
	s := newTestScreen(t, store)
	s.confirm = (&messageConfirm{accept: true}).ask

	s.confirmReplaceImport(transfer.Preview{Profiles: []profiles.Profile{
		sampleProfile(t, "new", "", "SSH", "new.example.com", 22),
	}})

	if len(store.profiles) != 1 || store.profiles[0].Name != "new" {
		t.Fatalf("profiles = %+v, want only the imported one", store.profiles)
	}
}

func TestApplyImport_ReplaceWithoutConnections_IsRefused(t *testing.T) {
	store := &fakeStore{profiles: []profiles.Profile{
		sampleProfile(t, "keep", "Production", "SSH", "keep.example.com", 22),
	}, folders: []string{"Production"}}
	s := newTestScreen(t, store)

	s.applyImport(transfer.Preview{Format: transfer.FormatCSV}, true)

	if len(store.profiles) != 1 || store.profiles[0].Name != "keep" {
		t.Fatalf("profiles = %+v, want the existing connection kept", store.profiles)
	}
	if !strings.Contains(s.status.Text, "no connections") {
		t.Fatalf("status = %q, want the refusal explained", s.status.Text)
	}
}
