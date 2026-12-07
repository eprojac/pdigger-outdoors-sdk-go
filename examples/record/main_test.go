package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Quiet(extest.Unit(t, 66, 0)))
	start := time.Now()
	said := extest.Run(t, func() error { return run(context.Background(), "x.ndjson", 500*time.Millisecond) })
	if took := time.Since(start); took < 500*time.Millisecond {
		t.Error(took)
	}
	extest.Says(t, said, "saved 9 messages to x.ndjson (now 5, visit 4)\n")
	b, err := os.ReadFile("x.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "\n"); n != 10 {
		t.Errorf("%d lines", n)
	}
}
