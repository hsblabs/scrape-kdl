package executor

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/hsblabs/scrape-kdl/internal/dom"
)

func TestConcurrentPreparedExtractionReadsStoredSelectors(t *testing.T) {
	extractor := compileHTTPRuntimeSpec(t, "https://example.invalid/")
	prepared, err := Prepare(extractor)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.selectors) == 0 {
		t.Fatal("Prepare stored no selectors")
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := prepared.ExecuteHTML(context.Background(), `<h1>ok</h1>`, Options{})
			if err != nil {
				errs <- err
				return
			}
			if result.Value["title"] != "ok" {
				errs <- fmt.Errorf("title = %#v", result.Value["title"])
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestConcurrentUnpreparedSelectorDoesNotWriteSharedPlan(t *testing.T) {
	extractor := compileHTTPRuntimeSpec(t, "https://example.invalid/")
	prepared, err := Prepare(extractor)
	if err != nil {
		t.Fatal(err)
	}
	prepared.selectors = map[string]dom.Selector{}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := prepared.ExecuteHTML(context.Background(), `<h1>ok</h1>`, Options{})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		var execution *ExecutionError
		if !errors.As(err, &execution) || execution.Code != "E_IR_INVALID" {
			t.Errorf("error = %v, want E_IR_INVALID", err)
		}
	}
	if len(prepared.selectors) != 0 {
		t.Errorf("shared selectors grew to %d entries", len(prepared.selectors))
	}
}
