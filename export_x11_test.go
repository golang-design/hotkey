// Copyright 2026 The golang.design Initiative Authors.
// All rights reserved. Use of this source code is governed
// by a MIT license that can be found in the LICENSE file.

//go:build (linux || openbsd) && cgo

package hotkey

// GlobalHandlerKept and ResetGlobalHandler expose the X error handler probe to tests.
var (
	GlobalHandlerKept  = globalHandlerKept
	ResetGlobalHandler = resetGlobalHandler
)
