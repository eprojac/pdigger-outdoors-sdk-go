// Command watch prints what is at a place, whenever it changes.
//
//	go run ./watch weighbridge
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt) // Ctrl-C ends it
	defer stop()
	if err := run(ctx, os.Args[1]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, place string) error {
	yard, err := pdiggeroutdoors.NewYard("", nil)
	if err != nil {
		return err
	}
	defer yard.Close()
	shown := ""
	for now, err := range yard.Watch(ctx, &pdiggeroutdoors.NowOptions{Place: place}) {
		if err != nil {
			return err
		}
		text := now.Describe()
		_, objects, _ := strings.Cut(text, "\n") // the first line is the time
		if objects != shown {
			shown = objects
			fmt.Println(text)
		}
	}
	return nil
}
