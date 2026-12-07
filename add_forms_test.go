package main

import (
	"testing"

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

func TestAddFormBackdropGuard(t *testing.T) {
	t.Run("posting", func(t *testing.T) {
		m := updateModel(t, Model{ShowAddPosting: true, AddPostingDirty: true}, AddPostingBackdropClicked{})
		if !m.ShowAddPosting {
			t.Fatal("backdrop closed a dirty posting form")
		}

		m = updateModel(t, m, AddPostingCancelled{})
		if m.ShowAddPosting {
			t.Fatal("cancel did not close the posting form")
		}

		m = updateModel(t, Model{ShowAddPosting: true}, AddPostingBackdropClicked{})
		if m.ShowAddPosting {
			t.Fatal("backdrop did not close a clean posting form")
		}

		m = updateModel(t, Model{ShowAddPosting: true}, AddPostingFieldChanged{Field: "title", Text: "Staff Engineer"})
		if !m.AddPostingDirty {
			t.Fatal("editing the posting form did not mark it dirty")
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
		ShowAddPosting:    true,
		ShowAddCompany:    true,
		ShowAddRecruiter:  true,
		AddPostingDirty:   true,
		AddCompanyDirty:   true,
		AddRecruiterDirty: true,
	}
	m = updateModel(t, m, LocationChanged{Path: "/board"})
	if m.ShowAddPosting || m.ShowAddCompany || m.ShowAddRecruiter {
		t.Fatalf("add forms still open after navigation: %+v", m)
	}
	if m.AddPostingDirty || m.AddCompanyDirty || m.AddRecruiterDirty {
		t.Fatalf("add forms still dirty after navigation: %+v", m)
	}
}
