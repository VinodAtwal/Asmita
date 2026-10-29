package ui

import (
	"bytes"
	"fmt"
	"html/template"
)

// RenderPartial renders a named component partial (a-input, a-password, …)
// into template.HTML so a page can compose it into a Field.Body. Before this
// the only way to fill Body was to inline raw markup (gallery_test.go:123).
// Same mechanics as Render: a Clone of the parsed base, written to a buffer,
// so an error returns before anything reaches the client.
func RenderPartial(name string, data any) (template.HTML, error) {
	if base.Lookup(name) == nil {
		return "", fmt.Errorf("ui: unknown partial %q", name)
	}
	t, err := base.Clone()
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}
