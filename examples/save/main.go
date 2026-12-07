// Command save saves a day to a file, and reads it again without the unit.
//
//	go run ./save 2026-11-06 day.ndjson.gz
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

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
	saved, err := yard.Save(ctx, path, &pdiggeroutdoors.SaveOptions{Day: pdiggeroutdoors.When(day)})
	if err != nil {
		return err
	}
	fmt.Println(saved.Describe())
	replay, err := pdiggeroutdoors.OpenReplay(ctx, path, nil)
	if err != nil {
		return err
	}
	summary, err := replay.Summary()
	if err != nil {
		return err
	}
	fmt.Println(summary.Describe())
	return nil
}
