package modules

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestTemplateFileUsesJinjaStringEscapes pins the semantics a .j2 file
// is rendered with, which are NOT the ones a playbook's own expressions
// use. Measured against real ansible-core 2.21.4 with one expression in
// two places: `{{ "x\ny" | length }}` is 4 inline and 3 in a file.
func TestTemplateFileUsesJinjaStringEscapes(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "t.j2")
	dest := filepath.Join(dir, "out")
	if err := os.WriteFile(src, []byte(`A={{ "x\ny" | length }}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := moduleTemplate(context.Background(), local(), map[string]any{
		"src": src, "dest": dest,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	// 3, not 4: in a FILE the \n is an escape, as plain Jinja2 reads it.
	if string(got) != "A=3" {
		t.Errorf("rendered %q, real ansible-core renders %q", got, "A=3")
	}
}

// And a Windows path in a .j2 fails, as it does in real Ansible — the
// same text inline is an ordinary string.
func TestTemplateFileRejectsAnInvalidEscape(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "t.j2")
	if err := os.WriteFile(src, []byte(`{{ "C:\Users" }}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := moduleTemplate(context.Background(), local(), map[string]any{
		"src": src, "dest": filepath.Join(dir, "out"),
	}); err == nil {
		t.Error("a .j2 with an invalid escape must fail, as it does in real Ansible")
	}
}

func renderTemplateString(t *testing.T, body string, vars map[string]any) (string, error) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "t.j2")
	dest := filepath.Join(dir, "out")
	if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"src": src, "dest": dest}
	if vars != nil {
		args["_vars"] = vars
	}
	if _, err := moduleTemplate(context.Background(), local(), args); err != nil {
		return "", err
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	return string(got), nil
}

func TestTemplateJinja2Header(t *testing.T) {
	// Expected strings measured with real ansible-core 2.21.5 / Jinja2:
	// the header line is consumed and the requested whitespace flags
	// apply to block tags.
	const tmpl = "#jinja2: lstrip_blocks:True, trim_blocks:True\nline1\n{% if enabled %}\nline2\n{% endif %}\n"
	got, err := renderTemplateString(t, tmpl, map[string]any{"enabled": true})
	if err != nil {
		t.Fatal(err)
	}
	if want := "line1\nline2\n"; got != want {
		t.Errorf("with header: got %q, want %q", got, want)
	}

	const disabled = "#jinja2: lstrip_blocks:False, trim_blocks:False\nline1\n  {% if enabled %}\nline2\n  {% endif %}\n"
	got, err = renderTemplateString(t, disabled, map[string]any{"enabled": true})
	if err != nil {
		t.Fatal(err)
	}
	if want := "line1\n  \nline2\n  \n"; got != want {
		t.Errorf("flags disabled: got %q, want %q", got, want)
	}

	// Header only: the directive itself must not reach the output.
	got, err = renderTemplateString(t, "#jinja2: lstrip_blocks:True\nhello\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := "hello\n"; got != want {
		t.Errorf("header-only template: got %q, want %q", got, want)
	}

	// Default trim_blocks is true in real's template action, with no
	// header present.
	got, err = renderTemplateString(t, "A\n{% if yes %}\nB\n{% endif %}\nC\n", map[string]any{"yes": true})
	if err != nil {
		t.Fatal(err)
	}
	if want := "A\nB\nC\n"; got != want {
		t.Errorf("default trim_blocks: got %q, want %q", got, want)
	}
}

func TestTemplateJinja2HeaderErrors(t *testing.T) {
	for name, tmpl := range map[string]string{
		"missing newline": "#jinja2: trim_blocks:True",
		"empty entry":     "#jinja2: trim_blocks:True,, lstrip_blocks:True\nx\n",
		"missing colon":   "#jinja2: trim_blocks\nx\n",
		"bad boolean":     "#jinja2: trim_blocks:maybe\nx\n",
		"unknown key":     "#jinja2: trim_blocks:True, nope:1\nx\n",
	} {
		if _, err := renderTemplateString(t, tmpl, nil); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
