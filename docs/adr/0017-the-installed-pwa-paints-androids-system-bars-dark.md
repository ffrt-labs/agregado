# ADR 0017: The installed PWA paints Android's system bars dark

**Status:** Accepted

**Date:** 2026-12-20

## Context

The PWA supports light and dark. The page follows `prefers-color-scheme`, and
`layout.html` has a `<meta name="theme-color">` for each scheme, so the top
status bar matches the page in both.

Android's navigation bar (the gesture strip at the bottom) works differently.
When the PWA is installed, Chrome colours that bar from the manifest's
`theme_color` only and ignores the meta tags. A manifest holds one
`theme_color`, with no per-scheme variant that Chrome honours. While it was
`#ffffff`, the dark Edition showed a white strip at the bottom of the screen.

## Decision

`manifest.webmanifest` sets `theme_color` to `#121212`, the dark scheme's
`--paper`. The Reader uses dark mode, so dark is the default. A test in
`internal/pwa/pwa_test.go` checks the value.

`background_color` (the splash shown while the app opens) stays `#ffffff`.

## Consequences

- In light mode the navigation bar is dark under a white page. The status bar
  is unaffected, because it still follows the meta tags.
- In dark mode the splash screen still flashes white on launch. Setting
  `background_color` to `#121212` would fix that, but light mode would then get
  a dark flash.
- Chrome applies manifest changes only when it refreshes the installed app,
  usually within a day or two of the app being opened after a deploy.
  Reinstalling is faster.
- Ruled out: serving a different manifest for each scheme. Chrome fetches the
  manifest outside the page, and the installed app keeps whichever copy it
  last saw, so the bar would not follow the scheme reliably.
- Ruled out: wrapping the PWA in a Trusted Web Activity (Bubblewrap) to control
  the bar natively. It adds an Android build and a store-style package for a
  cosmetic fix.

## Revisit when

Chrome ships per-scheme manifest colours (proposals exist for dark-mode
manifest overrides), or the Reader switches to light mode.
