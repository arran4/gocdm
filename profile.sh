# Optional login-profile example: review before adding to your shell profile.
# Keep the other virtual terminals available for recovery.
if [ -z "${GOCDM_SPAWN:-}${DISPLAY:-}${WAYLAND_DISPLAY:-}${SSH_TTY:-}" ] &&
   [ "$(tty)" = /dev/tty1 ]; then
    exec gocdm -mode=user
fi
