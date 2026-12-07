// Command pictures saves a picture of every vehicle of the last hour, as it came.
//
//	go run ./pictures [folder]
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
)

func main() {
	if err := run(context.Background(), append(os.Args[1:], "pictures")[0]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, folder string) error {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	yard, err := pdiggeroutdoors.NewYard("", nil)
	if err != nil {
		return err
	}
	defer yard.Close()
	visits, err := yard.Visits(ctx, &pdiggeroutdoors.VisitsOptions{Last: "1h"})
	if err != nil {
		return err
	}
	for _, report := range visits {
		picture, err := yard.Picture(ctx, &pdiggeroutdoors.PictureOptions{Visit: report.ID(), When: "arrived"})
		var refused *pdiggeroutdoors.Error
		if errors.As(err, &refused) && refused.Code == pdiggeroutdoors.CodeNoData {
			fmt.Println(report.ID(), "has no picture")
			continue
		}
		if err != nil {
			return err
		}
		if err := picture.Save(filepath.Join(folder, report.ID()+".jpg")); err != nil {
			return err
		}
		fmt.Println(picture.Describe())
	}
	return nil
}
