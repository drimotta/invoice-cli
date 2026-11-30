// SPDX-License-Identifier: GPL-3.0-only

// Command invoice writes an invoice PDF from a params JSON.
//
//	invoice < params.json > invoice.pdf
//	invoice -w < params.json      writes invoice-<number>.pdf
//	invoice -w params.json        the same, reading the file
//
// The params are libinvoice's, plus "language" (en-US, pt-BR, es-LA) and
// "currency": an ISO code ("BRL"), a currency object, or left out to use
// CURRENCY_* from the environment or ./.env, else USD.
//
// Exit codes: 0 written, 1 a file could not be read or written, 2 bad
// params (with -json-errors, the problems go to stderr as JSON).
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	invoice "software.drimotta.dev/libinvoice"
)

func main() {
	wd, _ := os.Getwd()
	os.Exit(run(os.Args[1:], os.Getenv, wd, os.Stdin, os.Stdout, os.Stderr))
}

// request is what the command reads: the invoice and how to write it.
type request struct {
	invoice.Params
	Language string          `json:"language"`
	Currency json.RawMessage `json:"currency"`
}

// usageError is bad input: exit code 2.
type usageError struct{ error }

func run(args []string, getenv func(string) string, dir string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("invoice", flag.ContinueOnError)
	flags.SetOutput(stderr)
	write := flags.Bool("w", false, "write invoice-<number>.pdf instead of printing the PDF")
	jsonErrors := flags.Bool("json-errors", false, "report bad params as JSON on stderr")
	languages := flags.Bool("languages", false, "list the invoice languages and quit")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *languages {
		fmt.Fprintln(stdout, strings.Join(invoice.Languages(), "\n"))
		return 0
	}
	fail := func(err error) int {
		var v *invoice.ValidationError
		var u usageError
		switch {
		case errors.As(err, &v):
			report(stderr, *jsonErrors, v)
			return 2
		case errors.As(err, &u):
			if *jsonErrors {
				json.NewEncoder(stderr).Encode(map[string]any{"error": map[string]any{"code": "input", "message": err.Error()}})
			} else {
				fmt.Fprintln(stderr, "invoice:", err)
			}
			return 2
		default:
			fmt.Fprintln(stderr, "invoice:", err)
			return 1
		}
	}

	if flags.NArg() > 1 {
		return fail(usageError{errors.New("at most one params file")})
	}
	input := stdin
	if flags.NArg() == 1 {
		f, err := os.Open(inDir(dir, flags.Arg(0)))
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		input = f
	}
	req, err := decode(input)
	if err != nil {
		return fail(err)
	}
	opts, err := options(req, getenv, dir)
	if err != nil {
		return fail(err)
	}
	// Rendered in memory first, so bad params never leave a partial file.
	var pdf bytes.Buffer
	if err := invoice.Render(&pdf, req.Params, opts...); err != nil {
		return fail(err)
	}
	if !*write {
		if _, err := stdout.Write(pdf.Bytes()); err != nil {
			return fail(err)
		}
		return 0
	}
	name := "invoice-" + safeName(req.Number) + ".pdf"
	if err := os.WriteFile(inDir(dir, name), pdf.Bytes(), 0o644); err != nil {
		return fail(err)
	}
	fmt.Fprintln(stderr, "wrote", name)
	return 0
}

func inDir(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

func decode(r io.Reader) (request, error) {
	var req request
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil {
		return req, usageError{fmt.Errorf("bad params: %w", err)}
	}
	return req, nil
}

func options(req request, getenv func(string) string, dir string) ([]invoice.Option, error) {
	var opts []invoice.Option
	if req.Language != "" {
		if !slices.Contains(invoice.Languages(), req.Language) {
			return nil, usageError{fmt.Errorf("unknown language %q; use one of %s",
				req.Language, strings.Join(invoice.Languages(), ", "))}
		}
		opts = append(opts, invoice.WithLabels(invoice.LabelsFor(req.Language)))
	}
	c, err := currency(req.Currency, getenv, dir)
	if err != nil {
		return nil, err
	}
	return append(opts, invoice.WithCurrency(c)), nil
}

// currency is the params' currency, else CURRENCY_* from the environment
// or .env, else USD.
func currency(raw json.RawMessage, getenv func(string) string, dir string) (invoice.Currency, error) {
	if len(raw) > 0 && string(raw) != "null" {
		var code string
		if json.Unmarshal(raw, &code) == nil {
			c, ok := invoice.CurrencyByCode(code)
			if !ok {
				return c, usageError{fmt.Errorf("unknown currency %q", code)}
			}
			return c, nil
		}
		var c invoice.Currency
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return c, usageError{fmt.Errorf("currency: %w", err)}
		}
		return c, oneCharacter(map[string]string{"currency.grouper": c.Grouper,
			"currency.decimal_separator": c.DecimalSeparator})
	}
	env, err := dotenv(filepath.Join(dir, ".env"))
	if err != nil {
		return invoice.Currency{}, err
	}
	get := func(k string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return env[k]
	}
	if get("CURRENCY_SYMBOL") == "" {
		return invoice.USD, nil
	}
	number := func(k string) (int, error) {
		if get(k) == "" {
			return 0, nil
		}
		n, err := strconv.Atoi(get(k))
		if err != nil || n < 0 {
			return 0, usageError{fmt.Errorf("%s must be a whole number, got %q", k, get(k))}
		}
		return n, nil
	}
	groupSize, err := number("CURRENCY_GROUP_SIZE")
	if err != nil {
		return invoice.Currency{}, err
	}
	decimalSize, err := number("CURRENCY_DECIMAL_SIZE")
	if err != nil {
		return invoice.Currency{}, err
	}
	if err := oneCharacter(map[string]string{"CURRENCY_GROUPER": get("CURRENCY_GROUPER"),
		"CURRENCY_DECIMAL_SEPARATOR": get("CURRENCY_DECIMAL_SEPARATOR")}); err != nil {
		return invoice.Currency{}, err
	}
	return invoice.Currency{
		Symbol:           get("CURRENCY_SYMBOL"),
		Grouper:          get("CURRENCY_GROUPER"),
		GroupSize:        groupSize,
		DecimalSeparator: get("CURRENCY_DECIMAL_SEPARATOR"),
		DecimalSize:      decimalSize,
	}, nil
}

// oneCharacter checks that each value is at most one character, as
// invoice-cli.md has the grouper and the decimal separator.
func oneCharacter(values map[string]string) error {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if utf8.RuneCountInString(values[name]) > 1 {
			return usageError{fmt.Errorf("%s must be one character, got %q", name, values[name])}
		}
	}
	return nil
}

// dotenv reads KEY=value lines; values may be quoted. A missing file is
// empty.
func dotenv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	env := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		env[strings.TrimSpace(strings.TrimPrefix(k, "export "))] = v
	}
	return env, s.Err()
}

var unsafeChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// safeName keeps a file name inside the directory whatever the number is.
func safeName(number string) string {
	return unsafeChars.ReplaceAllString(number, "-")
}

func report(w io.Writer, asJSON bool, v *invoice.ValidationError) {
	if asJSON {
		problems := make([]map[string]string, len(v.Problems))
		for i, p := range v.Problems {
			problems[i] = map[string]string{"field": p.Field, "message": p.Message}
		}
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
			"code": "invalid", "message": v.Error(), "problems": problems,
		}})
		return
	}
	fmt.Fprintln(w, "invoice: invalid params:")
	for _, p := range v.Problems {
		fmt.Fprintf(w, "  %s: %s\n", p.Field, p.Message)
	}
}
