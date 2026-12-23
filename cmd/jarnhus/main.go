package main

import (
	"os"

	"github.com/thomas666-beast/jarnhus/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
