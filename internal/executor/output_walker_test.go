package executor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/hsblabs/scrape-kdl/internal/ir"
	"github.com/hsblabs/scrape-kdl/internal/typesys"
)

func TestOutputWalkerCancellation(t *testing.T) {
	canceled := &ExecutionError{Code: "E_EXECUTION_CANCELED", Message: "stop"}
	for _, source := range []string{"read", "transform"} {
		for _, policy := range []string{"null", "warn", "default"} {
			t.Run(source+"/"+policy, func(t *testing.T) {
				var readErr, transformErr error
				if source == "read" {
					readErr = canceled
				} else {
					transformErr = canceled
				}
				warnings := []Warning{}
				partial := false
				walker := &outputWalker[walkerScope]{
					ctx:        context.Background(),
					reader:     walkerStub{readErr: readErr},
					transforms: transformStub{err: transformErr},
					warnings:   &warnings,
					partial:    &partial,
				}
				_, err := walker.executeObject(walkerScope{}, outputObject(policy), "output")
				var execution *ExecutionError
				if !errors.As(err, &execution) || execution.Code != "E_EXECUTION_CANCELED" {
					t.Fatalf("error = %#v", err)
				}
				if partial || len(warnings) != 0 {
					t.Fatalf("partial = %v, warnings = %#v", partial, warnings)
				}
			})
		}
	}
}

func TestOutputWalkerNullRecoversOtherFieldError(t *testing.T) {
	warnings := []Warning{}
	partial := false
	walker := &outputWalker[walkerScope]{
		ctx:        context.Background(),
		reader:     walkerStub{readErr: &ExecutionError{Code: "E_TRANSFORM", Message: "bad"}},
		transforms: transformStub{},
		warnings:   &warnings,
		partial:    &partial,
	}
	result, err := walker.executeObject(walkerScope{}, outputObject("null"), "output")
	if err != nil || result["value"] != nil || !partial || len(warnings) != 0 {
		t.Fatalf("result = %#v, error = %v, partial = %v, warnings = %#v", result, err, partial, warnings)
	}
}

func outputObject(policy string) ir.OutputObject {
	fallback := json.RawMessage(`"fallback"`)
	return ir.OutputObject{
		Kind: "object",
		Members: []ir.OutputMember{ir.Field{
			Kind:           "field",
			Name:           "value",
			SuccessfulType: typesys.Primitive("string"),
			OnError:        policy,
			Default:        &fallback,
		}},
	}
}

type walkerScope struct{}

type walkerStub struct {
	readErr error
}

func (s walkerStub) readOutputField(walkerScope, ir.Field, string) (any, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	return "value", nil
}

func (walkerStub) queryOutputRows(walkerScope, ir.Collection, string) ([]walkerScope, error) {
	return nil, nil
}

type transformStub struct {
	err error
}

func (s transformStub) applyCalls(value any, _ []ir.TransformCall, _ string) (any, error) {
	if s.err != nil {
		return nil, s.err
	}
	return value, nil
}
