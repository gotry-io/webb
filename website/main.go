// Command website writes webb's website from the repository it is in
// (docs/design/website.md):
//
//	go -C website run . --output public
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	output := flag.String("output", "", "write the website into this `directory`")
	address := flag.String("address", "", "the `address` it will have, for what has to name it: the list of its pages for search engines")
	flag.Parse()
	if *output == "" || flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*output, *address); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(output, address string) error {
	files, err := build(os.DirFS(".."), address)
	if err != nil {
		return err
	}
	for name, text := range files {
		file := filepath.Join(output, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, text, 0o644); err != nil {
			return err
		}
	}
	return nil
}
