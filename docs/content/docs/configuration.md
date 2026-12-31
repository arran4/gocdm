---
title: Configure sessions and appearance
weight: 40
---
# Configure sessions and appearance

GoCDM parses `gocdmrc` data itself; it does not source it as a shell program.
An explicit `-config PATH` or positional `RCFILE` takes precedence. Supplying both
nonempty forms is an error. Otherwise ordinary user mode searches:

1. `$HOME/.gocdmrc`
2. `$XDG_CONFIG_HOME/gocdm/gocdmrc` (or `$HOME/.config/gocdm/gocdmrc`)
3. Legacy `$HOME/.cdmrc`
4. Legacy `$XDG_CONFIG_HOME/cdm/cdmrc` (or `$HOME/.config/cdm/cdmrc`)
5. `/etc/gocdmrc`, or legacy `/etc/cdmrc` if the new file is missing

An explicit `--config` file bypasses discovery. An unreadable or invalid existing
configuration reports an error; it does not silently fall back. Existing files
are not renamed or overwritten.

In direct getty mode, pre-login settings come from the explicit file or the trusted system paths above.
User settings are loaded after authentication under the canonical account's
credentials. Relative user theme paths are resolved against that account's home.
If there is no config, built-in defaults and installed-session discovery apply.
The program does not require `/etc/gocdm` and does not create either system file automatically.

## Choose explicit sessions

```sh
binlist=("/bin/bash" "startplasma-wayland" "xterm")
namelist=("Console" "Plasma Wayland" "X terminal")
flaglist=("C" "W" "X")
```

Use `C` for console, `W` for Wayland and `X` for X11. Keep the arrays aligned.
Commands support quoted arguments, not arbitrary shell evaluation, redirection or
command substitution. Use an executable script when a session needs more setup.
Omit `binlist` to discover installed desktop entries and registered shells.

## Remember a selection

Development builds save a stable session key alongside its display name in
`~/.config/gocdm/state.json`. Renaming a label or reordering configured entries
therefore keeps the same selected command. Identical configured commands of the
same kind appear once; entries with the same label and different commands remain
separate choices.

Older name-only state selects a session only when the label is unique. A duplicate
legacy label or a saved key which is no longer available uses the first displayed
entry. There is no manual state migration step. Inspect ownership and symlinks if
state cannot be saved; GoCDM does not recursively repair a user's files.

## Appearance and X11 settings

`dialogrc` points to a theme file, for example an installed file under
`/usr/local/share/gocdm/themes/`. Use an absolute path. `countfrom` controls menu
numbering. Example X11 settings:

```sh
xtty=keep
locktty=no
serverargs=("-nolisten" "tcp")
```

Direct getty login uses its own controlling virtual terminal by default.
`xtty=keep` selects the same behavior explicitly. A numeric value is an absolute
VT number, independent of the X display number. Direct getty mode accepts a
number matching its login terminal and rejects a different one because separate
VT handoff is currently unavailable. The administrator configuration controls
`xtty`, `display` and `locktty` in direct getty mode.
An existing display requested by `locktty=yes` cannot be reused through direct
login because GoCDM cannot verify who owns it. In ordinary user mode, the existing
X handoff remains available with the permissions of the current session. `consolekit=no` disables the legacy ConsoleKit
wrapper; when unset, GoCDM skips it in an established logind session or when absent.
`altstartx` and nondefault ConsoleKit timeout handling are deprecated and may error.

Use `gocdm help` to inspect options on the development version with the generated CLI.
Older published versions use `gocdm -help` and `gocdm -version`; current development
uses `gocdm version`. Single-dash long flags and double-dash equivalents are accepted.
For a literal config file named `version`, `help` or `usage`, place it after `--`.

`-dry-run` prints the selected command; `-debug-env` is a troubleshooting aid during
actual preparation, not a promise to print an environment in every dry-run branch.
Treat even redacted diagnostics as potentially personal before sharing them.

### Login screen status and redraw

For the graphical-in-the-terminal PAM login, the bottom-right status line
shows the local clock and time zone, distribution name and system battery
percentage by default. A machine without a readable system battery omits that
field. Set the fields in display order in the trusted system configuration:

```sh
loginstatus="clock os uptime battery network"
# Add ssid only if the current Wi-Fi network name should be visible before login.
# Or hide the panel:
# loginstatus=none
```

The supported fields are `clock`, `os`, `uptime`, `battery`, `network`, and
`ssid`; a blank value uses the default. Uptime and battery are omitted when
unavailable. Narrow screens drop fields that do not fit in display order.
Short screens hide the line to leave room for the login controls. Values are
read from the local clock, OS metadata and system power-supply data; GoCDM
does not run configuration-provided commands.

`network` is optional and shows local link state, not internet reachability:
connected/disconnected Wi-Fi, signal strength in dBm when the driver reports it,
wired connections, or no available link. On Linux it uses system network
metadata without requiring NetworkManager or another connection manager. `ssid`
is a separate opt-in and displays only the currently associated Wi-Fi name when
the optional `iw` utility is installed and can read it; it never reads saved
networks or credentials. Unavailable Wi-Fi or metadata is handled without
interrupting login. Network status is refreshed every 15 seconds and on Ctrl+L.

If an asynchronous system message overwrites the interface, press **Ctrl+L**
for a full redraw without clearing the current field, changing the selection or
submitting a response. Navigation keys also refresh the display while keeping
their usual action. On a numbered Linux VT, GoCDM also tries to redraw after it observes a
switch away and back. A transition too quick to observe, or a TTY which
does not expose active VT information, still has Ctrl+L. This repairs the
display after a stray write; it does not
suppress future messages emitted on the tty.

PAM notices are still displayed in order. Personal mail, last-login details or
home-directory files are not read by this status panel; account-specific notices
belong in the authenticated PAM/session policy, not the pre-login display.

### Optional post-authentication briefing

Set `loginbriefing="greeting session motd"` in `/etc/gocdmrc` or the
authenticated user's GoCDM configuration. Omit unwanted sections, or use
`loginbriefing=none` (the default) to skip the briefing. The screen is shown
only for authenticated non-root direct console logins. When the terminal
has enough room, the welcome appears alongside the session picker (or above it
on a taller, narrower terminal). The selected-session text follows the highlighted
session. On small terminals, with long messages, or when a single session is
selected automatically, the separate briefing appears after PAM/session setup
and before launch. It is separate from PAM prompts and notices and never hides
them. Unavailable or empty sections are omitted.
Current sections show the account name, the selected session (when known), and
the readable static `/etc/motd`. Last-login and mailbox data are left to PAM
or the session rather than guessed by GoCDM.

In the combined view, use the session picker normally and press H to toggle
**Hide MOTD until it changes** when offered. Enter confirms the highlighted
session and the preference. The separate briefing supports Page Up/Page Down
to scroll, Continue to start the session, and the same optional acknowledgement.
Ctrl+L repaints either view; Escape/Cancel does not start a session or save
an acknowledgement. If PAM changes the state location or the MOTD content
changes after selection, the current notice is presented separately rather than
acknowledging stale content. GoCDM stores only
the digest in a private directory under absolute `XDG_STATE_HOME`, or under
`~/.local/state/gocdm` when XDG state is unset or relative. The state must be
writable safely under the authenticated account; otherwise the MOTD remains
visible and acknowledgement is unavailable. PAM-provided MOTD notices are
unaffected, even if they repeat the same content.

### Dashboard modules

The existing `loginstatus` and `loginbriefing` settings retain their behaviour
unless you configure the corresponding dashboard stage. Put machine defaults
in `/etc/gocdmrc`; a user's existing configuration may override dashboard
stages and named instances. Only the system configuration is read before
authentication. The default layout is `best-fit` (balanced spacing around the
central control); use `compact` for leading-edge packing, globally or per stage.

```ini
dashboard.layout=best-fit
dashboard.login="clock os cpu.chart.v1 load battery temperatures storage services"
dashboard.selection="clock greeting session motd cpu.chart.v1 mail last-login last-logins journal"
dashboard.overflow="motd last-logins journal"
dashboard.selection.layout=best-fit

dashboard.module.temperatures="temperature.numeric.v1 coretemp"
dashboard.module.storage="disk.numeric.v1 / /home"
dashboard.module.services="service.status.v1 httpd.service cups.service"
```

Stage lists enable modules; omit a name to turn it off, or use `none` for an
empty stage. Provider IDs are stable, with short aliases for common variants.
A named instance can use the same provider repeatedly with different arguments.

For different arguments on each stage, list the provider ID directly:

```ini
dashboard.login="clock os service.status.v1"
dashboard.login.module.service.status.v1="httpd.service"
dashboard.selection="clock greeting service.status.v1"
dashboard.selection.module.service.status.v1="cups.service"
```

`dashboard.<stage>.module.<name>` supplies only arguments, using the exact
name in that stage's list. This also works for aliases and globally named
instances. The stage arguments replace (not append to) the global instance
arguments; an explicit `""` clears them if the provider accepts no arguments.
Without a stage override the global instance arguments or provider defaults
apply. A stage override does not enable a module or change its provider. A
stage argument key may remain when the corresponding module is removed from
the list; it is still validated. For overflow, a panel shown at selection is
skipped only if its name and arguments match.

A sparse authenticated user's configuration can replace just a selection or
overflow argument key; other dashboard settings inherit the system values.
Before authentication, only machine configuration is used. Account-only
providers remain unavailable on login regardless of their arguments. The
named-instance syntax above also remains supported for configurations used
with earlier GoCDM versions; for different services per stage in those
versions, define two global instances and list the desired one per stage.

Only configured values that fit are drawn, without overlapping the login or
session selector. On selection, Enter selects the session and a visible MOTD
needs no separate confirmation. The explicit dashboard selection list is independent of overflow: a
presentation that cannot fit is shown after selection only if it also appears
in the overflow list. Set `dashboard.overflow=none` to avoid a separate
dashboard or briefing page. Legacy `loginbriefing` without a configured
selection stage retains its historical fallback. PAM-provided notices remain
unaffected. The optional overflow list
shows explicitly selected modules not visible at selection, including
scrollable text if a small terminal cannot fit the remaining tiles.

| Provider | Arguments / output |
| --- | --- |
| `clock.v1`, `os.v1`, `uptime.v1`, `battery.v1` | None; local system information |
| `network.link.v1`, `network.ssid.v1` | None; link or explicitly requested Wi-Fi SSID |
| `cpu.numeric.v1`, `cpu.chart.v1` | None; sampled aggregate utilization, number or bar |
| `load.numeric.v1` | None; one/five/fifteen-minute load |
| `temperature.numeric.v1` | Optional hwmon chip or chip.sensor names, e.g. `coretemp.temp1` |
| `disk.numeric.v1` | Absolute paths (default `/`); usage percentage |
| `service.status.v1` | systemd unit names; read-only status |
| `greeting.v1`, `session.v1`, `motd.v1` | Authenticated welcome, selected session, static MOTD |
| `mail.local.v1` | Authenticated local Maildir new count or spool presence |
| `last-login.v1`, `last-logins.v1` | Authenticated account's most recent or up to five login records |
| `journal.kernel.v1`, `journal.system.v1` | Bounded recent kernel or general journal messages readable by the authenticated user |

Machine data refreshes periodically. Post-authentication refresh uses the
same credential-checked user helper instead of interpreting user-defined
paths in the privileged supervisor. Unsupported hardware, unreadable mail
or login records, missing tools and inaccessible journal data are omitted.
No arbitrary commands are executed from configuration. The journal panels
read existing logging data, not raw bytes written directly to a VT. If
console messages cause repaint problems, configure journald/kernel console
forwarding through the normal system policy; GoCDM does not change that
system-wide policy or promise to capture arbitrary console writes.
