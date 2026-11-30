# invoice-cli

The `invoice` command: writes an invoice PDF from a params JSON, with
[libinvoice](../libinvoice). The same params always give the same PDF.

```bash
invoice < params.json > invoice.pdf   # stdin to stdout
invoice -w < params.json              # writes invoice-<number>.pdf
invoice -w params.json                # the same, reading the file
invoice -languages                    # en-US, es-LA, pt-BR
```

## Params

libinvoice's params (see `cmd/invoice/testdata/params.json`), plus:

- `language`: `en-US` (the default), `pt-BR` or `es-LA`, usually the payer's.
- `currency`: an ISO code (`"BRL"`, `"USD"`, `"EUR"`), or an object
  `{"symbol", "grouper", "group_size", "decimal_separator", "decimal_size"}`.
  When it is left out, `CURRENCY_SYMBOL`, `CURRENCY_GROUPER`,
  `CURRENCY_GROUP_SIZE`, `CURRENCY_DECIMAL_SEPARATOR` and
  `CURRENCY_DECIMAL_SIZE` are read from the environment, then from `./.env`;
  with none of them, it is USD. The grouper and the decimal separator are one
  character each. Amounts are written as invoice-cli.md says: the symbol, then
  the grouped amount (`BRL12.345,67`, `USD12,345.67`, `JPY12345`).

Unknown fields are refused, so a typo never goes unnoticed.

## Exit codes

- 0: the PDF was written.
- 1: a file could not be read or written.
- 2: bad params. Every problem is listed by its field. With `-json-errors`,
  stderr is `{"error": {"code": "invalid", "message", "problems": [{"field",
  "message"}]}}` (or `"code": "input"` for malformed JSON); this is what the
  server reads. Nothing is written on an error.

## Building

`go build ./cmd/invoice` needs `../libinvoice` next to this checkout. `make
linux` cross-compiles the static binary for the Debian 12 server into
`dist/linux-amd64/invoice`.

## Tests

```bash
make test
```

The checks of the PDF text use `pdftotext` (poppler) and skip themselves
when it is missing.

## License

GPL-3.0-only. See `LICENSE`.
