package client

import "fmt"

func ExampleFunctionError() {
	err := &FunctionError{Status: "INVALID_ID", Reason: "no such session"}
	fmt.Println(err)
	// Output: function invocation error: INVALID_ID: no such session
}

func ExampleFunctionError_Error() {
	err := &FunctionError{Status: "FAILED", Reason: "unsupported function"}
	fmt.Println(err.Error())
	// Output: function invocation error: FAILED: unsupported function
}
