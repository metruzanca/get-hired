package browser

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	playwright "github.com/mxschmitt/playwright-go"
)

// Option is one choice in a select, radio group, or checkbox group.
type Option struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Selector string `json:"selector"`
}

// Field is one application form control discovered in the page.
type Field struct {
	Key         string   `json:"key"`
	Selector    string   `json:"selector"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Options     []Option `json:"options"`
	Value       string   `json:"value"`
	Placeholder string   `json:"placeholder"`
	Section     string   `json:"section"`
}

// Button is one visible button on the page.
type Button struct {
	Label    string `json:"label"`
	Selector string `json:"selector"`
	Primary  bool   `json:"primary"`
}

const discoverFieldsJS = `() => {
  document.querySelectorAll('[data-gh-field]').forEach(e => e.removeAttribute('data-gh-field'));
  const out = [];
  const textOf = el => (el && el.innerText ? el.innerText : '').replace(/\s+/g, ' ').trim();
  const norm = s => (s || '').toLowerCase().replace(/[^a-z0-9]+/g, ' ').trim();
  const visible = el => {
    if (el.type === 'file') return true;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return false;
    const st = window.getComputedStyle(el);
    return st.visibility !== 'hidden' && st.display !== 'none';
  };
  const labelFor = el => {
    if (el.labels && el.labels.length) return textOf(el.labels[0]);
    const by = el.getAttribute('aria-labelledby');
    if (by) {
      for (const id of by.split(/\s+/)) {
        const l = document.getElementById(id);
        if (l && textOf(l)) return textOf(l);
      }
    }
    const aria = el.getAttribute('aria-label');
    if (aria) return aria.trim();
    const cl = el.closest('label');
    if (cl) return textOf(cl);
    let p = el.parentElement;
    for (let i = 0; i < 4 && p; i++, p = p.parentElement) {
      const l = p.querySelector('label, legend, .label, [class*=label]');
      if (l && textOf(l)) return textOf(l);
    }
    return (el.getAttribute('placeholder') || '').trim();
  };
  const sectionOf = el => {
    let p = el.parentElement;
    for (let i = 0; i < 5 && p; i++, p = p.parentElement) {
      if (p.tagName === 'FIELDSET') {
        const l = p.querySelector('legend');
        if (l && textOf(l)) return textOf(l);
      }
      const h = p.querySelector(':scope > h1, :scope > h2, :scope > h3, :scope > h4');
      if (h && textOf(h)) return textOf(h);
    }
    return '';
  };
  const add = (el, type) => {
    const label = labelFor(el);
    const placeholder = (el.getAttribute('placeholder') || '').trim();
    const idx = out.length;
    el.setAttribute('data-gh-field', String(idx));
    const required = !!(el.required || el.getAttribute('aria-required') === 'true' ||
      /\*\s*$/.test(label) || /\(required\)/i.test(label) || /^required\b/i.test(label));
    const value = type === 'checkbox' ? (el.checked ? 'Yes' : '') : (el.value || '');
    const field = {
      key: (el.name || el.id || norm(label) || ('field_' + idx)).trim(),
      selector: '[data-gh-field="' + idx + '"]',
      label: label,
      type: type,
      required: required,
      options: [],
      value: value,
      placeholder: placeholder,
      section: sectionOf(el)
    };
    out.push(field);
    return field;
  };
  const radios = new Map();
  for (const el of document.querySelectorAll('input, textarea, select')) {
    if (el.disabled || el.closest('[aria-hidden="true"]')) continue;
    const type = (el.type || '').toLowerCase();
    if (['hidden', 'submit', 'button', 'reset', 'image', 'search', 'password'].includes(type)) continue;
    const label = labelFor(el);
    if (type === 'file' && !(el.id || el.name || label)) continue;
    if (!visible(el)) continue;
    if (type === 'radio') {
      const group = (el.name || el.id || 'radio').trim();
      if (!radios.has(group)) radios.set(group, []);
      radios.get(group).push(el);
      continue;
    }
    if (el.tagName === 'SELECT') {
      const field = add(el, 'select');
      for (const opt of el.options) {
        field.options.push({label: (opt.text || '').trim(), value: opt.value, selector: ''});
      }
      continue;
    }
    if (type === 'file') { add(el, 'file'); continue; }
    if (type === 'checkbox') { add(el, 'checkbox'); continue; }
    if (el.getAttribute('role') === 'combobox' || el.getAttribute('aria-autocomplete') === 'list') {
      add(el, 'combobox');
      continue;
    }
    if (el.tagName === 'TEXTAREA') { add(el, 'textarea'); continue; }
    add(el, type || 'text');
  }
  for (const [group, els] of radios) {
    const first = els[0];
    const idx = out.length;
    first.setAttribute('data-gh-field', String(idx));
    let groupLabel = '';
    const scope = first.closest('fieldset, [role="radiogroup"], [role="group"]');
    if (scope) {
      const legend = scope.querySelector('legend');
      if (legend && textOf(legend)) groupLabel = textOf(legend);
      if (!groupLabel && scope.getAttribute('aria-label')) groupLabel = scope.getAttribute('aria-label').trim();
      const by = scope.getAttribute('aria-labelledby');
      if (!groupLabel && by) {
        const l = document.getElementById(by.split(/\s+/)[0]);
        if (l && textOf(l)) groupLabel = textOf(l);
      }
    }
    if (!groupLabel) {
      let p = first.parentElement;
      for (let i = 0; i < 3 && p; i++, p = p.parentElement) {
        const prev = p.previousElementSibling;
        const t = textOf(prev);
        if (prev && t && t.length < 220 && /^(LABEL|LEGEND|H[1-4]|P|DIV)$/.test(prev.tagName)) {
          groupLabel = t;
          break;
        }
      }
    }
    const field = {
      key: group,
      selector: '[data-gh-field="' + idx + '"]',
      label: groupLabel || labelFor(first) || group,
      type: 'radio',
      required: els.some(e => e.required),
      options: [],
      value: '',
      placeholder: '',
      section: sectionOf(first)
    };
    els.forEach((el, i) => {
      el.setAttribute('data-gh-option', String(i));
      const optionLabel = labelFor(el) || el.value || ('Option ' + (i + 1));
      field.options.push({
        label: optionLabel,
        value: optionLabel,
        selector: '[data-gh-option="' + i + '"]'
      });
    });
    out.push(field);
  }
  return JSON.stringify(out);
}`

const discoverButtonsJS = `() => {
  document.querySelectorAll('[data-gh-button]').forEach(e => e.removeAttribute('data-gh-button'));
  const out = [];
  for (const el of document.querySelectorAll('button, input[type=submit], a[role=button]')) {
    const text = ((el.innerText || el.value || '').replace(/\s+/g, ' ')).trim();
    if (!text) continue;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) continue;
    if (el.disabled) continue;
    const idx = out.length;
    el.setAttribute('data-gh-button', String(idx));
    out.push({
      label: text,
      selector: '[data-gh-button="' + idx + '"]',
      primary: /apply|submit|send|continue|next|save/i.test(text) && !/back|cancel|autofill|apply with/i.test(text)
    });
  }
  return JSON.stringify(out);
}`

// DiscoverFields returns the visible form controls in document order.
func (s *Session) DiscoverFields() ([]Field, error) {
	raw, err := s.page.Evaluate(discoverFieldsJS)
	if err != nil {
		return nil, err
	}
	text, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("form discovery returned %T", raw)
	}
	var fields []Field
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

// DiscoverButtons returns visible buttons with stable selectors.
func (s *Session) DiscoverButtons() ([]Button, error) {
	raw, err := s.page.Evaluate(discoverButtonsJS)
	if err != nil {
		return nil, err
	}
	text, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("button discovery returned %T", raw)
	}
	var buttons []Button
	if err := json.Unmarshal([]byte(text), &buttons); err != nil {
		return nil, err
	}
	return buttons, nil
}

// Fill writes values into fields. Fields not present in values are left
// untouched. Text fields present with an empty value are cleared.
func (s *Session) Fill(fields []Field, values map[string]string) error {
	for _, field := range fields {
		value, present := values[field.Key]
		if !present {
			continue
		}
		value = strings.TrimSpace(value)
		switch field.Type {
		case "file":
			continue
		case "radio":
			if value == "" {
				continue
			}
			chosen := ""
			for _, opt := range field.Options {
				if strings.EqualFold(strings.TrimSpace(opt.Label), value) || strings.EqualFold(strings.TrimSpace(opt.Value), value) {
					chosen = opt.Selector
					break
				}
			}
			if chosen != "" {
				if err := s.page.Click(chosen); err != nil {
					return fmt.Errorf("select %s: %w", field.Label, err)
				}
			}
		case "checkbox":
			switch strings.ToLower(value) {
			case "yes", "true", "1", "on", "checked":
				if err := s.page.Check(field.Selector); err != nil {
					return fmt.Errorf("check %s: %w", field.Label, err)
				}
			case "no", "false", "0", "off", "unchecked":
				if err := s.page.Uncheck(field.Selector); err != nil {
					return fmt.Errorf("uncheck %s: %w", field.Label, err)
				}
			}
		case "select":
			if value == "" {
				continue
			}
			var labelMatch, valueMatch string
			for _, opt := range field.Options {
				if strings.EqualFold(strings.TrimSpace(opt.Value), value) {
					valueMatch = opt.Value
				}
				if strings.EqualFold(strings.TrimSpace(opt.Label), value) {
					labelMatch = opt.Label
				}
			}
			switch {
			case valueMatch != "":
				values := []string{valueMatch}
				if _, err := s.page.SelectOption(field.Selector, playwright.SelectOptionValues{Values: &values}); err != nil {
					return fmt.Errorf("select %s: %w", field.Label, err)
				}
			case labelMatch != "":
				labels := []string{labelMatch}
				if _, err := s.page.SelectOption(field.Selector, playwright.SelectOptionValues{Labels: &labels}); err != nil {
					return fmt.Errorf("select %s: %w", field.Label, err)
				}
			default:
				return fmt.Errorf("no option %q in %s", value, field.Label)
			}
		case "combobox":
			if value == "" {
				continue
			}
			if err := s.page.Fill(field.Selector, value); err != nil {
				return fmt.Errorf("fill %s: %w", field.Label, err)
			}
			s.page.WaitForTimeout(400)
			_ = s.page.Keyboard().Press("ArrowDown")
			_ = s.page.Keyboard().Press("Enter")
		default:
			if err := s.page.Fill(field.Selector, value); err != nil {
				return fmt.Errorf("fill %s: %w", field.Label, err)
			}
		}
	}
	return nil
}

// SetOneShotFile answers the next native file chooser with the given file.
// Some ATS upload buttons open the operating system chooser instead of a DOM
// file input.
func (s *Session) SetOneShotFile(name, mime string, data []byte) {
	if len(data) == 0 {
		return
	}
	s.chooserOnce.Do(func() {
		var once sync.Once
		s.page.OnFileChooser(func(chooser playwright.FileChooser) {
			once.Do(func() {
				_ = chooser.SetFiles([]playwright.InputFile{{
					Name:     name,
					MimeType: mime,
					Buffer:   data,
				}})
			})
		})
	})
}

// UploadFile attaches bytes to one file input.
func (s *Session) UploadFile(field Field, name string, mime string, data []byte) error {
	return s.page.SetInputFiles(field.Selector, []playwright.InputFile{{
		Name:     name,
		MimeType: mime,
		Buffer:   data,
	}})
}

// Click clicks a selector.
func (s *Session) Click(selector string) error {
	return s.page.Click(selector)
}

// Text returns the inner text of a selector.
func (s *Session) Text(selector string) (string, error) {
	return s.page.InnerText(selector)
}

// HasSelector reports whether the page currently contains a selector.
func (s *Session) HasSelector(selector string) bool {
	el, err := s.page.QuerySelector(selector)
	return err == nil && el != nil
}

// WaitForSelector waits for a selector to be attached.
func (s *Session) WaitForSelector(selector string, timeoutMS int) error {
	_, err := s.page.WaitForSelector(selector, playwright.PageWaitForSelectorOptions{
		Timeout: playwright.Float(float64(timeoutMS)),
	})
	return err
}

// SubmitButton picks the most likely primary submit or continue button.
func SubmitButton(buttons []Button) (Button, bool) {
	for _, want := range []string{"submit application", "send application", "submit", "save and continue", "continue", "next", "apply"} {
		for _, b := range buttons {
			if strings.EqualFold(strings.TrimSpace(b.Label), want) {
				return b, true
			}
		}
	}
	for _, b := range buttons {
		if b.Primary {
			return b, true
		}
	}
	return Button{}, false
}
