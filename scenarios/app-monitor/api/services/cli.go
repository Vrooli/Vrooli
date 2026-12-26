package services

import vroolicli "github.com/vrooli/vrooli-cli-go"

// cliClient is the shared typed Vrooli CLI client used by service-level
// scenario, host-inventory, diagnostic, and operator actions.
var cliClient = vroolicli.New()
