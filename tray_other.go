//go:build !linux

package main

import (
	"context"
	"errors"
)

func runTray(context.Context) error { return errors.New("tray requires Linux") }
