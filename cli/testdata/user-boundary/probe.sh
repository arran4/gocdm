#!/bin/sh
printf 'id=%s gid=%s groups=%s cwd=%s home=%s\n' "$(/usr/bin/id -u)" "$(/usr/bin/id -g)" "$(/usr/bin/id -G)" "$PWD" "$HOME"
