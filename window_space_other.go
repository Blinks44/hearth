//go:build !darwin

package main

import "github.com/egoist/mygo"

const supportsWindowMoveToActiveSpace = false

func setWindowMoveToActiveSpace(*mygo.Window, bool) {}
