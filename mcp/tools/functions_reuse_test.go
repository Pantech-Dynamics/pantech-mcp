package tools

import (
	"reflect"
	"testing"
)

func TestDeployFunctionReuseAndKeepChecks(t *testing.T) {
	reuse := deployFunctionInput{FunctionID: "fn_1", Runtime: "nodejs22", ReuseCode: true,
		Environment: []functionEnvVar{{Name: "TOKEN", Secret: true, Keep: true}, {Name: "MODE", Value: "live"}}}
	if err := reuse.check(); err != nil {
		t.Fatalf("reuse with a kept secret: %v", err)
	}
	want := map[string]any{"runtime": "nodejs22", "reuse_code": true, "environment": reuse.Environment}
	if got := reuse.body(); !reflect.DeepEqual(got, want) {
		t.Fatalf("body %v, want %v", got, want)
	}
	for name, in := range map[string]deployFunctionInput{
		"reuse and code":       {FunctionID: "fn_1", Runtime: "nodejs22", ReuseCode: true, Filename: "index.mjs", Content: "x"},
		"no code, no reuse":    {FunctionID: "fn_1", Runtime: "nodejs22"},
		"keep a plain var":     {FunctionID: "fn_1", Runtime: "nodejs22", ReuseCode: true, Environment: []functionEnvVar{{Name: "A", Keep: true}}},
		"keep with a value":    {FunctionID: "fn_1", Runtime: "nodejs22", ReuseCode: true, Environment: []functionEnvVar{{Name: "A", Value: "x", Secret: true, Keep: true}}},
		"secret with no value": {FunctionID: "fn_1", Runtime: "nodejs22", ReuseCode: true, Environment: []functionEnvVar{{Name: "A", Secret: true}}},
	} {
		if err := in.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSetFunctionSecretsChecks(t *testing.T) {
	if err := (setFunctionSecretsInput{Secrets: []functionSecretValue{{Name: "STRIPE_KEY", Value: "x"}}}).check(); err != nil {
		t.Fatal(err)
	}
	big := make([]byte, 4<<10+1)
	for name, in := range map[string]setFunctionSecretsInput{
		"none":      {},
		"bad name":  {Secrets: []functionSecretValue{{Name: "1A", Value: "x"}}},
		"reserved":  {Secrets: []functionSecretValue{{Name: "PANTECH_X", Value: "x"}}},
		"twice":     {Secrets: []functionSecretValue{{Name: "A", Value: "x"}, {Name: "A", Value: "y"}}},
		"too large": {Secrets: []functionSecretValue{{Name: "A", Value: string(big)}}},
	} {
		if err := in.check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
