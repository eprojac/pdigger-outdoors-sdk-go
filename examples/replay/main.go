// Command replay prints what a saved file tells.
//
//	go run ./replay yard.ndjson.gz
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	if err := run(context.Background(), os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, path string) error {
	replay, err := pdiggeroutdoors.OpenReplay(ctx, path, nil)
	if err != nil {
		return err
	}
	fmt.Println(replay.Describe())
	summary, err := replay.Summary()
	if err != nil {
		return err
	}
	fmt.Println(summary.Describe())
	places, err := replay.Places(ctx)
	if err != nil {
		return err
	}
	for _, place := range places {
		now, err := replay.Now(ctx, &pdiggeroutdoors.NowOptions{Place: place.ID})
		if err != nil {
			return err
		}
		fmt.Println(now.Describe())
	}
	return nil
}
