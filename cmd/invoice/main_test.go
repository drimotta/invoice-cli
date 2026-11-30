// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type result struct {
	code           int
	stdout, stderr string
}

// call runs the command in dir with args, stdin and the given environment.
func call(t *testing.T, dir string, stdin string, env map[string]string, args ...string) result {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, env2(env), dir, strings.NewReader(stdin), &out, &errOut)
	return result{code, out.String(), errOut.String()}
}

func env2(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func params(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("testdata/params.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func withField(t *testing.T, field string, value any) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(params(t)), &m); err != nil {
		t.Fatal(err)
	}
	if value == nil {
		delete(m, field)
	} else {
		m[field] = value
	}
	data, _ := json.Marshal(m)
	return string(data)
}

func pdfText(t *testing.T, pdf []byte) string {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext (poppler) not installed")
	}
	path := filepath.Join(t.TempDir(), "x.pdf")
	os.WriteFile(path, pdf, 0o600)
	out, err := exec.Command("pdftotext", "-layout", path, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestStdinToStdout(t *testing.T) {
	r := call(t, t.TempDir(), params(t), nil)
	if r.code != 0 || !strings.HasPrefix(r.stdout, "%PDF-") {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	text := pdfText(t, []byte(r.stdout))
	if !strings.Contains(text, "FATURA") || !strings.Contains(text, "BRL18.000,00") {
		t.Errorf("language or currency not applied:\n%s", text)
	}
}

func TestTheSameParamsGiveTheSameBytes(t *testing.T) {
	a := call(t, t.TempDir(), params(t), nil)
	b := call(t, t.TempDir(), params(t), nil)
	if a.code != 0 || a.stdout != b.stdout {
		t.Fatal("output differs between runs")
	}
}

func TestWriteNamesTheFileAfterTheNumber(t *testing.T) {
	dir := t.TempDir()
	r := call(t, dir, params(t), nil, "-w")
	if r.code != 0 || r.stdout != "" {
		t.Fatalf("code %d, stdout %d bytes, stderr %q", r.code, len(r.stdout), r.stderr)
	}
	data, err := os.ReadFile(filepath.Join(dir, "invoice-2026-0042.pdf"))
	if err != nil || !bytes.HasPrefix(data, []byte("%PDF-")) {
		t.Fatalf("no PDF written: %v", err)
	}
	if !strings.Contains(r.stderr, "invoice-2026-0042.pdf") {
		t.Errorf("stderr %q", r.stderr)
	}
}

func TestReadsAParamsFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.json")
	os.WriteFile(path, []byte(params(t)), 0o600)
	r := call(t, dir, "", nil, "-w", "p.json")
	if r.code != 0 {
		t.Fatalf("code %d: %s", r.code, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "invoice-2026-0042.pdf")); err != nil {
		t.Fatal(err)
	}
	r = call(t, dir, "", nil, path)
	if r.code != 0 || !strings.HasPrefix(r.stdout, "%PDF-") {
		t.Fatalf("file to stdout: code %d: %s", r.code, r.stderr)
	}
}

func TestUnsafeCharactersInTheNumberStayOutOfTheFileName(t *testing.T) {
	dir := t.TempDir()
	r := call(t, dir, withField(t, "number", "../../etc/42 a"), nil, "-w")
	if r.code != 0 {
		t.Fatalf("code %d: %s", r.code, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "invoice-..-..-etc-42-a.pdf")); err != nil {
		entries, _ := os.ReadDir(dir)
		t.Fatalf("%v; dir has %v", err, entries)
	}
}

func TestCurrencyFromTheEnvFileWhenTheParamsHaveNone(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env"), []byte(
		"# test\nCURRENCY_SYMBOL=\"EUR \"\nCURRENCY_GROUPER=.\nCURRENCY_GROUP_SIZE=3\n"+
			"CURRENCY_DECIMAL_SEPARATOR=,\nCURRENCY_DECIMAL_SIZE=2\n"), 0o600)
	r := call(t, dir, withField(t, "currency", nil), nil)
	if r.code != 0 {
		t.Fatalf("code %d: %s", r.code, r.stderr)
	}
	if text := pdfText(t, []byte(r.stdout)); !strings.Contains(text, "EUR 18.000,00") {
		t.Errorf(".env currency not used:\n%s", text)
	}
	// The process environment wins over .env.
	r = call(t, dir, withField(t, "currency", nil), map[string]string{"CURRENCY_SYMBOL": "£"})
	if text := pdfText(t, []byte(r.stdout)); !strings.Contains(text, "£18.000,00") {
		t.Errorf("environment not used:\n%s", text)
	}
}

func TestDollarsWithoutAnyCurrency(t *testing.T) {
	r := call(t, t.TempDir(), withField(t, "currency", nil), nil)
	if text := pdfText(t, []byte(r.stdout)); !strings.Contains(text, "USD18,000.00") {
		t.Errorf("not USD:\n%s", text)
	}
}

func TestACurrencyObjectInTheParams(t *testing.T) {
	cur := map[string]any{"symbol": "CHF ", "grouper": "'", "group_size": 3, "decimal_separator": ".", "decimal_size": 2}
	r := call(t, t.TempDir(), withField(t, "currency", cur), nil)
	if text := pdfText(t, []byte(r.stdout)); !strings.Contains(text, "CHF 18'000.00") {
		t.Errorf("currency object not used:\n%s", text)
	}
}

func TestInvalidParamsListEveryProblemAndWriteNothing(t *testing.T) {
	dir := t.TempDir()
	bad := withField(t, "items", []any{map[string]any{"description": "", "unit_price_cents": 1, "quantity": 0}})
	r := call(t, dir, bad, nil, "-w")
	if r.code != 2 {
		t.Fatalf("code %d", r.code)
	}
	for _, want := range []string{"items[0].description: is required", "items[0].quantity: must be positive"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("missing %q in %q", want, r.stderr)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("wrote %v", entries)
	}
}

func TestJSONErrorsForTheServer(t *testing.T) {
	r := call(t, t.TempDir(), withField(t, "number", ""), nil, "-json-errors")
	if r.code != 2 || r.stdout != "" {
		t.Fatalf("code %d", r.code)
	}
	var body struct {
		Error struct {
			Code     string `json:"code"`
			Problems []struct{ Field, Message string }
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.stderr), &body); err != nil {
		t.Fatalf("%v: %q", err, r.stderr)
	}
	if body.Error.Code != "invalid" || body.Error.Problems[0].Field != "number" {
		t.Errorf("got %+v", body)
	}
}

func TestBadInput(t *testing.T) {
	cases := map[string]string{
		"not json":         "{",
		"unknown field":    withField(t, "colour", "red"),
		"unknown currency": withField(t, "currency", "XYZ"),
		"unknown language": withField(t, "language", "fr-FR"),
	}
	for name, input := range cases {
		r := call(t, t.TempDir(), input, nil)
		if r.code != 2 || r.stderr == "" {
			t.Errorf("%s: code %d, stderr %q", name, r.code, r.stderr)
		}
	}
	if r := call(t, t.TempDir(), "", nil, "missing.json"); r.code != 1 {
		t.Errorf("missing file: code %d", r.code)
	}
	if r := call(t, t.TempDir(), "", nil, "a.json", "b.json"); r.code != 2 {
		t.Errorf("two files: code %d", r.code)
	}
}

func TestLanguagesAreListed(t *testing.T) {
	r := call(t, t.TempDir(), "", nil, "-languages")
	if r.code != 0 || r.stdout != "en-US\nes-LA\npt-BR\n" {
		t.Errorf("code %d, %q", r.code, r.stdout)
	}
}

// invoice-cli.md makes the grouper and the decimal separator one character.
func TestGrouperAndDecimalSeparatorAreOneCharacter(t *testing.T) {
	cur := map[string]any{"symbol": "USD", "grouper": ",,", "group_size": 3, "decimal_separator": ".", "decimal_size": 2}
	r := call(t, t.TempDir(), withField(t, "currency", cur), nil)
	if r.code != 2 || !strings.Contains(r.stderr, "grouper") {
		t.Errorf("code %d, stderr %q", r.code, r.stderr)
	}
	r = call(t, t.TempDir(), withField(t, "currency", nil), map[string]string{"CURRENCY_SYMBOL": "BRL", "CURRENCY_DECIMAL_SEPARATOR": ",,"})
	if r.code != 2 || !strings.Contains(r.stderr, "CURRENCY_DECIMAL_SEPARATOR") {
		t.Errorf("code %d, stderr %q", r.code, r.stderr)
	}
}
