// Code generated from docs/tutorials/00-start-here.md. DO NOT EDIT.

package starthere

import (
	"context"
	"errors"
	"fmt"
	"testing"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/examples/internal/pages"
)

func TestPage(t *testing.T) { pages.Run(t, "docs/tutorials/00-start-here.md", page) }

func page(step func(int)) {
	ctx := context.Background()
	yard := must(pdiggeroutdoors.NewYard("", nil))
	defer yard.Close()
	step(0)
	main0()
	step(1)
	_, err := yard.Visit(ctx, "weighbridge-V999999")
	var e *pdiggeroutdoors.Error
	if errors.As(err, &e) {
		fmt.Println(e.Code)
		fmt.Println(e)
	}
}
