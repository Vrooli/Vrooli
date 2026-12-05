"""Ask the window manager to close a Studio window gracefully."""

import ctypes as C
import sys


class ClientMessage(C.Structure):
    _fields_ = [
        ("type", C.c_int),
        ("serial", C.c_ulong),
        ("send_event", C.c_int),
        ("display", C.c_void_p),
        ("window", C.c_ulong),
        ("message_type", C.c_ulong),
        ("format", C.c_int),
        ("data", C.c_long * 5),
    ]


class Event(C.Union):
    _fields_ = [("client", ClientMessage), ("padding", C.c_long * 24)]


def request_close(window):
    x11 = C.CDLL("libX11.so.6")
    x11.XOpenDisplay.argtypes = [C.c_char_p]
    x11.XOpenDisplay.restype = C.c_void_p
    x11.XDefaultRootWindow.argtypes = [C.c_void_p]
    x11.XDefaultRootWindow.restype = C.c_ulong
    x11.XInternAtom.argtypes = [C.c_void_p, C.c_char_p, C.c_int]
    x11.XInternAtom.restype = C.c_ulong
    x11.XSendEvent.argtypes = [
        C.c_void_p, C.c_ulong, C.c_int, C.c_long, C.POINTER(Event)
    ]
    x11.XCloseDisplay.argtypes = [C.c_void_p]

    display = x11.XOpenDisplay(None)
    if not display:
        sys.exit("cannot open the X11 display")
    try:
        event = Event()
        event.client.type = 33  # ClientMessage
        event.client.window = window
        event.client.message_type = x11.XInternAtom(display, b"_NET_CLOSE_WINDOW", 0)
        event.client.format = 32
        event.client.data[1] = 2  # EWMH source indication for a pager
        root = x11.XDefaultRootWindow(display)
        mask = (1 << 19) | (1 << 20)  # SubstructureNotify | SubstructureRedirect
        if not x11.XSendEvent(display, root, 0, mask, C.byref(event)):
            sys.exit("XSendEvent could not queue the window-manager request")
    finally:
        # XCloseDisplay flushes the event before closing the connection.
        x11.XCloseDisplay(display)


request_close(int(sys.argv[1], 10))
