package main

import (
	"context"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, 50, 15))
	said := extest.Run(t, func() error { return run(context.Background(), "cam-a") })
	extest.Says(t, said, "06:57:00 v12 Semi + trailer(s)", "06:57:04 v12 Semi + trailer(s), p3 Person")
}
