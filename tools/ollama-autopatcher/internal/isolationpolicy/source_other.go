//go:build !linux

package isolationpolicy

import (
	"errors"
	"os"
)

var ErrPinnedSourcesUnsupported = errors.New("pinned isolation sources require Linux")

func openPinnedDirectory(string, bool) (*os.File, error) {
	return nil, ErrPinnedSourcesUnsupported
}
