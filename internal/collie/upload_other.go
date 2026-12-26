//go:build !unix

package collie

import "os"

func openRegularFileReadOnly(path string) (*os.File, error) {
	return os.Open(path)
}
