// Package halt is how the test helpers stop a loop of the SDK: an error that is this one goes to the caller as it is. It
// is not taken for a broken connection, and nothing is tried again.
package halt

import "errors"

// Err stops what the SDK does.
var Err = errors.New("nothing is left to send")
