package main

import (
	"os"

	"github.com/nichidori/mobi/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
