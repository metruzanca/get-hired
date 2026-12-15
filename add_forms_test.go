package main

import (
	"testing"

	"github.com/metruzanca/get-hired/internal/app"
	"github.com/metruzanca/gothic"
)

func updateModel(t *testing.T, m Model, msg gothic.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	out, ok := next.(Model)
	if !ok {
		t.Fatalf("Update returned %T, want Model", next)
	}
	return out
}

func TestPostingActionConfirmations(t *testing.T) {
	m := Model{PostingDetail: app.PostingDetail{ID: 7}}
	m = updateModel(t, m, SetHiddenClicked{ID: 7, Hidden: true})
	if m.ConfirmHidePostingID != 7 || !m.ConfirmHidePostingHidden {
		t.Fatalf("hide confirmation = %+v", m)
	}
	m = updateModel(t, m, SetHiddenCancelled{})
	if m.ConfirmHidePostingID != 0 {
		t.Fatal("hide confirmation was not cancelled")
	}

	m = updateModel(t, m, DeletePostingClicked{ID: 7})
	if m.ConfirmDeletePostingID != 7 {
		t.Fatalf("delete confirmation = %+v", m)
	}
	if m.ConfirmHidePostingID != 0 {
		t.Fatal("delete click left the hide confirmation open")
	}
}

func TestAddFormBackdropGuard(t *testing.T) {
	t.Run("paste posting", func(t *testing.T) {
		m := updateModel(t, Model{ShowPastePosting: true, PastePostingDirty: true}, PastePostingBackdropClicked{})
		if !m.ShowPastePosting {
			t.Fatal("backdrop closed a dirty paste posting form")
		}

		m = updateModel(t, m, PastePostingCancelled{})
		if m.ShowPastePosting {
			t.Fatal("cancel did not close the paste posting form")
		}

		m = updateModel(t, Model{ShowPastePosting: true}, PastePostingBackdropClicked{})
		if m.ShowPastePosting {
			t.Fatal("backdrop did not close a clean paste posting form")
		}

		m = updateModel(t, Model{ShowPastePosting: true}, PastePostingChanged{Text: "A job post"})
		if !m.PastePostingDirty {
			t.Fatal("editing the paste posting form did not mark it dirty")
		}
	})

	t.Run("company", func(t *testing.T) {
		m := updateModel(t, Model{ShowAddCompany: true, AddCompanyDirty: true}, AddCompanyBackdropClicked{})
		if !m.ShowAddCompany {
			t.Fatal("backdrop closed a dirty company form")
		}

		m = updateModel(t, m, AddCompanyToggled{})
		if m.ShowAddCompany {
			t.Fatal("cancel did not close the company form")
		}

		m = updateModel(t, Model{ShowAddCompany: true}, AddCompanyBackdropClicked{})
		if m.ShowAddCompany {
			t.Fatal("backdrop did not close a clean company form")
		}

		m = updateModel(t, Model{ShowAddCompany: true}, AddCompanyNameChanged{Text: "Acme"})
		if !m.AddCompanyDirty {
			t.Fatal("editing the company form did not mark it dirty")
		}
	})

	t.Run("recruiter", func(t *testing.T) {
		m := updateModel(t, Model{ShowAddRecruiter: true, AddRecruiterDirty: true}, AddRecruiterBackdropClicked{})
		if !m.ShowAddRecruiter {
			t.Fatal("backdrop closed a dirty recruiter form")
		}

		m = updateModel(t, m, AddRecruiterToggled{})
		if m.ShowAddRecruiter {
			t.Fatal("cancel did not close the recruiter form")
		}

		m = updateModel(t, Model{ShowAddRecruiter: true}, AddRecruiterBackdropClicked{})
		if m.ShowAddRecruiter {
			t.Fatal("backdrop did not close a clean recruiter form")
		}

		m = updateModel(t, Model{ShowAddRecruiter: true}, AddRecruiterFieldChanged{Field: "name", Text: "Jane Doe"})
		if !m.AddRecruiterDirty {
			t.Fatal("editing the recruiter form did not mark it dirty")
		}
	})
}

func TestLocationChangedClosesAddForms(t *testing.T) {
	m := Model{
		ShowPastePosting:  true,
		ShowAddCompany:    true,
		ShowAddRecruiter:  true,
		PastePostingDirty: true,
		AddCompanyDirty:   true,
		AddRecruiterDirty: true,
	}
	m = updateModel(t, m, LocationChanged{Path: "/board"})
	if m.ShowPastePosting || m.ShowAddCompany || m.ShowAddRecruiter {
		t.Fatalf("add forms still open after navigation: %+v", m)
	}
	if m.PastePostingDirty || m.AddCompanyDirty || m.AddRecruiterDirty {
		t.Fatalf("add forms still dirty after navigation: %+v", m)
	}
}
