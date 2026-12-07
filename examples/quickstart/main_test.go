package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, -1, 15))
	said := extest.Run(t, func() error { return run(context.Background()) })
	extest.Says(t, said, "weighbridge, 2026-12-03 07:00:00Z, live: 1 vehicle, 1 person", "still here")
}
