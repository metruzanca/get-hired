package browser

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"
)

func TestDiscoverAndFillRadio(t *testing.T) {
	if _, err := exec.LookPath("google-chrome"); err != nil {
		t.Skip("google-chrome is not installed")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><form>
			<fieldset>
				<legend>Authorized to work?</legend>
				<label><input type="radio" name="auth" value="yes">Yes</label>
				<label><input type="radio" name="auth" value="no">No</label>
			</fieldset>
			<label><input type="checkbox" name="remote" checked>Remote only</label>
			<label for="email">Email</label><input id="email" name="email" type="email">
			<label for="source">Source</label><select id="source" name="source">
				<option value="">Choose</option>
				<option value="jobboard">Job board</option>
			</select>
		</form></body></html>`)
	}))
	defer srv.Close()
	ctx := context.Background()
	s, err := Launch(ctx, Options{
		Headless:   true,
		ProfileDir: t.TempDir(),
		Timeout:    20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Goto(srv.URL); err != nil {
		t.Fatal(err)
	}
	fields, err := s.DiscoverFields()
	if err != nil {
		t.Fatal(err)
	}
	var radio, checkbox, selectField *Field
	for i := range fields {
		switch fields[i].Type {
		case "radio":
			radio = &fields[i]
		case "checkbox":
			checkbox = &fields[i]
		case "select":
			selectField = &fields[i]
		}
	}
	if radio == nil {
		t.Fatalf("no radio field: %+v", fields)
	}
	if radio.Label != "Authorized to work?" {
		t.Fatalf("radio label = %q", radio.Label)
	}
	if len(radio.Options) != 2 || radio.Options[0].Label != "Yes" || radio.Options[1].Label != "No" {
		t.Fatalf("radio options = %+v", radio.Options)
	}
	if checkbox == nil || checkbox.Value != "Yes" {
		t.Fatalf("checkbox = %+v", checkbox)
	}
	if selectField == nil {
		t.Fatalf("no select field: %+v", fields)
	}
	if err := s.Fill(fields, map[string]string{radio.Key: "No", checkbox.Key: "No", selectField.Key: "jobboard"}); err != nil {
		t.Fatal(err)
	}
	checked, err := s.Page().Evaluate(`() => document.querySelector('input[value="no"]').checked`)
	if err != nil {
		t.Fatal(err)
	}
	if checked != true {
		t.Fatalf("radio was not selected: %v", checked)
	}
	checked, err = s.Page().Evaluate(`() => document.querySelector('input[name="remote"]').checked`)
	if err != nil {
		t.Fatal(err)
	}
	if checked != false {
		t.Fatalf("checkbox was not unchecked: %v", checked)
	}
	selected, err := s.Page().InputValue(`select[name="source"]`)
	if err != nil {
		t.Fatal(err)
	}
	if selected != "jobboard" {
		t.Fatalf("select = %q", selected)
	}
}
