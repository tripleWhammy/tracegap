// Command tracegap reports where trace context is lost at messaging hops, from OTLP files.
package main

import (
	"os"

	"github.com/tripleWhammy/tracegap/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
