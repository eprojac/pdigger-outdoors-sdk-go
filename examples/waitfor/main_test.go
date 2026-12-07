package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, 50, 15))
	said := extest.Run(t, func() error { return run(context.Background()) })
	extest.Says(t, said, "weighbridge, 2026-12-03 06:57:00Z, live: 2 vehicles, 1 person", "on Scale")
}
