// Package cli implements the mobi command line interface.
package cli

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/nichidori/mobi/internal/version"
)

const usage = `mobi is a command line tool.

Usage:
  mobi <command> [flags]

Commands:
  version   Print version information
  help      Print this help text

Flags:
  -h, -help   Print this help text
`

// Run executes the CLI with args (excluding the program name) and returns an
// exit code.
func Run(args []string) int {
	return run(args, os.Stdout, os.Stderr)
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("mobi", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }

	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	rest := flags.Args()
	if len(rest) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}

	switch rest[0] {
	case "help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintf(stdout, "mobi %s (commit %s, built %s)\n", version.Version, version.Commit, version.Date)
		return 0
	default:
		fmt.Fprintf(stderr, "mobi: unknown command %q\n\n", rest[0])
		fmt.Fprint(stderr, usage)
		return 2
	}
}
