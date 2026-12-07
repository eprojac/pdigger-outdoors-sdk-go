// Package myprogram stands for a program of yours: its test (myprogram_test.go) shows how to test it without a unit.
package myprogram

import (
	"context"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

// TrucksThatLeftLoaded are the semi-trailers of the last two hours that were not empty when they left.
func TrucksThatLeftLoaded(ctx context.Context, yard *pdiggeroutdoors.Yard) ([]string, error) {
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "2h", Type: "semi_trailer"})
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, report := range visits {
		if load := report.LoadLeft(); load != nil && *load != "empty" {
			ids = append(ids, report.ID())
		}
	}
	return ids, nil
}
