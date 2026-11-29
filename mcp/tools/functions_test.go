package tools

import (
	"strings"
	"testing"
)

func TestDeployFunctionRuntimes(t *testing.T) {
	base := deployFunctionInput{FunctionID: "fn_1", Filename: "handler.go", Content: "package main"}
	for _, rt := range functionRuntimes {
		in := base
		in.Runtime = rt
		if err := in.check(); err != nil {
			t.Errorf("%s: %v", rt, err)
		}
	}
	for _, rt := range []string{"", "java21", "nodejs20", "python3.11"} {
		in := base
		in.Runtime = rt
		err := in.check()
		if err == nil || !strings.Contains(err.Error(), "go1.25") {
			t.Errorf("%q: want a refusal naming the runtimes, got %v", rt, err)
		}
	}
}
