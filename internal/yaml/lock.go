package yaml

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"adfile.dev/adfile"
	"go.yaml.in/yaml/v4"
)

// lockHeader opens a lock file, for whoever finds it.
const lockHeader = "# Written by adfile: the id on each platform of every object of the\n" +
	"# configuration. Keep it with the configuration, and do not edit it.\n"

// EncodeLock writes a lock to w, platforms and paths in order.
func EncodeLock(w io.Writer, lock adfile.Lock) error {
	root := mapping()
	for _, platform := range slices.Sorted(maps.Keys(lock)) {
		ids := mapping()
		for _, path := range slices.Sorted(maps.Keys(lock[platform])) {
			add(ids, path, stringNode(lock[platform][path]))
		}
		add(root, platform, ids)
	}
	if _, err := io.WriteString(w, lockHeader); err != nil {
		return err
	}
	d, err := yaml.NewDumper(w, yaml.WithIndent(2))
	if err != nil {
		return err
	}
	if err := d.Dump(root); err != nil {
		return err
	}
	return d.Close()
}

// DecodeLock reads a lock [EncodeLock] wrote.
func DecodeLock(r io.Reader) (adfile.Lock, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	lock := make(adfile.Lock)
	if blank(data) {
		return lock, nil
	}
	if err := yaml.Load(data, &lock); err != nil {
		return nil, fmt.Errorf(
			"lock: %w",
			err,
		)
	}
	return lock, nil
}
