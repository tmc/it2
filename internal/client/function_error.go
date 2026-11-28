package client

import "fmt"

// FunctionError is an error returned by an iTerm2 function invocation.
// Reason is server-supplied text and may contain invocation arguments.
type FunctionError struct {
	Status string
	Reason string
}

func (e *FunctionError) Error() string {
	return fmt.Sprintf("function invocation error: %s: %s", e.Status, e.Reason)
}
