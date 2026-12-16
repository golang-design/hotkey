// Copyright 2021 The golang.design Initiative Authors.
// All rights reserved. Use of this source code is governed
// by a MIT license that can be found in the LICENSE file.
//
// Written by Changkun Ou <changkun.de>

//go:build (linux || openbsd) && cgo

package hotkey_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"golang.design/x/hotkey"
)

// TestKeycodesAreDistinct guards against duplicated keysym constants.
// KeyTab used to alias KeyEscape (both 0xff1b), which made Tab hotkeys
// register Escape instead.
func TestKeycodesAreDistinct(t *testing.T) {
	keys := map[string]hotkey.Key{
		"KeySpace": hotkey.KeySpace, "KeyReturn": hotkey.KeyReturn,
		"KeyEscape": hotkey.KeyEscape, "KeyDelete": hotkey.KeyDelete,
		"KeyTab":  hotkey.KeyTab,
		"KeyLeft": hotkey.KeyLeft, "KeyRight": hotkey.KeyRight,
		"KeyUp": hotkey.KeyUp, "KeyDown": hotkey.KeyDown,
	}
	seen := map[hotkey.Key]string{}
	for name, code := range keys {
		if prev, ok := seen[code]; ok {
			t.Errorf("key %s and %s share the same keycode 0x%x", prev, name, code)
		}
		seen[code] = name
	}
}

// TestRegisterConflict verifies that registering a key combination already
// grabbed by another X client returns an error instead of crashing the
// process via Xlib's default BadAccess handler (issue #11).
func TestRegisterConflict(t *testing.T) {
	hk1 := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.ModShift}, hotkey.KeyF8)
	if err := hk1.Register(); err != nil {
		t.Fatalf("first registration failed: %v", err)
	}
	defer hk1.Unregister()

	hk2 := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.ModShift}, hotkey.KeyF8)
	if err := hk2.Register(); err == nil {
		hk2.Unregister()
		t.Fatal("registering an already-grabbed hotkey should return an error, got nil")
	}
}

// TestRegisterUnmappedKey verifies that a key the keymap does not have is
// reported as an error. Its keycode is 0, which XGrabKey reads as AnyKey, so
// registering it used to succeed and grab every key with those modifiers.
func TestRegisterUnmappedKey(t *testing.T) {
	mods := []hotkey.Modifier{hotkey.ModCtrl, hotkey.ModShift}

	// 0x1008ffff is in the XF86 vendor range and assigned to no key.
	hk := hotkey.New(mods, hotkey.Key(0x1008ffff))
	if err := hk.Register(); err == nil {
		hk.Unregister()
		t.Fatal("registering a key that is not in the keymap should return an error, got nil")
	}

	// Nothing may be left grabbed: another key with the same modifiers is free.
	other := hotkey.New(mods, hotkey.KeyF7)
	if err := other.Register(); err != nil {
		t.Fatalf("registering a different key afterwards failed: %v", err)
	}
	other.Unregister()
}

// TestRegisterGrabRefused verifies that a grab the X server refuses for a
// reason other than a conflict is reported as an error. Modifier bits above
// the eight X modifiers raise BadValue, which used to be swallowed: Register
// returned nil with nothing grabbed.
func TestRegisterGrabRefused(t *testing.T) {
	hk := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.Modifier(1 << 12)}, hotkey.KeyF7)
	if err := hk.Register(); err == nil {
		hk.Unregister()
		t.Fatal("registering with an invalid modifier should return an error, got nil")
	}

	// The same key with valid modifiers still registers.
	ok := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl}, hotkey.KeyF7)
	if err := ok.Register(); err != nil {
		t.Fatalf("registering with valid modifiers afterwards failed: %v", err)
	}
	ok.Unregister()
}

// TestRegisterKeepsGlobalErrorHandler verifies that registering never swaps the
// process-global X error handler. Swapping it raced with other threads that
// install their own (GDK does while opening its display) and could leave
// Xlib's default handler, which exits the program on the next X error.
func TestRegisterKeepsGlobalErrorHandler(t *testing.T) {
	hotkey.GlobalHandlerKept()
	t.Cleanup(hotkey.ResetGlobalHandler)

	done := make(chan struct{})
	go func() {
		defer close(done)
		hk1 := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.ModShift}, hotkey.KeyF9)
		hk2 := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.ModShift}, hotkey.KeyF9)
		for i := 0; i < 200; i++ {
			if err := hk1.Register(); err != nil {
				t.Errorf("register: %v", err)
				return
			}
			if err := hk2.Register(); err == nil {
				t.Error("registering an already-grabbed hotkey should return an error, got nil")
				hk2.Unregister()
			}
			if err := hk1.Unregister(); err != nil {
				t.Errorf("unregister: %v", err)
				return
			}
		}
	}()

	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if !hotkey.GlobalHandlerKept() {
			<-done
			t.Fatal("the global X error handler was replaced")
		}
	}
}

// TestHotkey should always run success.
// This is a test to run and for manually testing, registered combination:
// Ctrl+Alt+A (Ctrl+Mod2+Mod4+A on Linux)
func TestHotkey(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	hk := hotkey.New([]hotkey.Modifier{
		hotkey.ModCtrl, hotkey.Mod2, hotkey.Mod4}, hotkey.KeyA)
	if err := hk.Register(); err != nil {
		t.Errorf("failed to register hotkey: %v", err)
		return
	}
	// Release the grab on return; otherwise it would leak and conflict with
	// later tests that register the same combination.
	defer hk.Unregister()
	for {
		select {
		case <-ctx.Done():
			return
		case <-hk.Keydown():
			fmt.Println("triggered")
		}
	}
}

func TestHotkey_Unregister(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hk := hotkey.New([]hotkey.Modifier{hotkey.ModCtrl, hotkey.Mod2, hotkey.Mod4}, hotkey.KeyA)
	if err := hk.Register(); err != nil {
		t.Errorf("failed to register hotkey: %v", err)
		return
	}
	if err := hk.Unregister(); err != nil {
		t.Errorf("failed to unregister hotkey: %v", err)
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-hk.Keydown():
			t.Fatalf("hotkey should not be registered but actually triggered.")
		}
	}
}
