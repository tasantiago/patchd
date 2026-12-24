//go:build !unix

package mutter

import "errors"

func waylandKeymap() (string, error) { return "", errors.New("só no Linux") }
