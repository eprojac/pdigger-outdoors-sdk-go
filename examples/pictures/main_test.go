package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, -1, 15))
	said := extest.Run(t, func() error { return run(context.Background(), "pictures") })
	extest.Says(t, said, "picture of weighbridge-V000022 (as it came)", "weighbridge-V000026 has no picture")
}
