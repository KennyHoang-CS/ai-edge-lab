package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(runMain(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func runMain(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	inputFile := ""
	outputFile := ""

	fs := flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	fs.StringVar(&inputFile, "i", "", "input file (default: stdin)")
	fs.StringVar(&outputFile, "o", "", "output file (default: stdout)")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: go-event-dedup [-i input_file] [-o output_file]\n")
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, err)
		fs.Usage()
		return 1
	}

	var r io.Reader = stdin
	if inputFile != "" {
		f, err := os.Open(inputFile)
		if err != nil {
			fmt.Fprintf(stderr, "open input %s: %v\n", inputFile, err)
			return 1
		}
		defer f.Close()
		r = f
	}

	var w io.Writer = stdout
	if outputFile != "" {
		f, err := os.Create(outputFile)
		if err != nil {
			fmt.Fprintf(stderr, "create output %s: %v\n", outputFile, err)
			return 1
		}
		defer f.Close()
		w = f
	}

	lineErrors, err := run(r, w)
	if err != nil {
		fmt.Fprintf(stderr, "io error: %v\n", err)
		return 1
	}
	if lineErrors > 0 {
		return 1
	}
	return 0
}
