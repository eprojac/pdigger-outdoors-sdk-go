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
	extest.Says(t, said, "visit opened: forklift weighbridge-V000026", "visit updated: ")
}
