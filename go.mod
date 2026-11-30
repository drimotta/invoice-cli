module software.drimotta.dev/invoice-cli

go 1.27.4

require software.drimotta.dev/libinvoice v0.0.0

require github.com/gpdf-dev/gpdf v1.0.19 // indirect

// libinvoice is a sibling checkout, not a published module.
replace software.drimotta.dev/libinvoice => ../libinvoice
