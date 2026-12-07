package myprogram_test

import (
	"context"
	"slices"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/myprogram"
	"github.com/eprojac/pdigger-outdoors-sdk-go/outdoorstest"
)

func TestTrucksThatLeftLoaded(t *testing.T) {
	fake := outdoorstest.New(nil)
	loaded := outdoorstest.With{"time": "2026-12-03T05:34:02.000Z", "seen": true,
		"load": outdoorstest.With{"state": "loaded", "band": []int{75, 100}}}
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000001", outdoorstest.With{"left": loaded}))
	fake.CloseVisit(outdoorstest.MakeVisit("weighbridge-V000002", nil))
	fake.Fail("listVisits", outdoorstest.Failure{}) // the unit is starting: the SDK tries again
	yard, err := pdiggeroutdoors.NewYard("http://fake", fake.Options())
	if err != nil {
		t.Fatal(err)
	}
	ids, err := myprogram.TrucksThatLeftLoaded(context.Background(), yard)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids, []string{"weighbridge-V000001"}) {
		t.Error(ids)
	}
	if len(fake.Time.Slept()) != 1 { // it waited once (and the test did not have to)
		t.Error(fake.Time.Slept())
	}
}
