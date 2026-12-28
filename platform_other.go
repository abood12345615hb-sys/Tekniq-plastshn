//go:build !windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func openPanel(address string) { fmt.Println(address) }
func alert(string)             {}

func autostart() (func() bool, func(bool) error) { return nil, nil }

func waitForSignal(ctx context.Context, stop func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	select {
	case <-c:
		stop()
	case <-ctx.Done():
	}
}
