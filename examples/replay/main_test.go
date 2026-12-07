package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, -1, 15))
	said := extest.Run(t, func() error { return run(context.Background(), "yard.ndjson") })
	extest.Says(t, said, "recording of yard-unit (Yard unit)", "weighbridge, 2026-12-03 07:00:00Z, from history")
}
