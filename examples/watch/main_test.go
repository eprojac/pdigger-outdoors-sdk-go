package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, 50, 15))
	said := extest.Run(t, func() error { return run(context.Background(), "weighbridge") })
	extest.Says(t, said, "weighbridge, 2026-12-03 06:57:06Z, live: nothing there", "person weighbridge-P000005, standing for 50 s")
}
