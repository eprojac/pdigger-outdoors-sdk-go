package main

import (
	"context"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

func TestSeveralPlaces(t *testing.T) {
	extest.Use(t, extest.Unit(t, -1, 0))
	said := extest.Run(t, func() error { return run(context.Background()) })
	extest.Says(t, said, "there is the place weighbridge\nthere is the place loading-yard\nthere is the place north-gate\n")
}

func TestOnePlace(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", nil))
	extest.Use(t, fake)
	said := extest.Run(t, func() error { return run(context.Background()) })
	extest.Says(t, said, "weighbridge, 2026-12-03 05:34:02Z, live: 1 vehicle\n")
}

func TestAUnitThatDoesNotAnswer(t *testing.T) {
	fake := outdoorstest.New(nil)
	fake.Disconnect("listPlaces", 4)
	extest.Use(t, fake)
	said := extest.Run(t, func() error { return run(context.Background()) })
	extest.Says(t, said, "the unit does not answer; try again later\n")
	fake.Fail("listPlaces", outdoorstest.Failure{Status: 403, Code: "forbidden"})
	said, err := extest.Output(t, func() error { return run(context.Background()) })
	if e := pdiggeroutdoors.AsError(err); e == nil || e.Code != pdiggeroutdoors.CodeForbidden || said != "" {
		t.Error(err, said)
	}
}
