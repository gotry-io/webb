package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/gotry-io/webb/internal/store"
)

// backUp copies a data directory into a file, or to standard output.
func backUp(ctx context.Context, c *call) error {
	data := c.flags.String("data", "", "the `directory` that the server keeps everything in")
	args, err := c.parse(1, 1)
	if err != nil {
		return err
	}
	if *data == "" {
		if *data, err = dataDirectory(c.env); err != nil {
			return err
		}
	}
	if args[0] != standardOutput {
		return store.Copy(ctx, *data, args[0])
	}
	// Beside the original there is room for it, and it is for the same user.
	place, err := os.MkdirTemp(*data, ".webb-backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(place)
	name := filepath.Join(place, "webb.db")
	if err := store.Copy(ctx, *data, name); err != nil {
		return err
	}
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(c.out, file)
	return errors.Join(err, file.Close())
}
