// Command historytocsv writes the visits of a day as a table.
//
//	go run ./historytocsv 2026-11-06 visits.csv
package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"os"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

var columns = []string{"id", "place", "noun", "start", "end", "duration_s", "load_came", "load_left", "load_change",
	"complete"}

func main() {
	if err := run(context.Background(), os.Args[1], os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, day, path string) error {
	yard, err := pdiggeroutdoors.NewYard("", nil)
	if err != nil {
		return err
	}
	defer yard.Close()
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Day: pdiggeroutdoors.When(day)})
	if err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	table := csv.NewWriter(file)
	table.Write(columns)
	for _, report := range visits {
		row := report.ToMap()
		cells := make([]string, len(columns))
		for i, column := range columns {
			if row[column] != nil { // nil is what is not known: an empty cell
				cells[i] = fmt.Sprint(row[column])
			}
		}
		table.Write(cells)
	}
	table.Flush()
	if err := table.Error(); err != nil {
		return err
	}
	fmt.Printf("%d visits in %s\n", len(visits), path)
	return file.Close()
}
