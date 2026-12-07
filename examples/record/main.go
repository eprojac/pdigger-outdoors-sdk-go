// Command record records the live messages for some time (advanced mode).
//
//	go run ./record live.ndjson.gz 1m
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	long, err := time.ParseDuration(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	if err := run(context.Background(), os.Args[1], long); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, path string, long time.Duration) error {
	unit, err := pdiggeroutdoors.NewClient("", nil)
	if err != nil {
		return err
	}
	defer unit.Close()
	saved, err := unit.Record(ctx, path, &pdiggeroutdoors.RecordOptions{Duration: long})
	if err != nil {
		return err
	}
	fmt.Println(saved.Describe())
	return nil
}
