# Web Console colors

Terminal color schemes apply only to terminal contents. The application frame, session home, messages, settings and drawers use the Aquila palette. Previous versions sampled the active terminal background and wrote derived colors onto the document root. That made unrelated screens change color when switching sessions.

Keep terminal colors local to the renderer. The workspace sets a fixed brand status color via RCL ChromeTheme. Temporary status banners may override it and must restore the brand color when dismissed. Existing saved adaptive chrome preferences have no effect.

When changing themes, check two sessions with different terminal backgrounds. The page and drawer colors should remain identical across both sessions.
