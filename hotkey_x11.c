// Copyright 2021 The golang.design Initiative Authors.
// All rights reserved. Use of this source code is governed
// by a MIT license that can be found in the LICENSE file.
//
// Written by Changkun Ou <changkun.de>

//go:build linux || openbsd

#include <X11/Xlib.h>
#include <X11/Xlibint.h> // XESetError, xError
#include <X11/Xproto.h>  // X_GrabKey
#include <X11/Xutil.h>
#include <stdint.h>
#include <string.h> // memset

extern void hotkeyDown(uintptr_t hkhandle);
extern void hotkeyUp(uintptr_t hkhandle);


// FIXME: handle bad access properly.
// int handleErrors( Display* dpy, XErrorEvent* pErr )
// {
//     printf("X Error Handler called, values: %d/%lu/%d/%d/%d\n",
//         pErr->type,
//         pErr->serial,
//         pErr->error_code,
//         pErr->request_code,
//         pErr->minor_code );
//     if( pErr->request_code == 33 ){  // 33 (X_GrabKey)
//         if( pErr->error_code == BadAccess ){
//             printf("ERROR: key combination already grabbed by another
//             client.\n"); return 0;
//         }
//     }
//     return 0;
// }

Display *openDisplay() {
  Display *d = NULL;
  for (int i = 0; i < 42; i++) {
    d = XOpenDisplay(0);
    if (d == NULL)
      continue;
    break;
  }
  return d;
}

// Creates an invisible window, which can receive ClientMessage events. On
// hotkey cancel a ClientMessageEvent is generated on the window. The event is
// catched and the event loop terminates. x: 0 y: 0 w: 1 h: 1 border_width: 1
// depth: 0
// class: InputOnly (window will not be drawn)
// visual: default visual of display
// no attributes will be set (0, &attr)
Window createInvisWindow(Display *d) {
  XSetWindowAttributes attr;
  return XCreateWindow(d, DefaultRootWindow(d), 0, 0, 1, 1, 0, 0, InputOnly,
                       DefaultVisual(d, 0), 0, &attr);
}

// Sends a custom ClientMessage of type (Atom) "go_hotkey_cancel_hotkey"
// Passed value 'True' of XInternAtom creates the Atom, if it does not exist yet
void sendCancel(Display *d, Window window) {
  Atom atom = XInternAtom(d, "golangdesign_hotkey_cancel_hotkey", True);
  XClientMessageEvent clientEvent;
  memset(&clientEvent, 0, sizeof(clientEvent));
  clientEvent.type = ClientMessage;
  clientEvent.send_event = True;
  clientEvent.display = d;
  clientEvent.window = window;
  clientEvent.message_type = atom;
  clientEvent.format = 8;

  XEvent event;
  event.type = ClientMessage;
  event.xclient = clientEvent;
  XSendEvent(d, window, False, 0, &event);
  XFlush(d);
}

// Closes the connection and destroys the invisible 'cancel' window
void cleanupConnection(Display *d, Window w) {
  XDestroyWindow(d, w);
  XCloseDisplay(d);
}

// lastGrabError records the X error code raised during the most recent
// grabHotkey call (0 if none). grabHotkey is serialized on the Go side, so a
// single global slot is sufficient.
static int lastGrabError = 0;

// grabErrorHook runs before the process-global handler, but only for errors on
// our own display, so other threads' handlers (e.g. GDK's) are never swapped.
static int grabErrorHook(Display *d, xError *err, XExtCodes *codes,
                         int *ret_code) {
  if (err->majorCode == X_UngrabKey) {
    *ret_code = 0;
    return 1;
  }
  if (err->majorCode != X_GrabKey)
    return 0;
  if (lastGrabError == 0)
    lastGrabError = err->errorCode;
  *ret_code = 0;
  return 1;
}

// grabHotkey grabs key on display d once per modifier mask in mods (the
// NumLock/CapsLock variants). It XSyncs so that an error from the grab is
// reported synchronously instead of terminating the program via Xlib's
// default error handler. Callers must serialize this (it uses a
// process-global error slot). It returns one of:
//
//   0  the key is grabbed
//   1  BadAccess: another client already grabbed the combination
//   2  the keysym is on no key of the current keymap
//   3  the server refused the grab for another reason (e.g. BadValue for
//      modifier bits outside the eight X modifiers)
//
// On a nonzero return nothing stays grabbed.
int grabHotkey(Display *d, unsigned int *mods, int nmods, int key) {
  // XKeysymToKeycode returns 0 for a keysym the keymap does not have, and a
  // keycode of 0 is AnyKey to XGrabKey: the grab would take every key with
  // these modifiers.
  int keycode = XKeysymToKeycode(d, key);
  if (keycode == 0)
    return 2;

  XExtCodes *codes = XAddExtension(d);
  if (codes == NULL)
    return 3;
  XESetError(d, codes->extension, grabErrorHook);

  lastGrabError = 0;
  for (int i = 0; i < nmods; i++) {
    XGrabKey(d, keycode, mods[i], DefaultRootWindow(d), False, GrabModeAsync,
             GrabModeAsync);
  }
  // Xlib only runs extension error hooks for errors read inside _XReply, which
  // XSync goes through, so nothing may read the connection before this point.
  XSync(d, False);
  if (lastGrabError != 0) {
    int rc = lastGrabError == BadAccess ? 1 : 3;
    // Some of the variants may have been grabbed before the one that failed.
    // An ungrab of a variant that was never grabbed is not an error.
    for (int i = 0; i < nmods; i++) {
      XUngrabKey(d, keycode, mods[i], DefaultRootWindow(d));
    }
    XSync(d, False);
    return rc;
  }
  XSelectInput(d, DefaultRootWindow(d), KeyPressMask);
  return 0;
}

static int sentinelHandler(Display *d, XErrorEvent *e) { return 0; }

// globalHandlerKept installs sentinelHandler globally and reports whether it
// was still installed from the previous call. Used by tests.
int globalHandlerKept() {
  return XSetErrorHandler(sentinelHandler) == sentinelHandler;
}

// resetGlobalHandler restores Xlib's default error handler. Used by tests.
void resetGlobalHandler() { XSetErrorHandler(NULL); }

// waitHotkey delivers key events on display d until a cancel ClientMessage
// (see sendCancel) breaks the loop out of XNextEvent so an unregister can take
// effect without waiting for the next keypress. The grab is established once
// by grabHotkey and held until cleanupConnection.
void waitHotkey(uintptr_t hkhandle, Display *d) {
  XEvent ev;
  while (1) {
    XNextEvent(d, &ev);
    switch (ev.type) {
    case KeyPress:
      hotkeyDown(hkhandle);
      continue;
    case KeyRelease:
      hotkeyUp(hkhandle);
      continue;
    case ClientMessage:
      return;
    }
  }
}
