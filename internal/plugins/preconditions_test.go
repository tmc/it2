package plugins

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestExecPreConditionCheckerSeparatesStderr(t *testing.T) {
	t.Setenv("IT2_PRECONDITION_HELPER", "success")
	checker := NewExecPreConditionChecker(os.Args[0])
	result, err := checker.Check(context.Background(), []string{"-test.run=TestPreconditionHelperProcess"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Success {
		t.Fatalf("Success = false, message %q", result.Message)
	}
	if strings.Contains(result.Message, "warning") {
		t.Fatalf("Message = %q, want stderr excluded", result.Message)
	}
}

func TestExecPreConditionCheckerReportsStderrOnFailure(t *testing.T) {
	t.Setenv("IT2_PRECONDITION_HELPER", "failure")
	checker := NewExecPreConditionChecker(os.Args[0])
	result, err := checker.Check(context.Background(), []string{"-test.run=TestPreconditionHelperProcess"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Success {
		t.Fatal("Success = true, want false")
	}
	if !strings.Contains(result.Message, "failure detail") {
		t.Fatalf("Message = %q, want stderr detail", result.Message)
	}
}

func TestPreconditionHelperProcess(t *testing.T) {
	switch os.Getenv("IT2_PRECONDITION_HELPER") {
	case "success":
		fmt.Fprint(os.Stdout, "true")
		fmt.Fprint(os.Stderr, "warning detail")
		os.Exit(0)
	case "failure":
		fmt.Fprint(os.Stderr, "failure detail")
		os.Exit(2)
	}
}
