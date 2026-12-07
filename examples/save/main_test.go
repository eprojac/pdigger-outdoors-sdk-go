package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, -1, 15))
	said := extest.Run(t, func() error { return run(context.Background(), "2026-10-27", "x.ndjson.gz") })
	extest.Says(t, said, "saved ", "4 visits (4 vehicles)")
}
