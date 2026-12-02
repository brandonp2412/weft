# Comprehensive screenshot suite

Run `make screenshots` with Xvfb, xterm, xdotool, xwd and ffmpeg.
The actual Weft binary runs in an isolated, seeded offline demo. The workflow
publishes eleven named PNGs and a manifest containing dimensions and hashes.
Coverage: inbox, composer with image, selected message, room picker and filter,
room navigation, search prompt and results, keyboard help, account details
and pinned rooms. No real Matrix session is used.
