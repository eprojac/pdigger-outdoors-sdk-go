package main

import (
	"context"
	"strings"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.Use(t, extest.Unit(t, -1, 15))
	said := extest.Run(t, func() error { return run(context.Background(), nil) })
	extest.Says(t, said, "person weighbridge-P000004, 2026-12-03 06:12:00Z", "forklift weighbridge-V000026")
}

func TestRunForOnePlace(t *testing.T) {
	extest.Use(t, extest.Unit(t, 40, 0))
	said := extest.Run(t, func() error { return run(context.Background(), []string{"north-gate"}) })
	if strings.Contains(said, "weighbridge-") {
		t.Error(said)
	}
}
