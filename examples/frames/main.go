// Command frames prints what one camera sees, picture by picture: the last minute, then live (advanced mode).
//
//	go run ./frames cam-a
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

func run(ctx context.Context, stream string) error {
	unit, err := pdiggeroutdoors.NewClient("", nil)
	if err != nil {
		return err
	}
	defer unit.Close()
	options := &pdiggeroutdoors.FramesOptions{Since: "-1m", Every: pdiggeroutdoors.Ptr(1.0)}
	for frame, err := range unit.Streams.Frames(ctx, stream, options) {
		if err != nil {
			return err
		}
		seen := []string{}
		for _, o := range frame.Objects {
			seen = append(seen, o.ID+" "+pdiggeroutdoors.Or(o.Label, "object"))
		}
		if len(seen) == 0 {
			seen = []string{"nothing"}
		}
		fmt.Println(frame.Time.Format("15:04:05"), strings.Join(seen, ", "))
	}
	return nil
}
