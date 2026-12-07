package main

import (
	"context"
	"encoding/csv"
	"os"
	"slices"
	"testing"

	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/extest"
)

func TestRun(t *testing.T) {
	extest.InYard(t)
	extest.Use(t, extest.Unit(t, -1, 0))
	said := extest.Run(t, func() error { return run(context.Background(), "2026-12-03", "x.csv") })
	extest.Says(t, said, "12 visits in x.csv")
	file, err := os.Open("x.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 13 || !slices.Equal(rows[0], columns) {
		t.Fatal(rows)
	}
	want := []string{"weighbridge-V000017", "weighbridge", "semi-trailer", "2026-12-03T05:31:20.250Z",
		"2026-12-03T05:34:02.050Z", "161.8", "50-75 % full", "empty", "unloaded_here", "true"}
	if !slices.ContainsFunc(rows, func(row []string) bool { return slices.Equal(row, want) }) {
		t.Error(rows)
	}
}
