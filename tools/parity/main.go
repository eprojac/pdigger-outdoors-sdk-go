// Command parity prints what a recording says, on one page: the hub compares the four languages with it (SDK-DESIGN.md,
// 9.6).
//
//	go run ./parity describe <recording>
package main

import (
	"context"
	"fmt"
	"io"
	"os"

	pdiggeroutdoors "github.com/eprojac/pdigger-outdoors-sdk-go"
	"github.com/eprojac/pdigger-outdoors-sdk-go/internal/goldens"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, problems io.Writer) (status int) {
	if len(args) != 2 || args[0] != "describe" {
		fmt.Fprintln(problems, "usage: parity describe <recording>")
		return 2
	}
	page, err := goldens.Page(context.Background(), args[1])
	if e := pdiggeroutdoors.AsError(err); e != nil {
		fmt.Fprintf(out, "error %s\n", e.Code)
		return 1
	}
	if err == nil {
		_, err = io.WriteString(out, page)
	}
	if err != nil {
		fmt.Fprintln(problems, err)
		return 1
	}
	return 0
}
