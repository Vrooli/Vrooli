"""A synthetic Wayland window for the check-gnome private namespace only."""

import os
from pathlib import Path

if (
    os.getenv("HOME") != "/home/fixture"
    or os.getenv("USER") != "fixture"
    or os.getenv("DISPLAY") != ":99"
    or os.getenv("GDK_BACKEND") != "wayland"
    or Path("/run/fixture").read_text() != "nested-gnome"
):
    raise SystemExit("Run the isolated check-gnome launcher")

import gi

gi.require_version("Gtk", "4.0")
from gi.repository import Gdk, Gtk


class Fixture(Gtk.Application):
    def do_activate(self):
        window = Gtk.ApplicationWindow(application=self)
        window.set_title("Fixture desk")
        style = Gtk.CssProvider()
        style.load_from_data(
            b".initial{background:#11365e;}.clicked{background:#098458;}.typed{background:#b84e20;}"
        )
        Gtk.StyleContext.add_provider_for_display(
            window.get_display(), style, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION
        )
        window.add_css_class("initial")

        def change(state):
            print(state, flush=True)
            window.set_css_classes([state])

        def key(_controller, keyval, _keycode, _state):
            if keyval == Gdk.KEY_Return:
                change("typed")

        hold = Gtk.GestureClick.new()
        hold.connect("released", lambda *_: change("clicked"))
        window.add_controller(hold)
        keys = Gtk.EventControllerKey.new()
        keys.connect("key-pressed", key)
        window.add_controller(keys)
        window.fullscreen()
        window.present()


Fixture(application_id="local.devicecontrol.fixture").run([])
