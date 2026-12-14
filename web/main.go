package main

import (
	"context"
	"fmt"
	"os"
)

func main() {
	if err := shell().Render(context.Background(), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
