#!/bin/sh
printf 'startx uid=%s cwd=%s\n' "$(/usr/bin/id -u)" "$PWD"
